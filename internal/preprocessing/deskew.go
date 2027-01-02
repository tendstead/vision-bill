package preprocessing

import (
	"image"
	"math"
	"slices"
	"strconv"

	"github.com/disintegration/imaging"
)

// Correction returns the counterclockwise rotation in degrees. Require
// independent evidence from both halves before changing the photo.
func Correction(src image.Image) float64 {
	small := imaging.Fit(imaging.Grayscale(src), 900, 1800, imaging.CatmullRom)
	w, h := small.Bounds().Dx(), small.Bounds().Dy()
	if w < 100 || h < 2 {
		return 0
	}
	// Two separable box passes, with replicated edges, estimate the local paper color.
	temp := make([]byte, w*h)
	blur := func(n int, read func(int) int, write func(int, int)) {
		const r = 6
		sum := 0
		for i := -r; i <= r; i++ {
			sum += read(max(0, min(i, n-1)))
		}
		for i := range n {
			write(i, (sum+r)/(2*r+1))
			sum += read(min(i+r+1, n-1)) - read(max(0, i-r))
		}
	}
	for y := range h {
		blur(w, func(x int) int { return int(small.Pix[y*small.Stride+x*4]) }, func(x, v int) { temp[y*w+x] = byte(v) })
	}
	mask := make([]byte, w*h)
	for x := range w {
		blur(h, func(y int) int { return int(temp[y*w+x]) }, func(y, v int) {
			if int(small.Pix[y*small.Stride+x*4])+35 < v {
				mask[y*w+x] = 1
			}
		})
	}
	mid := w * ((h + 1) / 2)
	a, ok := rowAngle(mask[:mid], w)
	if !ok {
		return 0
	}
	b, ok := rowAngle(mask[mid:], w)
	if !ok || math.Abs(a-b) > 0.600001 {
		return 0
	}
	// Round the actual binary mean to one decimal. Multiplying it by ten
	// before rounding can create an artificial tie (e.g. -1.95).
	angle, _ := strconv.ParseFloat(strconv.FormatFloat((a+b)/2, 'f', 1, 64), 64)
	if math.Abs(angle) < 0.4 || math.Abs(angle) > 15 {
		return 0
	}
	width, height := rotatedSize(src.Bounds(), angle)
	if !validSize(width, height) {
		return 0
	}
	return angle
}

func rowAngle(mask []byte, w int) (float64, bool) {
	var ink []image.Point
	lo, hi := w, 0
	for i, v := range mask {
		if v == 0 {
			continue
		}
		x := i % w
		lo, hi = min(lo, x), max(hi, x)
		ink = append(ink, image.Pt(x, i/w))
	}
	if len(ink) < 400 || hi-lo < 100 {
		return 0, false
	}
	if len(ink) > 16000 {
		for i := range 16000 {
			ink[i] = ink[i*(len(ink)-1)/15999]
		}
		ink = ink[:16000]
	}
	// Text rows concentrate ink in a small number of projection bins.
	bins := make([]int, len(mask)/w+2*w)
	score := func(angle float64) int64 {
		clear(bins)
		slope := math.Tan(angle * math.Pi / 180)
		for _, p := range ink {
			bins[w+int(math.RoundToEven(float64(p.Y)-float64(p.X)*slope))]++
		}
		var total int64
		for _, n := range bins {
			total += int64(n) * int64(n)
		}
		return total
	}
	var scores [33]int64
	best := 0
	for i := range scores {
		scores[i] = score(float64(i - 16))
		if scores[i] > scores[best] {
			best = i
		}
	}
	peak := scores[best]
	slices.Sort(scores[:])
	if best == 0 || best == 32 || 100*peak < 115*scores[16] {
		return 0, false
	}
	var high int64
	var angle float64
	for step := -9; step <= 9; step++ {
		a := float64((best-16)*10+step) / 10
		if n := score(a); n > high {
			high, angle = n, a
		}
	}
	return angle, true
}
