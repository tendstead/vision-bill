//go:build cgo

// Command photo-worker runs the private, CPU-only preprocessing service.
package main

import (
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/tendstead/vision-bill/internal/preprocessing"
)

func handler(models preprocessing.Models) http.Handler {
	slot := make(chan struct{}, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("POST /{flags}", func(w http.ResponseWriter, r *http.Request) {
		flags := r.PathValue("flags")
		if !preprocessing.ValidStages(flags) || r.ContentLength < 1 || r.ContentLength > preprocessing.MaxBytes {
			w.WriteHeader(422)
			return
		}
		select {
		case slot <- struct{}{}:
			defer func() { <-slot }()
		case <-r.Context().Done():
			return
		}
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, preprocessing.MaxBytes))
		if err != nil {
			w.WriteHeader(422)
			return
		}
		result, err := preprocessing.Process(data, flags, models)
		if err != nil {
			w.WriteHeader(422)
			return
		}
		if len(result.PNG) == 0 {
			w.WriteHeader(204)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Content-Length", strconv.Itoa(len(result.PNG)))
		w.Header().Set("X-Rotation", strconv.Itoa(result.Rotation))
		w.Header().Set("X-Deskew", strconv.FormatFloat(result.Deskew, 'f', -1, 64))
		w.Write(result.PNG)
	})
	return mux
}

func run() error {
	// nice is applied before exec so every native inference thread inherits it.
	if n, err := syscall.Getpriority(syscall.PRIO_PROCESS, 0); err != nil || n != 1 {
		return fmt.Errorf("expected Linux nice 19")
	}
	const oom = "/proc/self/oom_score_adj"
	if err := os.WriteFile(oom, []byte("1000"), 0); err != nil {
		return err
	}
	if b, err := os.ReadFile(oom); err != nil || strings.TrimSpace(string(b)) != "1000" {
		return fmt.Errorf("cannot verify OOM priority")
	}
	models, err := preprocessing.Open("/opt/libonnxruntime.so", "/models")
	if err != nil {
		return err
	}
	defer models.Close()
	file := os.NewFile(3, "photo-listener")
	listener, err := net.FileListener(file)
	file.Close()
	if err != nil {
		return err
	}
	server := http.Server{Handler: handler(models), ReadTimeout: 20 * time.Second, WriteTimeout: 45 * time.Second, IdleTimeout: 30 * time.Second}
	return server.Serve(listener)
}
func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
