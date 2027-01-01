package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shopspring/decimal"
	"github.com/tendstead/vision-bill/internal/domain"
	"github.com/tendstead/vision-bill/internal/store"
)

var habitMoney = regexp.MustCompile(`^[0-9]{1,12}(\.[0-9]{1,2})?$`)

// Both routes use the same selection. Reject ambiguous input rather than
// accidentally sending a broader selection to the model.
func readHabitFilter(w http.ResponseWriter, r *http.Request, preview bool) (store.HabitFilter, bool) {
	p := newParams(r)
	f := store.HabitFilter{Mode: "habits", Locale: "en"}
	invalid := func(field string) { p.fail("body", field, "value_error", "Invalid spending analysis filter", nil, nil) }
	var fields map[string]json.RawMessage
	if r.ContentLength == 0 {
		f.Weeks = p.intParam("weeks", 0, 1, 52)
		f.Receipts = p.intParam("receipts", 0, 1, 200)
		if lang, ok := p.has("locale"); ok {
			f.Locale = lang
		}
		for k, v := range r.URL.Query() {
			if len(v) != 1 || (k != "weeks" && k != "receipts" && k != "locale") {
				p.fail("query", k, "value_error", "Unexpected parameter", nil, nil)
			}
		}
	} else {
		if !decodeJSON(w, r, &fields) {
			return f, false
		}
		data, _ := json.Marshal(fields)
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.DisallowUnknownFields()
		if r.URL.RawQuery != "" || dec.Decode(&f) != nil {
			invalid("selection")
			return f, p.ok(w)
		}
		for key, val := range fields {
			if key != strings.ToLower(key) || string(val) == "null" || string(val) == `""` {
				invalid(key)
			}
		}
	}
	scopes := 0
	for key, bounds := range map[string][2]int{"weeks": {f.Weeks, 52}, "months": {f.Months, 24}, "receipts": {f.Receipts, 200}} {
		if fields[key] != nil || bounds[0] != 0 {
			scopes++
			if bounds[0] < 1 || bounds[0] > bounds[1] {
				invalid(key)
			}
		}
	}
	if f.DateFrom != "" || f.DateTo != "" {
		scopes++
		from, e1 := time.Parse(time.DateOnly, f.DateFrom)
		to, e2 := time.Parse(time.DateOnly, f.DateTo)
		if e1 != nil || e2 != nil || from.Year() < 1 || from.After(to) {
			invalid("date_from")
		}
	}
	if scopes == 0 {
		f.Weeks = 4
	}
	if scopes > 1 {
		invalid("period")
	}
	if f.Locale != "en" && f.Locale != "de" {
		invalid("locale")
	}
	if _, ok := habitTasks[f.Mode]; !ok {
		invalid("mode")
	}
	if f.CollectionID != "" {
		id, ok := domain.CanonicalUUID(f.CollectionID)
		if !ok {
			invalid("collection_id")
		}
		f.CollectionID = id
	}
	if f.ReceiptIDs != nil && (len(f.ReceiptIDs) < 1 || len(f.ReceiptIDs) > 200) {
		invalid("receipt_ids")
	}
	seen := map[string]bool{}
	for i, raw := range f.ReceiptIDs {
		id, ok := domain.CanonicalUUID(raw)
		if !ok || seen[id] {
			invalid("receipt_ids")
			break
		}
		seen[id] = true
		f.ReceiptIDs[i] = id
	}
	validText := func(s string, n int) bool {
		return strings.TrimSpace(s) != "" && !strings.ContainsRune(s, 0) && utf8.RuneCountInString(s) <= n
	}
	if f.Mode == "question" && !preview {
		if !validText(f.Question, 500) {
			invalid("question")
		}
		f.Question = strings.TrimSpace(f.Question)
	} else if fields["question"] != nil {
		invalid("question")
	}
	if len(f.Merchants) > 50 {
		invalid("merchants")
	}
	for _, m := range f.Merchants {
		if !validText(m, 255) {
			invalid("merchants")
			break
		}
	}
	if f.Product != "" && !validText(f.Product, 255) {
		invalid("product")
	}
	if f.ProductSearch != "" && (!preview || !validText(f.ProductSearch, 255)) {
		invalid("product_search")
	}
	if f.GroupProducts && len(f.Products) < 2 {
		invalid("group_products")
	}
	if f.Products != nil && (len(f.Products) == 0 || len(f.Products) > 8 || f.Product != "") {
		invalid("products")
	}
	seenProducts := map[store.HabitProduct]bool{}
	for _, product := range f.Products {
		if !validText(product.Description, 255) || !validText(product.Merchant, 255) || seenProducts[product] {
			invalid("products")
			break
		}
		seenProducts[product] = true
	}
	if f.Category != "" && !validText(f.Category, 50) {
		invalid("category")
	}
	if (f.MinTotal != "" && !habitMoney.MatchString(f.MinTotal)) || (f.MaxTotal != "" && !habitMoney.MatchString(f.MaxTotal)) {
		invalid("total")
	} else if f.MinTotal != "" && f.MaxTotal != "" && decimal.RequireFromString(f.MinTotal).GreaterThan(decimal.RequireFromString(f.MaxTotal)) {
		invalid("max_total")
	}
	return f, p.ok(w)
}

func (s *Server) habitPreview(w http.ResponseWriter, r *http.Request, u userView) {
	f, ok := readHabitFilter(w, r, true)
	if !ok {
		return
	}
	preview, err := s.db().HabitPreview(r.Context(), u.ID, s.opts.Now(), f)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, preview)
}
