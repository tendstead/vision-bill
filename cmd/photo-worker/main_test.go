//go:build cgo

package main

import (
	"bytes"
	"image"
	"image/jpeg"
	"net/http/httptest"
	"testing"
)

func TestWorkerHTTP(t *testing.T) {
	var photo bytes.Buffer
	if err := jpeg.Encode(&photo, image.NewGray(image.Rect(0, 0, 320, 480)), nil); err != nil {
		t.Fatal(err)
	}
	h := handler(nil)
	for _, tc := range []struct {
		method, path string
		data         []byte
		status       int
	}{
		{"GET", "/", nil, 200},
		{"POST", "/d", photo.Bytes(), 204},
		{"POST", "/dr", photo.Bytes(), 422},
		{"POST", "/d", nil, 422},
		{"POST", "/d", []byte("bad photo"), 422},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, bytes.NewReader(tc.data)))
		if w.Code != tc.status || w.Body.Len() != 0 {
			t.Errorf("%s %s: got %d with %d bytes, want %d without body", tc.method, tc.path, w.Code, w.Body.Len(), tc.status)
		}
	}
}
