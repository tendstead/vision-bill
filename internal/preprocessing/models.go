//go:build cgo

package preprocessing

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"slices"

	"github.com/disintegration/imaging"
	ort "github.com/yalue/onnxruntime_go"
)

// Runtime owns the process-wide ONNX environment and two CPU sessions.
type Runtime struct{ rotate, warp *ort.DynamicAdvancedSession }

func Open(library, folder string) (*Runtime, error) {
	ort.SetSharedLibraryPath(library)
	if err := ort.InitializeEnvironment(); err != nil {
		return nil, err
	}
	rt := new(Runtime)
	ok := false
	defer func() {
		if !ok {
			rt.Close()
		}
	}()
	opts, err := ort.NewSessionOptions()
	if err != nil {
		return nil, err
	}
	defer opts.Destroy()
	if err = opts.SetIntraOpNumThreads(2); err != nil {
		return nil, err
	}
	load := func(file, digest, input string) (*ort.DynamicAdvancedSession, error) {
		data, err := os.ReadFile(filepath.Join(folder, file+".onnx"))
		if err != nil {
			return nil, err
		}
		if fmt.Sprintf("%x", sha256.Sum256(data)) != digest {
			return nil, fmt.Errorf("checksum mismatch: %s", file)
		}
		return ort.NewDynamicAdvancedSessionWithONNXData(data, []string{input}, []string{"fetch_name_0"}, opts)
	}
	rt.rotate, err = load("PP-LCNet_x1_0_doc_ori_onnx", "af9a0a4f317ff0709ce752067807f819cb15d883f8ecad89f28df1c6ee2d9c92", "x")
	if err != nil {
		return nil, err
	}
	rt.warp, err = load("UVDoc_onnx", "54cab30dc2cf347b4f3d6971c833b1c3d84f5ef17280f1f6d15796bff20e63d6", "image")
	if err != nil {
		return nil, err
	}
	ok = true
	return rt, nil
}

func (rt *Runtime) Close() {
	if rt.rotate != nil {
		rt.rotate.Destroy()
	}
	if rt.warp != nil {
		rt.warp.Destroy()
	}
	ort.DestroyEnvironment()
}

func infer(session *ort.DynamicAdvancedSession, data []float32, w, h int, shape ort.Shape) ([]float32, error) {
	input, err := ort.NewTensor(ort.NewShape(1, 3, int64(h), int64(w)), data)
	if err != nil {
		return nil, err
	}
	defer input.Destroy()
	output, err := ort.NewEmptyTensor[float32](shape)
	if err != nil {
		return nil, err
	}
	defer output.Destroy()
	if err = session.Run([]ort.Value{input}, []ort.Value{output}); err != nil {
		return nil, err
	}
	result := output.GetData()
	for _, v := range result {
		if !(v >= -math.MaxFloat32 && v <= math.MaxFloat32) {
			return nil, errors.New("non-finite model output")
		}
	}
	return result, nil
}

func (rt *Runtime) Orientation(src *image.NRGBA) (int, error) {
	const size = 224
	// Center crop before scaling to bound memory even for very narrow receipts.
	side := min(src.Rect.Dx(), src.Rect.Dy())
	square := imaging.Resize(imaging.CropCenter(src, side, side), 256, 256, imaging.Linear)
	mean := [3]float64{.485, .456, .406}
	std := [3]float64{.229, .224, .225}
	pixels := make([]float32, 3*size*size)
	for y := range size {
		for x := range size {
			for c := range 3 {
				value := square.Pix[(y+16)*square.Stride+(x+16)*4+c]
				pixels[c*size*size+y*size+x] = float32((float64(value)/255 - mean[c]) / std[c])
			}
		}
	}
	scores, err := infer(rt.rotate, pixels, size, size, ort.NewShape(1, 4))
	if err != nil {
		return 0, err
	}
	return 90 * slices.Index(scores, slices.Max(scores)), nil
}

func (rt *Runtime) Unwarp(src *image.NRGBA) (*image.NRGBA, error) {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	n := w * h
	data := make([]float32, 3*n)
	for i := range n {
		for c := range 3 {
			data[c*n+i] = float32(src.Pix[4*i+2-c]) / 255
		}
	}
	rgb, err := infer(rt.warp, data, w, h, ort.NewShape(1, 3, int64(h), int64(w)))
	if err != nil {
		return nil, err
	}
	result := image.NewNRGBA(src.Rect)
	for i := range n {
		for c := range 3 {
			result.Pix[4*i+2-c] = byte(math.RoundToEven(float64(max(0, min(1, rgb[c*n+i])) * 255)))
		}
		result.Pix[4*i+3] = 255
	}
	return result, nil
}
