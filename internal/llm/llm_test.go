package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const goodReceipt = `{"confidence": 90, "merchant_name": "Shop", "date": "2025-03-04", "currency": "EUR", "category": "grocery",
 "line_items": [{"description": "Milk", "spending_category": "milk", "quantity": 1, "unit_price": "1.00", "total_price": "1.00", "tags": []}],
 "subtotal": "1.00", "total": "1.00"}`

func TestModelCatalogRequiresAnArray(t *testing.T) {
	for _, tc := range []struct {
		body      string
		wantError bool
	}{
		{`{"error":"temporarily unavailable"}`, true},
		{`{"models":[]}`, false},
	} {
		t.Run(tc.body, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			providers := []Provider{NewOllama(srv.URL, 0, time.Second), NewOpenAI(srv.URL, "", 0, time.Second)}
			for _, p := range providers {
				models, err := p.Models(context.Background())
				if len(models) != 0 || (err != nil) != tc.wantError {
					t.Errorf("%s: models=%v err=%v, want error=%v", p.Kind(), models, err, tc.wantError)
				}
			}
		})
	}
}

func TestParseOllamaHost(t *testing.T) {
	cases := map[string]string{
		"localhost:11434":            "http://localhost:11434",
		"localhost":                  "http://localhost:11434",
		"host.docker.internal:11434": "http://host.docker.internal:11434",
		"http://gpu-box":             "http://gpu-box:80",
		"https://ollama.example.com": "https://ollama.example.com:443",
		"http://x:9000/prefix/":      "http://x:9000/prefix",
		"":                           "http://127.0.0.1:11434",
		"http://[::1]:11434":         "http://[::1]:11434",
	}
	for in, want := range cases {
		if got := ParseOllamaHost(in); got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
}

type ollamaStub struct {
	mu      sync.Mutex
	replies []string
	chats   []map[string]any
}

func (s *ollamaStub) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/tags", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"models":[{"model":"vis:1","digest":"abc","details":{"parameter_size":"7B"}},{"model":"text:1"}]}`))
	})
	mux.HandleFunc("POST /api/show", func(w http.ResponseWriter, r *http.Request) {
		var b map[string]string
		_ = json.NewDecoder(r.Body).Decode(&b)
		caps := `["completion"]`
		if b["model"] == "vis:1" {
			caps = `["completion","vision"]`
		}
		_, _ = w.Write([]byte(`{"capabilities":` + caps + `}`))
	})
	mux.HandleFunc("POST /api/chat", func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		s.mu.Lock()
		s.chats = append(s.chats, b)
		reply := ""
		if len(s.replies) > 0 {
			reply, s.replies = s.replies[0], s.replies[1:]
		}
		s.mu.Unlock()
		out, _ := json.Marshal(map[string]any{"message": map[string]string{"role": "assistant", "content": reply}})
		_, _ = w.Write(out)
	})
	return mux
}

func testImages(name string) []Image {
	return []Image{{Name: name, Data: []byte("\x89PNGfake")}}
}

