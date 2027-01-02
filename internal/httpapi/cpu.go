package httpapi

import (
	"io"
	"net/http"

	"github.com/tendstead/vision-bill/internal/config"
)

func (s *Server) photoSettings(w http.ResponseWriter, r *http.Request, _ userView) {
	if r.Method == http.MethodPut {
		var body struct {
			Mode string `json:"mode"`
		}
		if !decodeJSON(w, r, &body) {
			return
		}
		switch body.Mode {
		case "disabled", "on_demand", "always":
		default:
			writeError(w, 422, "Invalid photo worker mode")
			return
		}
		s.settingsMu.Lock()
		defer s.settingsMu.Unlock()
		if s.opts.Photos == nil {
			writeError(w, 503, "Correction unavailable")
			return
		}
		if body.Mode != s.cfg().Images.PhotoWorker {
			if config.EditableSources(s.opts.ConfigSources)["images.photo_worker"] == "environment" {
				writeError(w, 409, "Photo worker mode is controlled by the environment")
				return
			}
			if err := s.opts.Config.Update(func(c *config.Config) error {
				c.Images.PhotoWorker = body.Mode
				return config.Write(s.opts.ConfigSources.YAMLPath, c)
			}); err != nil {
				writeError(w, 503, "Could not write application config")
				return
			}
		}
		s.opts.Photos.Configure(body.Mode)
	}
	writeJSON(w, 200, s.opts.Photos.Status())
}

func (s *Server) cpuCorrect(w http.ResponseWriter, r *http.Request, _ userView) {
	if !s.opts.Photos.Status().Enabled {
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
	res, err := s.opts.Photos.Correct(r.Context(), flags, data)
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
