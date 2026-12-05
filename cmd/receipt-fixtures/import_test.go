package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestImportUsesOneUploadAndPreservesExtractionBeforeVerification(t *testing.T) {
	output := filepath.Join(t.TempDir(), "case")
	if err := writeCase(caseOptions{seed: 81, output: output, scenario: "long-grocery", background: "../../testdata/receipts/backgrounds/tabletop-map.png"}); err != nil {
		t.Fatal(err)
	}
	fixture, err := loadImportCase(output, false)
	if err != nil {
		t.Fatal(err)
	}
	reference := readFixture(t, output, "expected.json")
	var actions []string
	var journal bytes.Buffer
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		actions = append(actions, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/api/v1/auth/login" {
			if cookie, err := r.Cookie("vb_session"); err != nil || cookie.Value != "fixture" {
				t.Error("no login session")
			}
		}
		switch r.Method + " " + r.URL.Path {
		case "POST /api/v1/auth/login":
			http.SetCookie(w, &http.Cookie{Name: "vb_session", Value: "fixture", Path: "/"})
			fmt.Fprint(w, `{}`)
		case "POST /api/v1/images":
			if r.URL.Query().Get("bypass_review") != "false" {
				t.Error("upload did not request review")
			}
			files, err := r.MultipartReader()
			if err != nil {
				t.Error(err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			for i := 1; i <= 4; i++ {
				part, err := files.NextPart()
				if err != nil || part.FormName() != "receipt" || part.FileName() != fmt.Sprintf("photo-%02d.png", i) {
					t.Errorf("unexpected photo part %d: %v", i, err)
					break
				}
			}
			if _, err := files.NextPart(); err != io.EOF {
				t.Errorf("extra photo: %v", err)
			}
			w.WriteHeader(http.StatusAccepted)
			fmt.Fprint(w, `{"image_id":"fixture-image","status":"pending"}`)
		case "GET /api/v1/images/fixture-image":
			fmt.Fprint(w, `{"receipt_id":"fixture-receipt","status":"analyzed"}`)
		case "GET /api/v1/receipts/fixture-receipt":
			fmt.Fprint(w, `{"receipt":{"status":"unverified","image_id":"fixture-image","merchant_name":"model prediction"}}`)
		case "PUT /api/v1/receipts/fixture-receipt":
			body, err := io.ReadAll(r.Body)
			if err != nil || !bytes.Equal(body, reference) || !strings.Contains(journal.String(), "model prediction") {
				t.Error("reference was not applied after preserving the original extraction")
			}
			fmt.Fprint(w, `{}`)
		case "POST /api/v1/receipts/fixture-receipt/verify":
			fmt.Fprint(w, `{"status":"verified"}`)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	})
	client := importClient()
	client.Transport = fixtureTransport{handler}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	id, err := importFixture(ctx, client, "http://127.0.0.1:8080", "fixture", "password", fixture, &journal)
	if err != nil || id != "fixture-receipt" {
		t.Fatalf("import returned %s, %v", id, err)
	}
	want := []string{"POST /api/v1/auth/login", "POST /api/v1/images", "GET /api/v1/images/fixture-image",
		"GET /api/v1/receipts/fixture-receipt", "PUT /api/v1/receipts/fixture-receipt", "POST /api/v1/receipts/fixture-receipt/verify"}
	if !reflect.DeepEqual(actions, want) {
		t.Fatalf("actions = %v, want %v", actions, want)
	}
}

type fixtureTransport struct{ handler http.Handler }

func (transport fixtureTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	recorder := httptest.NewRecorder()
	transport.handler.ServeHTTP(recorder, request)
	return recorder.Result(), nil
}
