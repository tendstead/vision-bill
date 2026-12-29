package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/tendstead/vision-bill/internal/domain"
	"github.com/tendstead/vision-bill/internal/llm"
)

type actor struct {
	id     string
	cookie *http.Cookie
}

func (e *testEnv) user(t *testing.T, name string, admin bool) actor {
	t.Helper()
	u, err := e.st.CreateUser(context.Background(), name, "x", admin)
	if err != nil {
		t.Fatal(err)
	}
	return actor{u.ID, &http.Cookie{Name: "vb_session", Value: mustToken(u.ID)}}
}

const receiptBody = `{
 "confidence": 90, "merchant_name": "Shop", "date": "2025-03-04", "time": "12:30",
 "currency": "EUR", "category": "grocery", "payment_method": "cash",
 "subtotal": "3.00", "total": 3.57, "tax_total": 0.57, "discount_total": "0",
 "line_items": [{"description": "Milk", "spending_category": "milk", "quantity": 2, "unit_price": "1.5", "total_price": 3, "tags": ["Dairy"]}],
 "taxes": [{"name": "VAT", "rate": 0.19, "amount": "0.57"}]
}`

func (e *testEnv) seed(t *testing.T, owner actor, body string, status string) string {
	t.Helper()
	r, issues := domain.ParseReceipt([]byte(body), domain.Options{})
	if issues != nil {
		t.Fatal(issues)
	}
	row, err := e.st.PersistReceipt(context.Background(), r, nil, status, status == "verified", &owner.id)
	if err != nil {
		t.Fatal(err)
	}
	return row.ID
}

func TestReceiptReadEndpoints(t *testing.T) {
	e := newEnv(t, true)
	alice, bob := e.user(t, "alice", false), e.user(t, "bob", false)
	id := e.seed(t, alice, receiptBody, "unverified")

	if r := e.do("GET", "/api/v1/receipts", nil); r.Code != 401 {
		t.Fatalf("anon: %d", r.Code)
	}
	list := e.do("GET", "/api/v1/receipts", nil, alice.cookie)
	if list.Code != 200 || !strings.Contains(list.Body.String(), id) {
		t.Fatalf("list: %d %s", list.Code, list.Body)
	}
	if got := e.do("GET", "/api/v1/receipts", nil, bob.cookie).Body.String(); strings.TrimSpace(got) != "[]" {
		t.Fatalf("bob sees %s", got)
	}
	if r := e.do("GET", "/api/v1/receipts/"+id, nil, bob.cookie); r.Code != 404 || r.json(t)["detail"] != "Receipt not found" {
		t.Fatalf("foreign detail: %d %s", r.Code, r.Body)
	}
	d := e.do("GET", "/api/v1/receipts/"+id, nil, alice.cookie)
	if d.Code != 200 {
		t.Fatalf("detail %d %s", d.Code, d.Body)
	}
	body := d.Body.String()
	for _, want := range []string{`"subtotal":"3.00"`, `"total":"3.57"`, `"time":"12:30:00"`, `"quantity":2`, `"rate":0.19`,
		`"unit_price":"1.50"`, `"tags":["Dairy"]`, `"collection_ids":[]`, `"image_path":null`, `"original_description":"Milk"`, `"category_source":"llm"`} {
		if !strings.Contains(body, want) {
			t.Errorf("detail missing %s in %s", want, body)
		}
	}
	// validation
	for path, want := range map[string]string{
		"/api/v1/receipts?limit=0":            "greater_than_equal",
		"/api/v1/receipts?limit=501":          "less_than_equal",
		"/api/v1/receipts?offset=-1":          "greater_than_equal",
		"/api/v1/receipts?limit=abc":          "int_parsing",
		"/api/v1/receipts?date_from=zzz":      "date_from_datetime_parsing",
		"/api/v1/receipts?collection_id=nope": "uuid_parsing",
		"/api/v1/receipts/not-a-uuid":         "uuid_parsing",
	} {
		r := e.do("GET", path, nil, alice.cookie)
		if r.Code != 422 || !strings.Contains(r.Body.String(), want) {
			t.Errorf("%s: %d %s", path, r.Code, r.Body)
		}
	}
	// filters
	for q, n := range map[string]int{"status=verified": 0, "status=unverified,verified": 1, "search=sho": 1, "search=nomatch": 0,
		"date_from=2025-03-05": 0, "date_to=2025-03-04": 1} {
		r := e.do("GET", "/api/v1/receipts?"+q, nil, alice.cookie)
		if got := strings.Count(r.Body.String(), `"merchant_name"`); got != n {
			t.Errorf("%s: %d results, want %d", q, got, n)
		}
	}
}

