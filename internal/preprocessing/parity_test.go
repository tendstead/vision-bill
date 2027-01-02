//go:build cgo

package preprocessing

import (
	"bytes"
	"encoding/json"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/disintegration/imaging"
)

// TestReference replays the original benchmark without requiring Python at test time.
func TestReference(t *testing.T) {
	dir := os.Getenv("VB_PHOTO_REFERENCE")
	if dir == "" {
		t.Skip("requires synthetic reference outputs and models")
	}
	rt, err := Open(os.Getenv("VB_ONNX_LIBRARY"), filepath.Join(dir, "models"))
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	photos, _ := filepath.Glob(filepath.Join(dir, "input", "*.png"))
	var rows []struct {
		Photo      int
		Mode, File string
		CCW        int
		Fine       float64 `json:"deskew_ccw"`
	}
	report, err := os.ReadFile(filepath.Join(dir, "ref", "report.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(report, &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 136 || len(photos) != 17 {
		t.Fatal("incomplete fixture set")
	}
	modes := map[string]string{"baseline": "", "orientation": "r", "deskew": "d", "unwarping": "u", "both": "ru", "orientation-deskew": "rd", "deskew-unwarping": "du", "all": "rdu"}
	for _, row := range rows {
		input, err := os.ReadFile(photos[row.Photo-1])
		if err != nil {
			t.Fatal(err)
		}
		flags, ok := modes[row.Mode]
		if !ok {
			t.Fatal(row.Mode)
		}
		start := time.Now()
		var got Result
		if flags != "" {
			got, err = Process(input, flags, rt)
		}
		ms := time.Since(start).Milliseconds()
		if err != nil {
			t.Fatal(row.File, err)
		}
		if got.Rotation != row.CCW || got.Deskew != row.Fine {
			t.Errorf("%s: angles %d %.1f, want %d %.1f", row.File, got.Rotation, got.Deskew, row.CCW, row.Fine)
		}
		if got.PNG == nil {
			got.PNG = input
		}
		decoded, err := png.Decode(bytes.NewReader(got.PNG))
		if err != nil {
			t.Fatal(err)
		}
		a := imaging.Clone(decoded)
		ref, err := imaging.Open(filepath.Join(dir, "ref", row.File))
		if err != nil {
			t.Fatal(err)
		}
		b := imaging.Clone(ref)
		if a.Rect != b.Rect {
			t.Errorf("%s: %v vs %v", row.File, a.Rect, b.Rect)
			continue
		}
		var delta int64
		for i, v := range a.Pix {
			delta += int64(math.Abs(float64(v) - float64(b.Pix[i])))
		}
		mae := float64(delta) / float64(a.Rect.Dx()*a.Rect.Dy()*3)
		t.Logf("case %s %d %.1f %.6f %d", row.File, got.Rotation, got.Deskew, mae, ms)
		if delta != 0 {
			t.Errorf("pixel deviation for %s", row.File)
		}
	}
}
