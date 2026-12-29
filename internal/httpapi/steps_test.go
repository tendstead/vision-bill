package httpapi

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/tendstead/vision-bill/internal/config"
)

type stepView struct {
	Name string         `json:"name"`
	Data map[string]any `json:"data"`
}

func (e *testEnv) steps(t *testing.T, a actor, imageID string) ([]stepView, []string) {
	t.Helper()
	r := e.do("GET", "/api/v1/images/"+imageID+"/steps", nil, a.cookie)
	if r.Code != 200 {
		t.Fatalf("steps: %d %s", r.Code, r.Body)
	}
	var steps []stepView
	if err := json.Unmarshal(r.Body.Bytes(), &steps); err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, s := range steps {
		names = append(names, s.Name)
	}
	return steps, names
}

func (e *testEnv) testMode(on bool) {
	_ = e.cfg.Update(func(c *config.Config) error { c.LLM.TestMode = on; return nil })
}

func TestProcessingStepsAreOptIn(t *testing.T) {
	e := newEnv(t, true)
	alice := e.user(t, "alice", false)
	e.provider.set(false, modelReceipt)
	created := e.upload(t, alice, "", pngData).json(t)
	imageID := created["image_id"].(string)

	// Turning the mode on later does not start a record for an old receipt.
	e.testMode(true)
	receiptURL := "/api/v1/receipts/" + created["receipt_id"].(string)
	if r := e.do("PUT", receiptURL, modelReceipt, alice.cookie); r.Code != 200 {
		t.Fatalf("save: %d %s", r.Code, r.Body)
	}
	if _, names := e.steps(t, alice, imageID); len(names) != 0 {
		t.Fatalf("recorded without test mode: %v", names)
	}
}

func TestProcessingStepsRecordRepliesAndCorrections(t *testing.T) {
	e := newEnv(t, true)
	alice, bob := e.user(t, "alice", false), e.user(t, "bob", false)
	e.testMode(true)
	e.provider.set(false, "not json", modelReceipt)
	created := e.upload(t, alice, "", pngData).json(t)
	imageID, receiptURL := created["image_id"].(string), "/api/v1/receipts/"+created["receipt_id"].(string)

	edited := strings.Replace(modelReceipt, `"merchant_name"`, `"merchant_name": "Corrected", "ignored"`, 1)
	if r := e.do("PUT", receiptURL, edited, alice.cookie); r.Code != 200 {
		t.Fatalf("save: %d %s", r.Code, r.Body)
	}
	steps, names := e.steps(t, alice, imageID)
	want := []string{"request", "reply", "rejected", "request", "reply", "parsed", "settled", "stored", "saved"}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("steps %v, want %v", names, want)
	}
	if steps[1].Data["text"] != "not json" || steps[4].Data["text"] != modelReceipt {
		t.Error("the replies must be stored unchanged")
	}
	if steps[2].Data["error"] == "" || steps[0].Data["prompt"] == "" {
		t.Error("request or rejection is incomplete")
	}
	if steps[7].Data["merchant_name"] == "Corrected" || steps[8].Data["merchant_name"] != "Corrected" {
		t.Errorf("stored %v, saved %v", steps[7].Data["merchant_name"], steps[8].Data["merchant_name"])
	}

	if r := e.do("GET", "/api/v1/images/"+imageID+"/steps", nil, bob.cookie); r.Code != 404 {
		t.Errorf("another user got %d", r.Code)
	}
	if r := e.do("DELETE", receiptURL, nil, alice.cookie); r.Code != 200 {
		t.Fatalf("delete: %d %s", r.Code, r.Body)
	}
	var left int
	if err := e.st.Pool.QueryRow(context.Background(), "SELECT count(*) FROM processing_steps").Scan(&left); err != nil || left != 0 {
		t.Errorf("%d steps left after deletion (%v)", left, err)
	}
}

func TestProcessingStepsOfFailedAnalysis(t *testing.T) {
	e := newEnv(t, true)
	alice := e.user(t, "alice", false)
	e.testMode(true)
	e.provider.set(false)
	e.provider.chatErr = context.DeadlineExceeded
	imageID := e.upload(t, alice, "", pngData).json(t)["image_id"].(string)
	if _, names := e.steps(t, alice, imageID); !reflect.DeepEqual(names, []string{"request", "failed"}) {
		t.Fatalf("steps %v", names)
	}
}

func TestSettingsContextSize(t *testing.T) {
	e := newEnv(t, true)
	admin := e.user(t, "root", true)
	const route = "/api/v1/system/settings"
	llm := e.do("GET", route, nil, admin.cookie).json(t)["llm"].(map[string]any)
	put := func() resp {
		return e.do("PUT", route, map[string]any{"llm": llm, "allow_registration": true}, admin.cookie)
	}
	llm["context_size"] = 32768
	if r := put(); r.Code != 200 || e.cfg.Get().LLM.ContextSize != 32768 {
		t.Fatalf("change: %d %s", r.Code, r.Body)
	}
	delete(llm, "context_size")
	if r := put(); r.Code != 200 || e.cfg.Get().LLM.ContextSize != 32768 {
		t.Fatalf("an omitted field must keep the value: %d %s", r.Code, r.Body)
	}
	for _, invalid := range []int{-1, 1<<20 + 1} {
		llm["context_size"] = invalid
		if r := put(); r.Code != 422 {
			t.Errorf("%d: %d %s", invalid, r.Code, r.Body)
		}
	}
}

func TestSettingsTestMode(t *testing.T) {
	e := newEnv(t, true)
	admin := e.user(t, "root", true)
	const route = "/api/v1/system/settings"
	view := e.do("GET", route, nil, admin.cookie).json(t)
	if view["test_mode"] != false {
		t.Fatalf("test mode must be off by default: %v", view["test_mode"])
	}
	body := map[string]any{"llm": view["llm"], "allow_registration": true, "test_mode": true}
	if r := e.do("PUT", route, body, admin.cookie); r.Code != 200 || !e.cfg.Get().LLM.TestMode {
		t.Fatalf("turn on: %d %s", r.Code, r.Body)
	}
	delete(body, "test_mode")
	if r := e.do("PUT", route, body, admin.cookie); r.Code != 200 || r.json(t)["test_mode"] != true {
		t.Fatalf("an omitted field must keep the value: %d %s", r.Code, r.Body)
	}
}