func TestAdminSeesAllOnlyWhenEnabled(t *testing.T) {
	e := newEnv(t, true)
	alice, admin := e.user(t, "alice", false), e.user(t, "adm", true)
	id := e.seed(t, alice, receiptBody, "unverified")
	if r := e.do("GET", "/api/v1/receipts/"+id, nil, admin.cookie); r.Code != 404 {
		t.Fatalf("admin without flag: %d", r.Code)
	}
	_ = e.cfg.Update(func(c *configT) error { c.Auth.AdminCanSeeAll = true; return nil })
	if r := e.do("GET", "/api/v1/receipts/"+id, nil, admin.cookie); r.Code != 200 {
		t.Fatalf("admin with flag: %d", r.Code)
	}
}

func putBody(mod func(string) string) string { return mod(receiptBody) }

func TestUpdateReceiptRoundingAndQuirk(t *testing.T) {
	e := newEnv(t, true)
	alice := e.user(t, "alice", false)
	id := e.seed(t, alice, receiptBody, "unverified")

	// Exact decimal rounding (approved difference): 1.005 -> 1.01, not 1.00.
	body := strings.Replace(receiptBody, `"subtotal": "3.00"`, `"subtotal": "1.005"`, 1)
	r := e.do("PUT", "/api/v1/receipts/"+id, body, alice.cookie)
	if r.Code != 200 || r.json(t)["subtotal"] != "1.01" {
		t.Fatalf("put: %d %s", r.Code, r.Body)
	}

	// The edit is committed before collection membership is validated.
	missing := "99999999-9999-9999-9999-999999999999"
	body = strings.Replace(receiptBody, `"merchant_name": "Shop"`, `"merchant_name": "Renamed", "collection_ids": ["`+missing+`"]`, 1)
	r = e.do("PUT", "/api/v1/receipts/"+id, body, alice.cookie)
	if r.Code != 404 || r.json(t)["detail"] != "Collection not found" {
		t.Fatalf("bad collection: %d %s", r.Code, r.Body)
	}
	if got := e.do("GET", "/api/v1/receipts/"+id, nil, alice.cookie).json(t)["receipt"].(map[string]any)["merchant_name"]; got != "Renamed" {
		t.Fatalf("edit should persist, got %v", got)
	}

	// Errors: unknown receipt, validation, bad time, foreign id.
	if r := e.do("PUT", "/api/v1/receipts/"+missing, receiptBody, alice.cookie); r.Code != 404 || r.json(t)["detail"] != "Receipt not found" {
		t.Fatalf("unknown: %d %s", r.Code, r.Body)
	}
	if r := e.do("PUT", "/api/v1/receipts/"+id, `{"confidence": 1}`, alice.cookie); r.Code != 422 {
		t.Fatalf("invalid: %d", r.Code)
	}
	bad := strings.Replace(receiptBody, `"time": "12:30"`, `"time": "noon"`, 1)
	if r := e.do("PUT", "/api/v1/receipts/"+id, bad, alice.cookie); r.Code != 422 || r.json(t)["detail"] != "Invalid isoformat string: 'noon'" {
		t.Fatalf("bad time: %d %s", r.Code, r.Body)
	}
	foreign := strings.Replace(receiptBody, `{"description": "Milk"`, `{"id": "`+missing+`", "description": "Milk"`, 1)
	if r := e.do("PUT", "/api/v1/receipts/"+id, foreign, alice.cookie); r.Code != 422 || r.json(t)["detail"] != "Line item id does not belong to this receipt" {
		t.Fatalf("foreign line id: %d %s", r.Code, r.Body)
	}
}

