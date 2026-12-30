package httpapi

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPhotoCorrectionGuards(t *testing.T) {
	e := newEnv(t, true)
	const path = "/api/v1/images/correct?stages=rd"
	if r := e.do("POST", path, ""); r.Code != 401 {
		t.Fatalf("anonymous status %d", r.Code)
	}
	a := e.user(t, "photo-worker", false)
	t.Setenv("VB_PHOTO_WORKER", "0")
	if r := e.do("POST", path, "", a.cookie); r.Code != 503 {
		t.Fatalf("disabled status %d", r.Code)
	}
	t.Setenv("VB_PHOTO_WORKER", "1")
	if r := e.do("GET", "/api/v1/system/ui-config", nil); r.json(t)["photo_worker"] != true {
		t.Fatal("missing worker capability")
	}
	if r := e.do("POST", path, "", a.cookie); r.Code != 400 {
		t.Fatalf("missing preview header %d", r.Code)
	}
	s := Server{uploadSem: make(chan struct{}, 1)}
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
