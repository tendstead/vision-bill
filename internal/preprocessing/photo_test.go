package preprocessing

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"testing"

	"github.com/disintegration/imaging"
)

func TestCorrection(t *testing.T) {
	img := imaging.New(600, 1000, color.White)
	if Correction(img) != 0 {
		t.Fatal("blank page rotated")
	}
	for y := 50; y < 950; y += 30 {
		draw.Draw(img, image.Rect(50, y, 550, y+5), image.Black, image.Point{}, draw.Src)
	}
	for _, a := range []float64{-2, 0, 2} {
		got := Correction(imaging.Rotate(img, a, color.White))
		if math.Abs(got+a) > .2 {
			t.Errorf("input %g°, correction %g°", a, got)
		}
	}
}

func TestProcess(t *testing.T) {
	var buf bytes.Buffer
	for _, w := range []int{100, 16001} {
		buf.Reset()
		if err := png.Encode(&buf, imaging.New(w, 10, color.White)); err != nil {
			t.Fatal(err)
		}
		result, err := Process(buf.Bytes(), "d", nil)
		if (err != nil) != (w > 16000) || result.PNG != nil {
			t.Errorf("width %d, error %v", w, err)
		}
	}
	if _, err := Process([]byte("invalid"), "d", nil); err == nil {
		t.Fatal("accepted invalid photo")
	}
	for _, s := range []string{"", "dr", "rr", "x"} {
		if ValidStages(s) {
			t.Errorf("accepted %q", s)
		}
	}
}