func TestUpdatePreservesCategoryDecisionsAndHistory(t *testing.T) {
	e := newEnv(t, true)
	alice := e.user(t, "alice", false)
	id := e.seed(t, alice, receiptBody, "unverified")
	d := e.do("GET", "/api/v1/receipts/"+id, nil, alice.cookie).json(t)
	item := d["line_items"].([]any)[0].(map[string]any)

	// Changing the category with remember_category stores user source + alias.
	body := strings.Replace(receiptBody, `{"description": "Milk", "spending_category": "milk"`,
		`{"id": "`+item["id"].(string)+`", "remember_category": true, "description": "Milk", "spending_category": "cheese"`, 1)
	if r := e.do("PUT", "/api/v1/receipts/"+id, body, alice.cookie); r.Code != 200 {
		t.Fatalf("%d %s", r.Code, r.Body)
	}
	item = e.do("GET", "/api/v1/receipts/"+id, nil, alice.cookie).json(t)["line_items"].([]any)[0].(map[string]any)
	if item["spending_category"] != "cheese" || item["category_source"] != "user" || item["id"] == nil {
		t.Fatalf("item %v", item)
	}
	r := e.do("GET", "/api/v1/tags/category-suggestion?merchant_name=SHOP&description=milk", nil, alice.cookie)
	if j := r.json(t); j["category"] != "cheese" || j["source"] != "history" {
		t.Fatalf("suggestion %s", r.Body)
	}
	// A new receipt with the same merchant/description takes the remembered category.
	id2 := e.seed(t, alice, receiptBody, "unverified")
	item2 := e.do("GET", "/api/v1/receipts/"+id2, nil, alice.cookie).json(t)["line_items"].([]any)[0].(map[string]any)
	if item2["spending_category"] != "cheese" || item2["category_source"] != "history" {
		t.Fatalf("history not applied: %v", item2)
	}
}

