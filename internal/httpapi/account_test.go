package httpapi

import (
	"net/http/httptest"
	"testing"
)

func TestAccountBinding(t *testing.T) {
	for _, method := range []string{"GET", "HEAD", "PUT", "POST", "PATCH", "DELETE"} {
		for _, headers := range [][]string{nil, {""}, {"alice"}, {"bob"}, {"bob", "alice"}} {
			r := httptest.NewRequest(method, "/", nil)
			for _, value := range headers {
				r.Header.Add("X-Expected-Account", value)
			}
			want := len(headers) == 1 && headers[0] == "bob" || len(headers) == 0 && (method == "GET" || method == "HEAD")
			if accountMatches(r, "bob") != want {
				t.Errorf("%s %q: want %v", method, headers, want)
			}
		}
	}
}