func TestOllamaModelsAndAnalyse(t *testing.T) {
	stub := &ollamaStub{replies: []string{"not json at all", "```json\n" + goodReceipt + "\n```"}}
	srv := httptest.NewServer(stub.handler())
	defer srv.Close()
	p := NewOllama(srv.URL, 0.3, 10*time.Second)
	ctx := context.Background()
	if !p.CheckConnection(ctx) {
		t.Fatal("should be reachable")
	}
	models, err := p.Models(ctx)
	if err != nil || len(models) != 1 || models[0].ID != "vis:1" || *models[0].ParameterSize != "7B" || *models[0].Digest != "abc" {
		t.Fatalf("models %+v %v", models, err)
	}
	a, err := Analyse(ctx, p, "vis:1", testImages("temp_x.png"), []string{"food"}, PromptOptions{}, ChatOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if a.Attempts != 2 || a.Receipt.MerchantName != "Shop" {
		t.Fatalf("%+v", a)
	}
	// The retry names the error but leaves out the failed output.
	msgs := stub.chats[1]["messages"].([]any)
	if retry := msgs[0].(map[string]any)["content"].(string); len(msgs) != 1 || strings.Contains(retry, "not json at all") ||
		!strings.Contains(retry, "A previous answer was rejected") {
		t.Fatalf("repair messages: %v", msgs)
	}
	first := stub.chats[0]
	if first["stream"] != false || first["options"].(map[string]any)["temperature"] != 0.3 {
		t.Fatalf("request %v", first)
	}
	if imgs := first["messages"].([]any)[0].(map[string]any)["images"].([]any); len(imgs) != 1 {
		t.Fatalf("images %v", imgs)
	}
	p.SetTemperature(0.9)
	stub.replies = []string{goodReceipt}
	if _, err := Analyse(ctx, p, "vis:1", testImages("a.png"), nil, PromptOptions{}, ChatOptions{}); err != nil {
		t.Fatal(err)
	}
	if stub.chats[len(stub.chats)-1]["options"].(map[string]any)["temperature"] != 0.9 {
		t.Fatal("runtime temperature not applied")
	}
}

func TestAnalyseFailureModes(t *testing.T) {
	ctx := context.Background()
	run := func(replies ...string) error {
		stub := &ollamaStub{replies: replies}
		srv := httptest.NewServer(stub.handler())
		defer srv.Close()
		_, err := Analyse(ctx, NewOllama(srv.URL, 0, time.Second), "m", testImages("a.png"), nil, PromptOptions{}, ChatOptions{})
		return err
	}
	var unreadable *UnreadableError
	if err := run(`{"error": {"code": "unreadable", "message": "bottom is cut off"}}`); !errors.As(err, &unreadable) || unreadable.Message != "bottom is cut off" {
		t.Fatalf("unreadable: %v", err)
	}
	if err := run("Please provide an image so I can help"); err == nil || !strings.Contains(err.Error(), "cannot process images") {
		t.Fatalf("no-vision: %v", err)
	}
	if err := run("bad", "bad", "bad"); err == nil || !strings.Contains(err.Error(), "after 3 attempts") {
		t.Fatalf("exhausted: %v", err)
	}
	// Empty replies count as attempts but add no repair message.
	if err := run("", "", ""); err == nil || !strings.Contains(err.Error(), "after 3 attempts") {
		t.Fatalf("empty: %v", err)
	}
	if _, err := Analyse(ctx, NewOllama("http://127.0.0.1:1", 0, 300*time.Millisecond), "m", testImages("a.png"), nil, PromptOptions{}, ChatOptions{}); err == nil {
		t.Fatal("expected connection error")
	}
}

func TestOpenAIProvider(t *testing.T) {
	var gotAuth string
	var chat map[string]any
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/models", func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		// llama.cpp hybrid body
		_, _ = w.Write([]byte(`{"data":[{"id":"gemma","meta":{"n_params":27320697856,"modalities":["text","image"]}},{"id":"txt"}],
		 "models":[{"model":"gemma","capabilities":["completion","multimodal"],"digest":"d1","details":{}},{"model":"txt","capabilities":["completion"]}]}`))
	})
	mux.HandleFunc("POST /v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&chat)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":` + mustJSON(goodReceipt) + `}}]}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	p := NewOpenAI(srv.URL+"/v1", "secret", 0.5, 5*time.Second)
	ctx := context.Background()
	models, err := p.Models(ctx)
	if err != nil || len(models) != 1 || models[0].ID != "gemma" || *models[0].ParameterSize != "27.3B" || *models[0].Digest != "d1" {
		t.Fatalf("models %+v %v", models, err)
	}
	if gotAuth != "Bearer secret" {
		t.Fatalf("auth %q", gotAuth)
	}
	a, err := Analyse(ctx, p, "gemma", testImages("temp_x.png"), nil, PromptOptions{}, ChatOptions{})
	if err != nil || a.Receipt.MerchantName != "Shop" {
		t.Fatalf("%v %+v", err, a)
	}
	if format, _ := chat["response_format"].(map[string]any); format["type"] != "json_schema" {
		t.Errorf("reply schema not requested: %v", chat["response_format"])
	}
	if chat["reasoning_effort"] != "low" || chat["temperature"] != 0.5 || chat["model"] != "gemma" {
		t.Fatalf("request %v", chat)
	}
	content := chat["messages"].([]any)[0].(map[string]any)["content"].([]any)
	img := content[1].(map[string]any)["image_url"].(map[string]any)["url"].(string)
	if content[0].(map[string]any)["type"] != "text" || !strings.HasPrefix(img, "data:image/png;base64,") {
		t.Fatalf("content %v", content)
	}
	if !p.CheckConnection(ctx) || NewOpenAI("http://127.0.0.1:1/v1", "k", 0, time.Second).CheckConnection(ctx) {
		t.Fatal("connection checks")
	}
	if got := formatParameterSize(1_500_000); got != "1.5M" {
		t.Fatal(got)
	}
	if got := formatParameterSize(7_000_000_000); got != "7B" {
		t.Fatal(got)
	}
}