func TestCollectionsAndTags(t *testing.T) {
	e := newEnv(t, true)
	alice, bob := e.user(t, "alice", false), e.user(t, "bob", false)
	rid := e.seed(t, alice, receiptBody, "verified")

	if r := e.do("GET", "/api/v1/collections/active", nil, alice.cookie); r.Code != 204 || r.Body.Len() != 0 {
		t.Fatalf("active none: %d %q", r.Code, r.Body)
	}
	c := e.do("POST", "/api/v1/collections", `{"name": "  Trip   2025 ", "color": "#abc", "start_date": "2025-01-01", "end_date": "2025-02-01", "active": true}`, alice.cookie)
	if c.Code != 201 {
		t.Fatalf("create: %d %s", c.Code, c.Body)
	}
	cj := c.json(t)
	cid := cj["id"].(string)
	if cj["name"] != "Trip 2025" || cj["active"] != true || cj["start_date"] != "2025-01-01" {
		t.Fatalf("created %v", cj)
	}
	for body, want := range map[string]int{
		`{"name": "trip 2025"}`:         409,
		`{"name": "   "}`:               422,
		`{"name": "x", "color": "red"}`: 422,
		`{"name": "x", "start_date": "2025-05-01", "end_date": "2025-01-01"}`: 422,
		`{}`: 422,
	} {
		if r := e.do("POST", "/api/v1/collections", body, alice.cookie); r.Code != want {
			t.Errorf("%s: %d %s", body, r.Code, r.Body)
		}
	}
	if r := e.do("POST", "/api/v1/collections/"+cid+"/receipts/"+rid, nil, alice.cookie); r.Code != 200 || r.json(t)["assigned"] != true {
		t.Fatalf("assign: %d %s", r.Code, r.Body)
	}
	if r := e.do("POST", "/api/v1/collections/"+cid+"/receipts/"+rid, nil, bob.cookie); r.Code != 404 {
		t.Fatalf("bob assign: %d", r.Code)
	}
	list := e.do("GET", "/api/v1/collections", nil, alice.cookie)
	if !strings.Contains(list.Body.String(), `"receipt_count":1`) || !strings.Contains(list.Body.String(), `"totals":[{"currency":"EUR","total":"3.57"}]`) {
		t.Fatalf("list: %s", list.Body)
	}
	det := e.do("GET", "/api/v1/collections/"+cid, nil, alice.cookie)
	if det.Code != 200 || !strings.Contains(det.Body.String(), rid) {
		t.Fatalf("detail: %d %s", det.Code, det.Body)
	}
	if r := e.do("GET", "/api/v1/collections/"+cid, nil, bob.cookie); r.Code != 404 {
		t.Fatalf("bob detail: %d", r.Code)
	}
	if r := e.do("GET", "/api/v1/receipts/"+rid, nil, alice.cookie); !strings.Contains(r.Body.String(), `"collection_ids":["`+cid+`"]`) {
		t.Fatalf("receipt collections: %s", r.Body)
	}
	if r := e.do("GET", "/api/v1/receipts?collection_id="+cid, nil, alice.cookie); !strings.Contains(r.Body.String(), rid) {
		t.Fatalf("filter: %s", r.Body)
	}
	// second active collection deactivates the first
	c2 := e.do("POST", "/api/v1/collections", `{"name": "Other"}`, alice.cookie).json(t)["id"].(string)
	if r := e.do("POST", "/api/v1/collections/"+c2+"/activate", nil, alice.cookie); r.Code != 200 || r.json(t)["active"] != true {
		t.Fatalf("activate: %d %s", r.Code, r.Body)
	}
	if r := e.do("GET", "/api/v1/collections/active", nil, alice.cookie); r.json(t)["id"] != c2 {
		t.Fatalf("active: %s", r.Body)
	}
	if r := e.do("POST", "/api/v1/collections/"+c2+"/deactivate", nil, alice.cookie); r.json(t)["active"] != false {
		t.Fatalf("deactivate: %s", r.Body)
	}
	if r := e.do("PATCH", "/api/v1/collections/"+cid, `{"name": "Renamed", "color": "#123456"}`, alice.cookie); r.Code != 200 || r.json(t)["name"] != "Renamed" {
		t.Fatalf("patch: %d %s", r.Code, r.Body)
	}
	if r := e.do("PATCH", "/api/v1/collections/"+cid, `{"name": "Other"}`, alice.cookie); r.Code != 409 {
		t.Fatalf("patch conflict: %d", r.Code)
	}
	if r := e.do("DELETE", "/api/v1/collections/"+cid+"/receipts/"+rid, nil, alice.cookie); r.Code != 204 {
		t.Fatalf("unassign: %d", r.Code)
	}
	if r := e.do("DELETE", "/api/v1/collections/"+cid+"/receipts/"+rid, nil, alice.cookie); r.Code != 404 || r.json(t)["detail"] != "Not assigned" {
		t.Fatalf("unassign twice: %d %s", r.Code, r.Body)
	}
	if r := e.do("DELETE", "/api/v1/collections/"+cid, nil, alice.cookie); r.Code != 204 {
		t.Fatalf("delete: %d", r.Code)
	}
	if r := e.do("DELETE", "/api/v1/collections/"+cid, nil, alice.cookie); r.Code != 404 {
		t.Fatalf("delete twice: %d", r.Code)
	}

	// tags
	if r := e.do("GET", "/api/v1/tags", nil, alice.cookie); r.Code != 200 || !strings.Contains(r.Body.String(), `"deposit"`) {
		t.Fatalf("tags: %s", r.Body)
	}
	if r := e.do("POST", "/api/v1/tags", `{"name": "  New   TAG "}`, alice.cookie); r.Code != 201 || r.json(t)["name"] != "new tag" || r.json(t)["created"] != true {
		t.Fatalf("create tag: %d %s", r.Code, r.Body)
	}
	if r := e.do("POST", "/api/v1/tags", `{"name": "new tag"}`, alice.cookie); r.Code != 200 || r.json(t)["created"] != false {
		t.Fatalf("existing tag: %d %s", r.Code, r.Body)
	}
	if r := e.do("POST", "/api/v1/tags", `{"name": "   "}`, alice.cookie); r.Code != 422 || r.json(t)["detail"] != "Tag name must not be blank" {
		t.Fatalf("blank tag: %d %s", r.Code, r.Body)
	}
	if r := e.do("GET", "/api/v1/tags/categories", nil, alice.cookie); !strings.HasPrefix(r.Body.String(), `[{"code":"unknown"},{"code":"other"}`) {
		t.Fatalf("categories: %s", r.Body)
	}
}

