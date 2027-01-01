// Package preprocessing prepares receipt photos for preview without storing them.
package preprocessing

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"math"
	"strings"

	"github.com/disintegration/imaging"
)

const MaxBytes = 20 << 20

func validSize(w, h int) bool { return w > 0 && h > 0 && max(w, h) <= 16000 && w*h <= 12500000 }

type Models interface {
	Orientation(*image.NRGBA) (int, error)
	Unwarp(*image.NRGBA) (*image.NRGBA, error)
}
type Result struct {
	PNG      []byte
	Rotation int
	Deskew   float64
}

func ValidStages(flags string) bool {
	switch flags {
	case "r", "d", "u", "rd", "ru", "du", "rdu":
		return true
	}
	return false
}

// Process runs the selected stages in order. An empty PNG signals no changes.
func Process(data []byte, flags string, models Models) (Result, error) {
	var result Result
	if len(data) > MaxBytes || !ValidStages(flags) {
		return result, errors.New("invalid request")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "jpeg" && format != "png") || !validSize(cfg.Width, cfg.Height) {
		return result, errors.New("invalid image")
	}
	decoded, err := imaging.Decode(bytes.NewReader(data), imaging.AutoOrientation(true))
	if err != nil {
		return result, err
	}
	img := imaging.Clone(decoded)
	if strings.Contains(flags, "r") {
		result.Rotation, err = models.Orientation(img)
		if err != nil {
			return result, err
		}
		if result.Rotation != 0 {
			img = imaging.Rotate(img, float64(result.Rotation), color.White)
		}
	}
	if strings.Contains(flags, "d") {
		result.Deskew = Correction(img)
		if result.Deskew != 0 {
			img = rotateFine(img, result.Deskew)
		}
	}
	if strings.Contains(flags, "u") {
		img, err = models.Unwarp(img)
		if err != nil {
			return result, err
		}
	} else if result.Rotation == 0 && result.Deskew == 0 {
		return result, nil
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err = enc.Encode(&buf, img); err != nil {
		return result, err
	}
	if buf.Len() > MaxBytes {
		return result, errors.New("output exceeds upload limit")
	}
	result.PNG = buf.Bytes()
	return result, nil
}

// Preserve the pixel-center alignment of the source on the expanded canvas.
func rotatedSize(b image.Rectangle, angle float64) (int, int) {
	s, c := math.Sincos(math.Abs(angle) * math.Pi / 180)
	w, h := b.Dx(), b.Dy()
	return w + 2*int(math.Ceil((float64(w)*(c-1)+float64(h)*s)/2)), h + 2*int(math.Ceil((float64(h)*(c-1)+float64(w)*s)/2))
}

func cubic(a, b, c, d, t float64) float64 {
	return b + t*((c-a)+t*((2*a-2*b+c-d)+t*(b-a-c+d)))
}

func rotateFine(src *image.NRGBA, angle float64) *image.NRGBA {
	w, h := rotatedSize(src.Bounds(), angle)
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	sw, sh := src.Rect.Dx(), src.Rect.Dy()
	s, c := math.Sincos(angle * math.Pi / 180)
	for y := range h {
		dy := float64(y) + 0.5 - float64(h)/2
		for x := range w {
			dx := float64(x) + 0.5 - float64(w)/2
			u, v := c*dx-s*dy+float64(sw)/2, s*dx+c*dy+float64(sh)/2
			px := dst.Pix[y*dst.Stride+x*4:][:4]
			px[3] = 255
			if u < 0 || v < 0 || u >= float64(sw) || v >= float64(sh) {
				px[0], px[1], px[2] = 255, 255, 255
				continue
			}
			u -= 0.5
			v -= 0.5
			ix, iy := int(math.Floor(u)), int(math.Floor(v))
			for k := range 3 {
				var lines [4]float64
				for j := range 4 {
					offset := max(0, min(sh-1, iy+j-1))*src.Stride + k
					at := func(i int) float64 { return float64(src.Pix[offset+4*max(0, min(sw-1, ix+i))]) }
					lines[j] = cubic(at(-1), at(0), at(1), at(2), u-float64(ix))
				}
				px[k] = byte(max(0, min(255, cubic(lines[0], lines[1], lines[2], lines[3], v-float64(iy)))))
			}
		}
	}
	return dst
}