func mustJSON(s string) string { b, _ := json.Marshal(s); return string(b) }

const multiReceipt = `{"confidence": 90, "merchant_name": "Shop", "date": "2025-03-04", "subtotal": "3.00", "total": "3.00",
 "line_items": [
  {"description": "A", "quantity": 1, "unit_price": "1", "total_price": "1", "source_image": 0},
  {"description": "B", "quantity": 1, "unit_price": "1", "total_price": "1", "source_image": 0},
  {"description": "b ", "quantity": 1, "unit_price": "1", "total_price": "1", "source_image": 1},
  {"description": "C", "quantity": 1, "unit_price": "1", "total_price": "1", "source_image": 1}],
 "duplicate_candidates": [{"first_index": 1, "second_index": 2}]}`

func TestMultiImageReconcile(t *testing.T) {
	r, err := ParseResponse(multiReceipt, 2)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, it := range r.LineItems {
		names = append(names, it.Description)
		if it.SourceImage != nil {
			t.Fatal("source_image must be stripped")
		}
	}
	if strings.Join(names, ",") != "A,B,C" {
		t.Fatalf("overlap not removed: %v", names)
	}
	// A candidate that does not match exactly keeps all rows (repeat purchase).
	notSame := strings.Replace(multiReceipt, `"description": "b "`, `"description": "different"`, 1)
	if r, err := ParseResponse(notSame, 2); err != nil || len(r.LineItems) != 4 {
		t.Fatalf("non-identical rows must stay: %v %v", err, r)
	}
	for name, mod := range map[string]string{
		"photo order": strings.Replace(multiReceipt, `"source_image": 0},
  {"description": "B"`, `"source_image": 1},
  {"description": "B"`, 1),
		"source range":      strings.Replace(multiReceipt, `"source_image": 1}],`, `"source_image": 5}],`, 1),
		"missing candidate": strings.Replace(multiReceipt, `"duplicate_candidates": [{"first_index": 1, "second_index": 2}]`, `"x": 1`, 1),
	} {
		if _, err := ParseResponse(mod, 2); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestInvalidDuplicateHintsAreIgnored(t *testing.T) {
	const hint = `{"first_index": 1, "second_index": 2}`
	for name, pair := range map[string]string{
		"out of range": `{"first_index": 1, "second_index": 9}`,
		"same photo":   `{"first_index": 0, "second_index": 1}`,
		"not boundary": `{"first_index": 0, "second_index": 3}`,
	} {
		r, err := ParseResponse(strings.Replace(multiReceipt, hint, pair, 1), 2)
		if err != nil || len(r.LineItems) != 4 {
			t.Errorf("%s: want all 4 rows kept, got %v %v", name, r, err)
		}
	}
}

func TestExtractionAcceptsPrintedNumberFormats(t *testing.T) {
	reply := `{"confidence": 90, "merchant_name": "Shop", "date": "2025-03-04", "receipt_number": 4711,
 "subtotal": "1.234,56", "total": "1.234,56", "line_items": [{"description": "A", "quantity": 1, "unit_price": "-0,2599", "total_price": "1234,56"}]}`
	r, err := ParseResponse(reply, 1)
	if err != nil {
		t.Fatal(err)
	}
	if r.Total.String() != "1234.56" || r.LineItems[0].UnitPrice.String() != "-0.2599" || *r.ReceiptNumber != "4711" {
		t.Fatalf("unexpected values: %+v", r)
	}
	if _, err := ParseResponse(strings.Replace(reply, `"total": "1.234,56"`, `"total": "1,234.56"`, 1), 1); err == nil {
		t.Error("ambiguous amount accepted")
	}
}

func TestReplySchema(t *testing.T) {
	for _, multi := range []bool{false, true} {
		b, err := json.Marshal(replySchema(multi))
		if err != nil {
			t.Fatal(err)
		}
		s := string(b)
		for _, want := range []string{`"maxItems":2,`, `"maxItems":200`, `"unreadable"`, `"required":["name","rate","amount"]`,
			`"required":["row","description","spending_category","quantity"`} {
			if !strings.Contains(s, want) {
				t.Errorf("multi=%v: reply schema misses %s", multi, want)
			}
		}
		var schema struct {
			AnyOf []struct {
				Required   []string       `json:"required"`
				Properties map[string]any `json:"properties"`
			} `json:"anyOf"`
		}
		if err := json.Unmarshal(b, &schema); err != nil {
			t.Fatal(err)
		}
		// Models skip optional fields, such as the address or the tax total.
		for field := range schema.AnyOf[0].Properties {
			if !slices.Contains(schema.AnyOf[0].Required, field) {
				t.Errorf("multi=%v: %s is optional", multi, field)
			}
		}
		if strings.Contains(s, `"pattern"`) {
			t.Errorf("multi=%v: amounts can still be text", multi)
		}
		// The model writes the fields in this order.
		at := -1
		for _, field := range []string{`"merchant_name":{`, `"line_items":{`, `"taxes":{`, `"total":{`} {
			next := strings.Index(s, field)
			if next <= at {
				t.Errorf("multi=%v: %s is out of order", multi, field)
			}
			at = next
		}
		if strings.Index(s, `"unit_price":{`) > strings.Index(s, `"total_price":{`) {
			t.Errorf("multi=%v: unit_price must come before total_price", multi)
		}
	}
}

func TestTotalsFollowFromMatchingRows(t *testing.T) {
	reply := func(total string) string {
		return `{"confidence":90,"merchant_name":"Shop","date":"2026-01-02","subtotal":1.24,"discount_total":0.60,"tax_total":0.20,"total":` + total + `,
		 "taxes":[{"name":"A","rate":0.19,"amount":0.20}],"line_items":[
		 {"description":"Cola","spending_category":"soft_drinks","quantity":1,"unit_price":0.99,"total_price":0.99},
		 {"description":"Pfand","spending_category":"deposit","quantity":1,"unit_price":0.25,"total_price":0.25}]}`
	}
	for total, want := range map[string][2]string{"1.24": {"1.04", "0"}, "1.50": {"1.24", "0.6"}} {
		r, err := ParseResponse(reply(total), 1)
		if err != nil {
			t.Fatal(err)
		}
		if r.Subtotal.String() != want[0] || r.DiscountTotal.String() != want[1] {
			t.Errorf("total %s: subtotal %s, discount %s, want %v", total, r.Subtotal, r.DiscountTotal, want)
		}
		if len(r.LineItems) != 1 || r.LineItems[0].Deposit.String() != "0.25" {
			t.Errorf("total %s: deposit is not attached: %+v", total, r.LineItems)
		}
	}
}

func TestIsTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { time.Sleep(200 * time.Millisecond) }))
	defer srv.Close()
	_, err := NewOllama(srv.URL, 0, time.Second).Chat(ctx, "m", nil, ChatOptions{})
	if !IsTimeout(err) {
		t.Fatalf("not a timeout: %v", err)
	}
}

