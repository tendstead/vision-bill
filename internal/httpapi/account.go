package httpapi

import "net/http"

// The caller supplies a precondition only. The session determines all permissions.
func accountMatches(r *http.Request, authenticatedID string) bool {
	values := r.Header.Values("X-Expected-Account")
	if len(values) == 0 {
		return r.Method == http.MethodGet || r.Method == http.MethodHead
	}
	return len(values) == 1 && values[0] == authenticatedID
}
