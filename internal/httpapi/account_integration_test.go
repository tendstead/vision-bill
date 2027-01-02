package httpapi

import (
	"net/http/httptest"
	"testing"
)

func TestSwitchedSessionRejectsUploadBeforeStorage(t *testing.T) {
	e := newEnv(t, true)
	a, b := e.user(t, "alice", false), e.user(t, "bob", true)
	before := countFiles(t, e.dir)
	for _, expected := range []string{"", a.id} {
		body, kind := multipartBody(t, map[string][]byte{"photo.png": pngData}, "photo.png")
		req := httptest.NewRequest("POST", "/api/v1/images", body)
		req.AddCookie(b.cookie)
		req.Header.Set("Content-Type", kind)
		if expected != "" {
			req.Header.Set("X-Expected-Account", expected)
		}
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		if rec.Code != 412 || int64(body.Len()) != req.ContentLength || countFiles(t, e.dir) != before {
			t.Fatalf("rejected upload: status %d, bytes left %d/%d", rec.Code, body.Len(), req.ContentLength)
		}
	}
	for _, u := range []actor{a, b} {
		r := e.do("GET", "/api/v1/images", nil, u.cookie)
		if r.Code != 200 || r.Body.String() != "[]\n" {
			t.Fatalf("unexpected images: %s", r.Body)
		}
	}
}
