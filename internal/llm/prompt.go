package llm

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/tendstead/vision-bill/internal/domain"
)

//go:embed receipt_schema.json
var receiptSchemaJSON []byte

//go:embed multi_schema.json
var multiSchemaJSON []byte

// Prompt options mirror the experiment settings that change the prompt.
type PromptOptions struct {
	// ExtractionOnly selects the literal-extraction prompt (no classification).
	ExtractionOnly bool
	// NumbersOnly selects the benchmark prompt for merchant and numeric fields.
	NumbersOnly bool
}

func schemaDoc(multi bool) map[string]any {
	raw := receiptSchemaJSON
	if multi {
		raw = multiSchemaJSON
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		panic("llm: embedded schema is invalid: " + err.Error())
	}
	return doc
}

// schemaText is the schema shown in the prompt, in the field order of the file.
func schemaText(multi bool) string {
	raw := receiptSchemaJSON
	if multi {
		raw = multiSchemaJSON
	}
	var b bytes.Buffer
	if err := json.Compact(&b, raw); err != nil {
		panic(err)
	}
	return b.String()
}

// maxItemTags bounds the tags per line item in the enforced schema. Without a
// limit a model can get stuck listing tags until its context is full.
const maxItemTags = 2

// maxLineItems ends a list that a model repeats without end, which happens
// when a receipt prints the same product many times. The reply then still has
// its totals, and the editor shows that the rows do not add up.
const maxLineItems = 200

// amountText is the text alternative of an amount in the embedded schemas.
var amountText = regexp.MustCompile(`, \{"pattern": "[^"]*", "type": "string"\}`)

// replySchema is the JSON schema a backend can enforce on the reply: the
// receipt schema with amounts as numbers and bounded tags, or the unreadable
// error. Backends generate the fields in schema order, so the order of the
// embedded file (line items before taxes, totals and duplicates) is kept.
func replySchema(multi bool) map[string]any {
	raw := receiptSchemaJSON
	if multi {
		raw = multiSchemaJSON
	}
	text := amountText.ReplaceAllString(string(raw), "")
	text = strings.Replace(text, `"tags": {`, fmt.Sprintf(`"tags": {"maxItems": %d, `, maxItemTags), 1)
	text = strings.Replace(text, `"line_items": {`, fmt.Sprintf(`"line_items": {"maxItems": %d, `, maxLineItems), 1)
	// An optional field is easily skipped, so ask for the rate (null if missing) and the category too.
	text = strings.Replace(text, `"required": ["name", "amount"]`, `"required": ["name", "rate", "amount"]`, 1)
	text = strings.Replace(text, `"required": ["description", "quantity"`, `"required": ["row", "description", "spending_category", "quantity"`, 1)
	// Identical rows look alike in the reply. Numbering them keeps the model from losing count.
	text = strings.Replace(text, `"properties": {"description": {`, `"properties": {"row": {"type": "integer"}, "description": {`, 1)
	var receipt map[string]json.RawMessage
	if err := json.Unmarshal([]byte(text), &receipt); err != nil {
		panic("llm: embedded schema is invalid: " + err.Error())
	}
	defs := receipt["$defs"]
	delete(receipt, "$defs")
	// Likewise for every receipt field: missing text is null, no taxes an empty list.
	var properties map[string]json.RawMessage
	if err := json.Unmarshal(receipt["properties"], &properties); err != nil {
		panic("llm: embedded schema is invalid: " + err.Error())
	}
	receipt["required"], _ = json.Marshal(slices.Sorted(maps.Keys(properties)))
	return map[string]any{"$defs": defs, "anyOf": []any{receipt, json.RawMessage(unreadableSchema)}}
}

// receiptOnly drops the unreadable alternative of a reply schema. It fits a
// retry after the model tried to list a receipt.
func receiptOnly(schema map[string]any) map[string]any {
	return map[string]any{"$defs": schema["$defs"], "anyOf": schema["anyOf"].([]any)[:1]}
}

const unreadableSchema = `{"type": "object", "required": ["error"], "properties": {"error": {"type": "object",
 "required": ["code", "message"], "properties": {"code": {"type": "string", "enum": ["unreadable"]}, "message": {"type": "string"}}}}}`

// extractionPrompt is the extraction-only prompt: the schema minus
// category/spending_category/tags.
func extractionPrompt(imageCount int) string {
	schema := schemaDoc(imageCount > 1)
	objs := []map[string]any{schema}
	if defs, ok := schema["$defs"].(map[string]any); ok {
		for _, d := range defs {
			if m, ok := d.(map[string]any); ok {
				objs = append(objs, m)
			}
		}
	}
	dropped := []string{"category", "spending_category", "tags"}
	for _, obj := range objs {
		if props, ok := obj["properties"].(map[string]any); ok {
			for _, name := range dropped {
				delete(props, name)
			}
		}
		if req, ok := obj["required"].([]any); ok {
			kept := req[:0]
			for _, r := range req {
				if s, _ := r.(string); !slices.Contains(dropped, s) {
					kept = append(kept, r)
				}
			}
			obj["required"] = kept
		}
	}
	text, err := json.Marshal(schema)
	if err != nil {
		panic(err)
	}
	overlap := "Keep line_items in printed top-to-bottom order."
	if imageCount > 1 {
		overlap = "Extract each printed row from each photo, including overlaps. Set source_image to its " +
			"zero-based photo index. Group rows by photo and then top-to-bottom. In duplicate_candidates " +
			"identify the complete ordered overlap using zero-based line_items indices. Do not remove " +
			"duplicates yourself. Totals must come from printed totals, not duplicated rows."
	}
	return fmt.Sprintf("Extract the literal contents of ONE receipt from %d ordered photos. %s ", imageCount, overlap) +
		"Preserve genuinely repeated purchases. Copy product names and abbreviations as printed; " +
		"do not expand, translate, categorize or tag them. Read merchant_name from printed text, " +
		"never guess from a logo. Positive prices are purchases; refunds and returned deposits " +
		"have negative prices. " +
		"Return tax rates as decimal fractions (0.19 for 19%) or null if missing. Copy tax labels as printed. " +
		"Do not invent missing values. If unreadable, return only " +
		`{"error":{"code":"unreadable","message":"Which part needs a clearer photo"}}. ` +
		"Return only JSON matching this schema: " + string(text)
}

