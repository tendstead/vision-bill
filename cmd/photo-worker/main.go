//go:build cgo

// Command photo-worker runs the private, CPU-only preprocessing service.
package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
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
	library := flag.String("runtime", "/opt/libonnxruntime.so", "ONNX Runtime shared library")
	folder := flag.String("models", "/models", "directory with pinned model weights")
	addr := flag.String("listen", ":8090", "private listen address")
	health := flag.Bool("healthcheck", false, "check the running service")
	flag.Parse()
	if *health {
		client := http.Client{Timeout: 3 * time.Second}
		res, err := client.Get("http://127.0.0.1:8090/")
		if err != nil {
			return err
		}
		res.Body.Close()
		if res.StatusCode != 200 {
			return fmt.Errorf("health: %s", res.Status)
		}
		return nil
	}
	models, err := preprocessing.Open(*library, *folder)
	if err != nil {
		return err
	}
	defer models.Close()
	server := http.Server{Addr: *addr, Handler: handler(models), ReadTimeout: 20 * time.Second, WriteTimeout: 45 * time.Second, IdleTimeout: 30 * time.Second}
	return server.ListenAndServe()
}
func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
