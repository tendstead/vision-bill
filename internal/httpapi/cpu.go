package httpapi

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"time"
)

func photoWorkerEnabled() bool { return os.Getenv("VB_PHOTO_WORKER") == "1" }

// Never forward private images through HTTP_PROXY or follow redirects.
var photoClient = &http.Client{
	Timeout:       45 * time.Second,
	Transport:     &http.Transport{DisableKeepAlives: true},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (s *Server) cpuCorrect(w http.ResponseWriter, r *http.Request, _ userView) {
	if !photoWorkerEnabled() {
		writeError(w, 503, "Correction unavailable")
		return
	}
	flags := r.URL.Query().Get("stages")
	switch flags {
	case "r", "d", "u", "rd", "ru", "du", "rdu":
	default:
		writeError(w, 400, "Invalid stages")
		return
	}
	if r.Header.Get("X-Photo-Preview") != "1" {
		writeError(w, 400, "Invalid request")
		return
	}
	select {
	case s.uploadSem <- struct{}{}:
		defer func() { <-s.uploadSem }()
	case <-r.Context().Done():
		return
	default:
		writeError(w, 503, "Photo service busy")
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxPhotoBytes))
	if err != nil {
		writeError(w, 413, "Too large")
		return
	}
	switch http.DetectContentType(data) {
	case "image/jpeg", "image/png":
	default:
		writeError(w, 415, "JPEG or PNG required")
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), "POST", "http://photo-worker:8090/"+flags, bytes.NewReader(data))
	if err != nil {
		writeError(w, 400, "Invalid request")
		return
	}
	res, err := photoClient.Do(req)
	if err != nil {
		writeError(w, 503, "Correction unavailable")
		return
	}
	defer res.Body.Close()
	w.Header().Set("Cache-Control", "private, no-store")
	if res.StatusCode == 204 {
		w.WriteHeader(204)
		return
	}
	if res.StatusCode != 200 || res.ContentLength < 1 || res.ContentLength > maxPhotoBytes {
		writeError(w, 422, "Cannot process photo")
		return
	}
	for _, key := range []string{"X-Rotation", "X-Deskew", "Content-Length"} {
		w.Header().Set(key, res.Header.Get(key))
	}
	w.Header().Set("Content-Type", "image/png")
	io.Copy(w, res.Body)
}