func TestFocusedAnalysisUsesReducedSchema(t *testing.T) {
	const focusedReply = `{"merchant_name":"Shop","subtotal":"1.00","total":"1.000000000000000001","taxes":[{"rate":0.19,"amount":"0.16"}],"line_items":[{"quantity":1,"unit_price":"1.00","total_price":"1.00"}]}`
	stub := &ollamaStub{replies: []string{goodReceipt, focusedReply}}
	server := httptest.NewServer(stub.handler())
	defer server.Close()

	result, err := Analyse(context.Background(), NewOllama(server.URL, 0, time.Second), "vis:1",
		testImages("receipt.png"), []string{"private-tag"}, PromptOptions{NumbersOnly: true}, ChatOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Attempts != 2 || result.Receipt != nil || result.Focused.MerchantName != "Shop" ||
		result.Focused.Total.String() != "1.000000000000000001" {
		t.Fatalf("unexpected extraction: %+v", result)
	}
	first := stub.chats[0]["messages"].([]any)[0].(map[string]any)["content"].(string)
	for _, banned := range []string{`"description"`, `"spending_category"`, `"tags"`, `"date"`, "private-tag"} {
		if strings.Contains(first, banned) {
			t.Errorf("focused extraction asks for %q", banned)
		}
	}
	for _, required := range []string{`"merchant_name"`, `"subtotal"`, `"total"`, `"taxes"`, `"rate"`, `"amount"`, `"quantity"`, `"unit_price"`, `"total_price"`} {
		if !strings.Contains(first, required) {
			t.Errorf("focused extraction omits %q", required)
		}
	}
}

func TestExtractedTaxRates(t *testing.T) {
	for _, tc := range []struct{ name, label, rate, want string }{
		{"fraction", "VAT", "0.19", "0.19"},
		{"generic code", "Tax A", "19", "0.19"},
		{"long alias", "Mehrwertsteuer", "\"7,00%\"", "0.07"},
		{"conflicting print", "USt. 17%", "0.19", "0.19"},
		{"decimal percent", "Umsatzsteuer", "19.7", "0.197"},
		{"decimal comma", "MwSt", `"0,19"`, "0.19"},
		{"percentage scale", "VAT", "19", "0.19"},
		{"reduced rate", "MwSt", "7", "0.07"},
		{"explicit percent", "VAT", `"8,5 %"`, "0.085"},
		{"ambiguous", "VAT", "1", ""},
		{"printed evidence", "USt A 1%", "1", "0.01"},
		{"missing", "VAT 19%", "null", ""},
		{"other tax", "Sales tax", "7", "0.07"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reply := fmt.Sprintf(`{"confidence":90,"merchant_name":"Shop","date":"2025-01-01","subtotal":10,"total":11,"line_items":[],"taxes":[{"name":%q,"rate":%s,"amount":1}]}`, tc.label, tc.rate)
			provider := receiptReplyProvider{reply: reply}
			got, err := Analyse(context.Background(), provider, "vis:1", testImages("receipt.png"), nil, PromptOptions{}, ChatOptions{})
			if err != nil {
				t.Fatal(err)
			}
			rate := ""
			if d := got.Receipt.Taxes[0].Rate; d != nil {
				rate = d.String()
			}
			tax := got.Receipt.Taxes[0]
			if tc.label != "Sales tax" && (tax.OriginalName == nil || *tax.OriginalName != tc.label || tax.Kind != "") {
				t.Fatalf("expected printed evidence only: %+v", tax)
			}
			if rate != tc.want || got.Attempts != 1 {
				t.Fatalf("rate %q, want %q, attempts %d", rate, tc.want, got.Attempts)
			}
		})
	}
}

