package httpapi

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tendstead/vision-bill/internal/photoworker"
)

func TestPhotoCorrectionGuards(t *testing.T) {
	e := newEnv(t, true)
	const path = "/api/v1/images/correct?stages=rd"
	if r := e.do("POST", path, ""); r.Code != 401 {
		t.Fatalf("anonymous status %d", r.Code)
	}
	a := e.user(t, "photo-worker", false)
	admin := e.user(t, "photo-admin", true)
	const control = "/api/v1/system/photo-worker"
	for _, method := range []string{"GET", "PUT"} {
		if r := e.do(method, control, nil, a.cookie); r.Code != 403 {
			t.Fatalf("non-admin %s: %d", method, r.Code)
		}
	}
	if r := e.do("PUT", control, map[string]string{"mode": "invalid"}, admin.cookie); r.Code != 422 {
		t.Fatalf("mode status %d", r.Code)
	}
	if r := e.do("PUT", control, map[string]string{"mode": "disabled"}, admin.cookie); r.Code != 200 || e.cfg.Get().Images.PhotoWorker != "disabled" {
		t.Fatalf("stop: %d %s", r.Code, r.Body)
	}
	if r := e.do("POST", path, "", a.cookie); r.Code != 503 {
		t.Fatalf("disabled status %d", r.Code)
	}
	if r := e.do("PUT", control, map[string]string{"mode": "on_demand"}, admin.cookie); r.Code != 200 || r.json(t)["state"] != "idle" {
		t.Fatalf("start: %d %s", r.Code, r.Body)
	}
	if e.cfg.Get().Images.PhotoWorker != "on_demand" {
		t.Fatal("mode not saved")
	}
	if r := e.do("GET", "/api/v1/system/ui-config", nil); r.json(t)["photo_worker"] != true {
		t.Fatal("missing worker capability")
	}
	if r := e.do("POST", path, "", a.cookie); r.Code != 400 {
		t.Fatalf("missing preview header %d", r.Code)
	}
	worker := photoworker.New("/nonexistent")
	defer worker.Close()
	worker.Configure("on_demand")
	s := Server{opts: Options{Photos: worker}, uploadSem: make(chan struct{}, 1)}
	for _, tt := range []struct {
		stages string
		status int
	}{{"../", 400}, {"rd", 415}, {"rdu", 415}} {
		req := httptest.NewRequest("POST", "/images/correct?stages="+tt.stages, strings.NewReader("invalid"))
		req.Header.Set("X-Photo-Preview", "1")
		rec := httptest.NewRecorder()
		s.cpuCorrect(rec, req, userView{})
		if rec.Code != tt.status {
			t.Fatalf("%s status %d", tt.stages, rec.Code)
		}
	}
}