func TestCollectionTotalsFollowReceiptVisibility(t *testing.T) {
	e := newEnv(t, true)
	alice, bob, admin := e.user(t, "alice", false), e.user(t, "bob", false), e.user(t, "admin", true)
	visible := e.seed(t, alice, receiptBody, "verified")
	hiddenEUR := e.seed(t, bob, receiptBody, "verified")
	hiddenUSD := e.seed(t, bob, strings.Replace(receiptBody, `"EUR"`, `"USD"`, 1), "verified")
	const path = "/api/v1/collections"
	collectionID := e.do("POST", path, `{"name":"Mixed ownership"}`, alice.cookie).json(t)["id"].(string)
	for _, id := range []string{visible, hiddenEUR, hiddenUSD} {
		if err := e.st.AssignReceipt(t.Context(), collectionID, id); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.cfg.Update(func(c *configT) error { c.Auth.AdminCanSeeAll = true; return nil }); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name     string
		viewer   actor
		receipts []string
		totals   []domain.CurrencyTotal
	}{
		{"owner", alice, []string{visible}, []domain.CurrencyTotal{{Currency: "EUR", Total: "3.57"}}},
		{"admin with broader access", admin, []string{visible, hiddenEUR, hiddenUSD}, []domain.CurrencyTotal{{Currency: "EUR", Total: "7.14"}, {Currency: "USD", Total: "3.57"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			list := e.do("GET", path, nil, tc.viewer.cookie)
			var summaries []struct {
				ID           string
				ReceiptCount int `json:"receipt_count"`
				Totals       []domain.CurrencyTotal
			}
			if err := json.Unmarshal(list.Body.Bytes(), &summaries); list.Code != 200 || err != nil {
				t.Fatalf("list: %d %s (%v)", list.Code, list.Body, err)
			}
			if len(summaries) != 1 || summaries[0].ID != collectionID || summaries[0].ReceiptCount != len(tc.receipts) || !slices.Equal(summaries[0].Totals, tc.totals) {
				t.Errorf("unexpected collection summary: %s", list.Body)
			}
			detail := e.do("GET", path+"/"+collectionID, nil, tc.viewer.cookie)
			var collection struct {
				Receipts []struct{ ID string }
				Totals   []domain.CurrencyTotal
			}
			if err := json.Unmarshal(detail.Body.Bytes(), &collection); detail.Code != 200 || err != nil {
				t.Fatalf("detail: %d %s (%v)", detail.Code, detail.Body, err)
			}
			var ids []string
			for _, receipt := range collection.Receipts {
				ids = append(ids, receipt.ID)
			}
			wantIDs := slices.Clone(tc.receipts)
			slices.Sort(ids)
			slices.Sort(wantIDs)
			if !slices.Equal(ids, wantIDs) || !slices.Equal(collection.Totals, tc.totals) {
				t.Errorf("detail receipts = %v, totals = %v, want %v and %v", ids, collection.Totals, wantIDs, tc.totals)
			}
		})
	}
}

func TestReceiptCollectionEditPreservesHiddenMemberships(t *testing.T) {
	e := newEnv(t, true)
	alice, bob, admin := e.user(t, "alice", false), e.user(t, "bob", false), e.user(t, "admin", true)
	rid := e.seed(t, alice, receiptBody, "verified")
	createCollection := func(name string, owner actor) string {
		r := e.do("POST", "/api/v1/collections", map[string]string{"name": name}, owner.cookie)
		if r.Code != 201 {
			t.Fatalf("create collection: %d %s", r.Code, r.Body)
		}
		return r.json(t)["id"].(string)
	}
	old := createCollection("Previous", alice)
	selected := createCollection("Selected", alice)
	hidden := createCollection("Hidden", bob)
	for _, id := range []string{old, hidden} {
		if err := e.st.AssignReceipt(t.Context(), id, rid); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.cfg.Update(func(c *configT) error { c.Auth.AdminCanSeeAll = true; return nil }); err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/receipts/" + rid
	checkMemberships := func(viewer actor, want ...string) {
		t.Helper()
		r := e.do("GET", path, nil, viewer.cookie)
		var receipt struct {
			CollectionIDs []string `json:"collection_ids"`
		}
		if err := json.Unmarshal(r.Body.Bytes(), &receipt); r.Code != 200 || err != nil {
			t.Fatalf("detail: %d %s (%v)", r.Code, r.Body, err)
		}
		slices.Sort(receipt.CollectionIDs)
		slices.Sort(want)
		if !slices.Equal(receipt.CollectionIDs, want) {
			t.Errorf("viewer %s got memberships %v, want %v", viewer.id, receipt.CollectionIDs, want)
		}
	}
	checkMemberships(alice, old)
	setSelection := func(selection string) {
		t.Helper()
		body := strings.Replace(receiptBody, `"confidence": 90`, `"confidence": 90, "collection_ids": `+selection, 1)
		if r := e.do("PUT", path, body, alice.cookie); r.Code != 200 {
			t.Fatalf("edit selection %s: %d %s", selection, r.Code, r.Body)
		}
	}
	setSelection(`["` + selected + `"]`)
	checkMemberships(alice, selected)
	checkMemberships(admin, hidden, selected)
	setSelection(`[]`)
	checkMemberships(alice)
	checkMemberships(admin, hidden)
}

func TestVATReviewAndProfileIsolation(t *testing.T) {
	e := newEnv(t, true)
	alice, bob := e.user(t, "alice", false), e.user(t, "bob", false)
	makeReceipt := func(owner actor, raw string) string {
		t.Helper()
		body := strings.Replace(receiptBody, `"rate": 0.19`, `"rate": `+raw, 1)
		extracted, err := llm.ParseResponse(body, 1)
		if err != nil {
			t.Fatal(err)
		}
		row, err := e.st.PersistReceipt(context.Background(), extracted, nil, "verified", true, &owner.id)
		if err != nil {
			t.Fatal(err)
		}
		return "/api/v1/receipts/" + row.ID
	}
	type vatDetails struct {
		Receipt struct {
			Verified bool `json:"verified"`
		} `json:"receipt"`
		Taxes       []domain.TaxLineRow    `json:"taxes"`
		KnownVAT    []domain.VATRateOption `json:"known_vat_rates"`
		ArchivedVAT []domain.VATRateOption `json:"archived_vat_rates"`
	}
	details := func(owner actor, path string) vatDetails {
		t.Helper()
		got := e.do("GET", path, nil, owner.cookie)
		if got.Code != http.StatusOK {
			t.Fatalf("receipt details: %d %s", got.Code, got.Body)
		}
		var d vatDetails
		if err := json.Unmarshal(got.Body.Bytes(), &d); err != nil {
			t.Fatalf("decode VAT receipt details: %v", err)
		}
		if len(d.Taxes) != 1 {
			t.Fatalf("want one tax row, got %d: %+v", len(d.Taxes), d.Taxes)
		}
		return d
	}
	review := func(owner actor, path, taxID, body string, status int) {
		t.Helper()
		got := e.do("POST", path+"/taxes/"+taxID+"/review", body, owner.cookie)
		if got.Code != status {
			t.Fatalf("review: got %d, want %d: %s", got.Code, status, got.Body)
		}
	}

	known := details(alice, makeReceipt(alice, "7"))
	if known.Taxes[0].Name != "VAT 7%" || !known.Receipt.Verified || known.Taxes[0].VATReview != nil {
		t.Fatalf("single known rate lost bypass: %+v", known)
	}
	unfamiliar := makeReceipt(alice, `"8%"`)
	unknown := details(alice, unfamiliar)
	tax := unknown.Taxes[0]
	if unknown.Receipt.Verified || tax.VATReview == nil || *tax.VATReview != "unfamiliar" ||
		tax.OriginalName == nil || *tax.OriginalName != "VAT" || tax.ExtractedRate == nil || *tax.ExtractedRate != "8%" ||
		tax.Rate == nil || *tax.Rate != 0.08 || tax.Name != "VAT 8%" ||
		len(unknown.KnownVAT) != 2 || unknown.KnownVAT[0].Label != "VAT 19%" || unknown.KnownVAT[1].Label != "VAT 7%" {
		t.Fatalf("unfamiliar review missing evidence: %+v", unknown)
	}
	if got := e.do("POST", unfamiliar+"/verify", nil, alice.cookie); got.Code != 409 {
		t.Fatalf("verified pending VAT: %d %s", got.Code, got.Body)
	}
	edit := strings.Replace(receiptBody, `"name": "VAT", "rate": 0.19`,
		`"id":"`+tax.ID+`","name":"VAT 8%","rate":0.08`, 1)
	for _, forged := range []string{receiptBody, strings.Replace(edit, "VAT 8%", "Service", 1), strings.Replace(edit, `"rate":0.08`, `"rate":0.08,"tax_kind":"exception"`, 1)} {
		if got := e.do("PUT", unfamiliar, forged, alice.cookie); got.Code != 422 {
			t.Fatalf("pending review bypass: %d", got.Code)
		}
	}
	if got := e.do("PUT", unfamiliar, edit, alice.cookie); got.Code != 200 {
		t.Fatalf("receipt edit failed: %d %s", got.Code, got.Body)
	}
	if saved := details(alice, unfamiliar).Taxes[0]; saved.ID != tax.ID || saved.VATReview == nil ||
		saved.OriginalName == nil || *saved.OriginalName != "VAT" {
		t.Fatalf("receipt edit lost VAT evidence: %+v", saved)
	}
	review(bob, unfamiliar, tax.ID, `{"action":"remember"}`, 404)
	review(alice, unfamiliar, tax.ID, `{"action":"use"}`, 204)
	if got := details(alice, unfamiliar).Taxes[0]; got.Kind != "exception" || got.VATReview != nil || got.Rate == nil || *got.Rate != 0.08 {
		t.Fatalf("receipt-only confirmation changed rate: %+v", got)
	}
	if got := e.do("POST", unfamiliar+"/verify", nil, alice.cookie); got.Code != 200 {
		t.Fatalf("confirmed VAT cannot verify: %d %s", got.Code, got.Body)
	}

	rememberPath := makeReceipt(alice, "8")
	rememberTax := details(alice, rememberPath).Taxes[0]
	review(alice, rememberPath, rememberTax.ID, `{"action":"remember"}`, 204)
	if !details(alice, makeReceipt(alice, "0.08")).Receipt.Verified {
		t.Fatal("remembered rate still needs review for the owner")
	}
	if details(bob, makeReceipt(bob, "0.08")).Receipt.Verified {
		t.Fatal("remembered rate leaked to a different profile")
	}

	setArchived := func(owner actor, body string, status int) {
		t.Helper()
		if got := e.do("PUT", "/api/v1/vat-profile/rates", body, owner.cookie); got.Code != status {
			t.Fatalf("archive rate: got %d, want %d: %s", got.Code, status, got.Body)
		}
	}
	setArchived(bob, `{"rate":"0.08","archived":true}`, 422)
	setArchived(alice, `{"rate":"0.19","archived":true}`, 204)
	setArchived(alice, `{"rate":"0.08","archived":true}`, 204)
	historical := strings.Replace(receiptBody, `"name": "VAT", "rate": 0.19`, `"id":"`+rememberTax.ID+`","tax_kind":"registered","name":"VAT 8%","rate":0.08`, 1)
	if got := e.do("PUT", rememberPath, historical, alice.cookie); got.Code != 200 {
		t.Fatalf("archived reference lost: %d %s", got.Code, got.Body)
	}
	if saved := details(alice, rememberPath).Taxes[0]; saved.Kind != "registered" || saved.ID != rememberTax.ID || saved.ExtractedRate == nil || *saved.ExtractedRate != "8" {
		t.Fatalf("lost reference or evidence: %+v", saved)
	}
	if old := details(alice, unfamiliar); !old.Receipt.Verified || old.Taxes[0].VATReview != nil {
		t.Fatal("archiving reopened a prior VAT decision")
	}
	archivedPath := makeReceipt(alice, "19")
	archived := details(alice, archivedPath)
	if archived.Receipt.Verified || archived.Taxes[0].VATReview == nil || len(archived.ArchivedVAT) != 2 ||
		archived.ArchivedVAT[0].Rate != "0.19" || archived.ArchivedVAT[1].Rate != "0.08" ||
		len(archived.KnownVAT) != 1 || archived.KnownVAT[0].Rate != "0.07" {
		t.Fatalf("archived rates did not return as separate review choices: %+v", archived)
	}
	if !details(bob, makeReceipt(bob, "19")).Receipt.Verified {
		t.Fatal("archiving a default rate affected another user")
	}
	review(alice, archivedPath, archived.Taxes[0].ID, `{"action":"correct","rate":"0.19"}`, 422)
	review(alice, archivedPath, archived.Taxes[0].ID, `{"action":"remember"}`, 422)
	review(alice, archivedPath, archived.Taxes[0].ID, `{"action":"use"}`, 204)
	restorePath := makeReceipt(alice, "19")
	restoredRow := details(alice, restorePath).Taxes[0]
	if restoredRow.VATReview == nil {
		t.Fatal("using an archived rate once restored it")
	}
	review(alice, restorePath, restoredRow.ID, `{"action":"restore"}`, 204)
	if details(alice, restorePath).Taxes[0].VATReview != nil ||
		!details(alice, makeReceipt(alice, "19")).Receipt.Verified {
		t.Fatal("restoring a rate did not resolve the row and reactivate the rate")
	}
	setArchived(alice, `{"rate":"0.08","archived":false}`, 204)
	if !details(alice, makeReceipt(alice, "8")).Receipt.Verified {
		t.Fatal("restoring a remembered rate did not reactivate it")
	}

	for _, raw := range []string{"1", "null"} {
		path := makeReceipt(alice, raw)
		row := details(alice, path).Taxes[0]
		want := "ambiguous"
		if raw == "null" {
			want = "missing"
		}
		if row.Rate != nil || row.VATReview == nil || *row.VATReview != want {
			t.Fatalf("rate %s should require %s review: %+v", raw, want, row)
		}
		review(alice, path, row.ID, `{"action":"remember"}`, 422)
		review(alice, path, row.ID, `{"action":"correct","rate":"0.07"}`, 204)
		corrected := details(alice, path).Taxes[0]
		if corrected.VATReview != nil || corrected.Name != "VAT 7%" || corrected.Rate == nil || *corrected.Rate != 0.07 {
			t.Fatalf("correction not saved: %+v", corrected)
		}
	}
	missing := makeReceipt(alice, "null")
	missingTax := details(alice, missing).Taxes[0]
	review(alice, missing, missingTax.ID, `{"action":"unknown"}`, 204)
	if got := details(alice, missing).Taxes[0]; got.Rate != nil || got.VATReview != nil {
		t.Fatalf("keeping the rate unknown introduced a value or review: %+v", got)
	}
}

func TestManualTaxEditsRequireRegisteredRate(t *testing.T) {
	e := newEnv(t, true)
	owner := e.user(t, "owner", false)
	id := e.seed(t, owner, receiptBody, "unverified")
	path := "/api/v1/receipts/" + id
	other := e.user(t, "other", false)
	for _, fields := range []string{
		`"tax_kind":"registered","name":"VAT","rate":0.17`,
		`"tax_kind":"other","name":"USt.","rate":0.17`,
		`"tax_kind":"exception","name":"VAT","rate":0.17`,
		`"name":"Tax A","rate":0.19`,
		`"name":"VAT","rate":0.19,"vat_owner":"` + other.id + `"`,
	} {
		forged := strings.Replace(receiptBody, `"name": "VAT", "rate": 0.19`, fields, 1)
		if got := e.do("PUT", path, forged, owner.cookie); got.Code != 422 {
			t.Fatalf("invalid assignment accepted: %s (%d)", fields, got.Code)
		}
	}
	body := strings.Replace(receiptBody, `"name": "VAT", "rate": 0.19`, `"name": "Custom VAT", "rate": 19`, 1)
	if got := e.do("PUT", path, body, owner.cookie); got.Code != 422 {
		t.Fatalf("arbitrary manual VAT accepted: %d %s", got.Code, got.Body)
	}
}