type receiptReplyProvider struct {
	Provider
	reply string
}

func (receiptReplyProvider) Kind() string { return "OpenAIProvider" }

func (p receiptReplyProvider) Chat(context.Context, string, []Message, ChatOptions) (string, error) {
	return p.reply, nil
}

func TestFocusedTaxRatesNormalizeLocally(t *testing.T) {
	provider := receiptReplyProvider{reply: `{"merchant_name":"Shop","line_items":[],"taxes":[
		{"rate":19,"amount":"1.00"},{"rate":"7%","amount":"0.50"},{"rate":1,"amount":"0.25"},{"amount":"0.20"}
	]}`}
	got, err := Analyse(context.Background(), provider, "vis:1", testImages("receipt.png"), nil, PromptOptions{NumbersOnly: true}, ChatOptions{})
	if err != nil {
		t.Fatal(err)
	}
	taxes := got.Focused.Taxes
	if got.Attempts != 1 || len(taxes) != 4 || taxes[0].Rate == nil || taxes[0].Rate.String() != "0.19" ||
		taxes[1].Rate == nil || taxes[1].Rate.String() != "0.07" || taxes[2].Rate != nil || taxes[3].Rate != nil {
		t.Fatalf("unexpected focused rates after %d attempts: %+v", got.Attempts, taxes)
	}
}

func TestExtractionPreservesPrintedUnitPricePrecision(t *testing.T) {
	provider := receiptReplyProvider{reply: `{"confidence":90,"merchant_name":"Shop","date":"2025-01-01",
		"currency":"EUR","subtotal":"152.29","total":"152.29","line_items":[
			{"description":"Fuel","quantity":40,"unit_price":1.779,"total_price":"71.16"},
			{"description":"Electricity","quantity":250,"unit_price":"0.3245","total_price":"81.13"}
		]}`}
	got, err := Analyse(context.Background(), provider, "vis:1", testImages("receipt.png"), nil, PromptOptions{}, ChatOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []struct{ unit, total string }{{"1.779", "71.16"}, {"0.3245", "81.13"}} {
		line := got.Receipt.LineItems[i]
		if line.UnitPrice.String() != want.unit || line.TotalPrice.String() != want.total {
			t.Errorf("line %d: unit price %s and total %s, want %s and %s", i, line.UnitPrice, line.TotalPrice, want.unit, want.total)
		}
	}
}

func TestStepsOfMultiPhotoReply(t *testing.T) {
	var names []string
	opts := ChatOptions{Step: func(name string, _ any) { names = append(names, name) }}
	reply := `{"confidence":90,"merchant_name":"Shop","date":"2026-01-02","currency":"EUR","category":"grocery",
		"line_items":[{"description":"Milk","quantity":1,"unit_price":1,"total_price":1,"source_image":0}],
		"taxes":[],"subtotal":1,"discount_total":0,"tax_total":0,"total":1,"payment_method":"cash","duplicate_candidates":[]}`
	if _, err := parseResponse(reply, 2, opts); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(names, " "); got != "parsed reconciled settled" {
		t.Fatal(got)
	}
}