// BuildPrompt renders the extraction prompt: instructions, the tag vocabulary,
// spending categories and the receipt JSON schema.
func BuildPrompt(tags []string, imageCount int, opts PromptOptions) string {
	if opts.NumbersOnly {
		return focusedPrompt(imageCount)
	}
	if opts.ExtractionOnly {
		return extractionPrompt(imageCount)
	}
	tagInstruction := "Add short free-form tags to each line_item when useful."
	if len(tags) > 0 {
		tagInstruction = "Add short tags to each line_item when useful. Prefer tags from this list: " +
			strings.Join(tags, ", ") + ". If no tag in the list fits, you may suggest a single new " +
			"short tag (lowercase snake_case, at most three words); suggested tags are " +
			"reviewed by a human before they become standard tags."
	}
	parts := make([]string, len(domain.SpendingCategories))
	for i, code := range domain.SpendingCategories {
		parts[i] = code + ": " + domain.CategoryDefinitions[code]
	}
	categories := strings.Join(parts, "; ")
	overlap := "List line_items in the exact top-to-bottom order on the receipt."
	if imageCount > 1 {
		overlap = "Neighbouring photos usually repeat a few printed rows. List each printed row only once, " +
			"in top-to-bottom order across all photos. Set source_image to the zero-based index of the photo " +
			"you read the row from. If you did list the same printed row for two adjacent photos, name the " +
			"pair in duplicate_candidates by its zero-based line_items indices, otherwise use an empty list."
	}
	schema := schemaText(imageCount > 1)
	return "You are a receipt analyser. You will be given one or more images of ONE receipt.\n" +
		"    Images are ordered from top to bottom and may overlap. Return ONE complete receipt.\n" +
		fmt.Sprintf("    There are %d input photos. %s\n", imageCount, overlap) +
		"    Preserve genuinely repeated purchases, even when descriptions and prices are identical.\n" +
		"    Number the line_items in the additional field row: 1, 2, 3 and so on, one number per printed row.\n" +
		"    If the receipt is too blurry, cut off, or unreadable to extract reliably, return ONLY\n" +
		"    {\"error\": {\"code\": \"unreadable\", \"message\": \"Explain which part needs a clearer photo\"}}.\n" +
		"    This error response is an alternative to the receipt schema. Do not invent missing values.\n" +
		"    You should analyze the receipt and provide a machine-readable JSON response based on the receipt.\n" +
		"    Determine merchant_name from text that is actually printed on the receipt (store name in the\n" +
		"    header or footer, the address line, a website, or any other written hint).\n" +
		"    Do not guess or infer the company name from a logo, photo, or design; if no printed name exists,\n" +
		"    use the best available written hint.\n" +
		"    " + tagInstruction + "\n" +
		"    Set exactly one spending_category on each line_item using only these codes:\n" +
		"    " + categories + ".\n" +
		"    Use unknown when the text does not support a category; use deposit for Pfand lines.\n" +
		"    Set the top-level category to the single best category for the whole purchase.\n" +
		"    A line such as \"2 x 1,29 EUR\" or \"0,512 kg x 1,99 EUR/kg\" is not a product: it gives the quantity\n" +
		"    and unit_price of the product row directly above it. This applies to weighed goods too: quantity is\n" +
		"    then the weight (0.512) and unit_price the price per kg (1.99). Without such a line quantity is 1.\n" +
		"    Skip advertising lines and department headings. total is the final amount charged for the purchase\n" +
		"    after coupons, never the cash handed over, the change or cash paid out together with a card payment\n" +
		"    (Rückgeld): the card amount is then higher than total.\n" +
		"    Write every amount as a JSON number with a decimal point (1.99), also when the receipt prints 1,99.\n" +
		"    Write compact JSON without indentation or line breaks. Leave out tags when you have none.\n" +
		"    Preserve printed unit prices to four decimal places when present. Copy line totals as printed.\n" +
		"    Use positive unit_price and total_price for deposit/Pfand charges; use negative prices\n" +
		"    for refunds, credits, or deposits returned to the customer.\n" +
		"    Tag every deposit charge or return with `deposit`, and set spending_category to deposit.\n" +
		"    Return tax rates as decimal fractions (0.19 for 19%) or null if missing. Copy tax labels as printed.\n" +
		"    List every row of every printed tax table in taxes, also when a rate appears in more than one table.\n" +
		"    amount is the tax itself, the smallest of the net, tax and gross amounts in that row. tax_total is\n" +
		"    the sum of these amounts. subtotal is the net amount before tax. Copy total as printed,\n" +
		"    never calculate it.\n" +
		"    discount_total is only a discount that lowers total and is not already a line_item, otherwise 0.\n" +
		"    Do not add any additional text or commentary. Only provide the JSON response matching this schema:\n" +
		"\n" +
		"    " + schema + "\n" +
		"    "
}

// SchemaSHA256 fingerprints the receipt validation schema.
func SchemaSHA256() string {
	b, err := json.Marshal(schemaDoc(false))
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
