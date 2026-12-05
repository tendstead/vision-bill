package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg" // Register JPEG as an optional background format.
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"

	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/f64"
	"golang.org/x/image/math/fixed"
)

type photoVariant struct {
	Photo            string         `json:"photo"`
	Background       string         `json:"background"`
	BackgroundSHA256 string         `json:"background_sha256"`
	TiltDegrees      float64        `json:"tilt_degrees"`
	Scale            float64        `json:"scale"`
	Center           [2]float64     `json:"center_px"`
	Rows             []projectedRow `json:"rows"`
	SourceCrop       *[4]int        `json:"source_crop_px,omitempty"`
	Blur             *blurEffect    `json:"blur,omitempty"`
	Clutter          string         `json:"background_label,omitempty"`
	GlareRows        []int          `json:"glare_obscured_prices,omitempty"`
}

type projectedRow struct {
	ID         int       `json:"id"`
	Corners    [4][2]int `json:"corners_px"`
	Visibility string    `json:"visibility,omitempty"`
}

type backdrop struct {
	image    image.Image
	filename string
	checksum string
}

func loadBackdrop(path string) (backdrop, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return backdrop{}, err
	}
	background, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return backdrop{}, fmt.Errorf("decode background %q: %w", path, err)
	}
	return backdrop{background, filepath.Base(path), fmt.Sprintf("%x", sha256.Sum256(data))}, nil
}

type shotOptions struct {
	index       uint64
	blur        bool
	clutter     bool
	shapedPaper bool
	glareRows   []int
	glareBoth   bool
}

func renderOnBackground(paper image.Image, rows []projectedRow, seed uint64, background backdrop, shot shotOptions) (image.Image, photoVariant) {
	canvas := image.NewRGBA(image.Rect(0, 0, background.image.Bounds().Dx(), background.image.Bounds().Dy()))
	draw.Draw(canvas, canvas.Bounds(), background.image, background.image.Bounds().Min, draw.Src)
	var label string
	if shot.clutter {
		label = drawBackgroundLabel(canvas, seed, shot.index)
	}

	// This stream is independent of the receipt content and future surface effects.
	random := rand.New(rand.NewPCG(seed, 2+shot.index<<32))
	tilt := float64(30+random.IntN(41)) / 10
	if random.IntN(2) == 0 {
		tilt = -tilt
	}
	sine, cosine := math.Sincos(tilt * math.Pi / 180)
	width, height := float64(paper.Bounds().Dx()), float64(paper.Bounds().Dy())
	frameWidth, frameHeight := float64(canvas.Bounds().Dx()), float64(canvas.Bounds().Dy())
	rotatedWidth := width*cosine + height*math.Abs(sine)
	rotatedHeight := height*cosine + width*math.Abs(sine)
	scale := math.Min(frameWidth*0.78/rotatedWidth, frameHeight*0.84/rotatedHeight)
	center := [2]float64{frameWidth * 0.53, frameHeight * 0.50}
	c, s := scale*cosine, scale*sine
	sx, sy := width/2+float64(paper.Bounds().Min.X), height/2+float64(paper.Bounds().Min.Y)
	transform := f64.Aff3{c, -s, center[0] - c*sx + s*sy,
		s, c, center[1] - s*sx - c*sy}
	if shot.shapedPaper {
		paintShapedShadow(canvas, paper, transform)
	} else {
		paintContactShadow(canvas, center, width*scale/2, height*scale/2, sine, cosine)
	}
	draw.BiLinear.Transform(canvas, transform, paper, paper.Bounds(), draw.Over, nil)

	variant := photoVariant{
		Photo: "handheld.png", Background: background.filename, BackgroundSHA256: background.checksum,
		TiltDegrees: tilt, Scale: scale, Center: center,
		Clutter: label,
	}
	for _, row := range rows {
		for i, p := range row.Corners {
			x, y := float64(p[0]), float64(p[1])
			row.Corners[i] = [2]int{int(math.Round(c*x - s*y + transform[2])), int(math.Round(s*x + c*y + transform[5]))}
		}
		variant.Rows = append(variant.Rows, row)
	}
	if shot.blur {
		r := rand.New(rand.NewPCG(seed, 14+shot.index<<32))
		variant.Blur = &blurEffect{Center: [2]float64{0.33 + r.Float64()*0.32, 0.54 + r.Float64()*0.18},
			Radius: [2]float64{0.32, 0.20}, Pixels: 4 + r.IntN(2)}
		blurPhoto(canvas, *variant.Blur)
	}
	if len(shot.glareRows) != 0 && (shot.index == 0 || shot.glareBoth) {
		paintPriceGlare(canvas, paper, transform, &variant, shot.glareRows)
	}
	return canvas, variant
}

func drawBackgroundLabel(canvas *image.RGBA, seed, shot uint64) string {
	labels := []string{"ABHOLUNG 17:20", "PARKZONE 2", "WERKSTATT REGAL 04", "KAFFEE 2,50 EUR", "KARTENAUSSCHNITT 17"}
	r := rand.New(rand.NewPCG(seed, 15+shot<<32))
	text := labels[r.IntN(len(labels))]
	note := image.NewRGBA(image.Rect(0, 0, len(text)*7+19, 26))
	draw.Draw(note, note.Bounds(), image.NewUniform(color.RGBA{R: 225, G: 214, B: 176, A: 255}), image.Point{}, draw.Src)
	pen := font.Drawer{Dst: note, Src: image.NewUniform(color.RGBA{R: 59, G: 63, B: 52, A: 255}), Face: basicfont.Face7x13, Dot: fixed.P(8, 17)}
	pen.DrawString(text)
	scale := float64(canvas.Bounds().Dx()) / 750
	x := float64(canvas.Bounds().Dx()) * (0.02 + r.Float64()*0.13)
	y := float64(canvas.Bounds().Dy()) * (0.018 + r.Float64()*0.035)
	draw.BiLinear.Transform(canvas, f64.Aff3{scale, -0.07 * scale, x, 0.07 * scale, scale, y}, note, note.Bounds(), draw.Over, nil)
	return text
}

func overlappingPhotos(paper *image.RGBA, rows []projectedRow, seed uint64, background backdrop, shot shotOptions, window, overlap int) ([]fixtureFile, []photoVariant, error) {
	var files []fixtureFile
	var views []photoVariant
	for first := 0; first < len(rows); first += window - overlap {
		end := min(first+window, len(rows))
		top, bottom := 0, paper.Bounds().Dy()
		if first > 0 {
			top, _ = rowVerticalExtent(rows[first])
		}
		if end < len(rows) {
			_, bottom = rowVerticalExtent(rows[end-1])
		}
		crop := image.Rect(0, top, paper.Bounds().Dx(), bottom)
		var visible []projectedRow
		for _, row := range rows {
			rowTop, rowBottom := rowVerticalExtent(row)
			if rowBottom <= top || rowTop >= bottom {
				continue
			}
			if row.Visibility != "hidden" && (rowTop < top || rowBottom > bottom) {
				row.Visibility = "partial"
			}
			visible = append(visible, row)
		}
		shot.index = uint64(len(views))
		picture, view := renderOnBackground(paper.SubImage(crop), visible, seed, background, shot)
		view.Photo = fmt.Sprintf("photo-%02d.png", len(views)+1)
		view.SourceCrop = &[4]int{crop.Min.X, crop.Min.Y, crop.Max.X, crop.Max.Y}
		encoded, err := pngFixture(view.Photo, picture)
		if err != nil {
			return nil, nil, err
		}
		files, views = append(files, encoded), append(views, view)
		if end == len(rows) {
			break
		}
	}
	return files, views, nil
}

func rowVerticalExtent(row projectedRow) (int, int) {
	return min(row.Corners[0][1], row.Corners[1][1]), max(row.Corners[2][1], row.Corners[3][1])
}

func paintShapedShadow(canvas *image.RGBA, paper image.Image, transform f64.Aff3) {
	width, height := canvas.Bounds().Dx(), canvas.Bounds().Dy()
	radius := max(1, width/110)
	transform[2] += float64(radius) * 0.35
	transform[5] += float64(radius) * 0.55
	mask := image.NewAlpha(canvas.Bounds())
	draw.BiLinear.Transform(mask, transform, paper, paper.Bounds(), draw.Over, nil)
	// An integral alpha image lets the shadow soften without drawing through a tear.
	stride := width + 1
	sums := make([]int64, stride*(height+1))
	for y := range height {
		var running int64
		for x := range width {
			running += int64(mask.Pix[mask.PixOffset(x, y)])
			i := (y+1)*stride + x + 1
			sums[i] = sums[i-stride] + running
		}
	}
	for y := range height {
		top, bottom := max(0, y-radius), min(height, y+radius+1)
		for x := range width {
			left, right := max(0, x-radius), min(width, x+radius+1)
			sum := sums[bottom*stride+right] - sums[top*stride+right] - sums[bottom*stride+left] + sums[top*stride+left]
			keep := 1 - 0.32*float64(sum)/float64(255*(right-left)*(bottom-top))
			offset := canvas.PixOffset(x, y)
			for channel := range 3 {
				canvas.Pix[offset+channel] = uint8(float64(canvas.Pix[offset+channel])*keep + 0.5)
			}
		}
	}
}

func paintContactShadow(canvas *image.RGBA, center [2]float64, halfWidth, halfHeight, sine, cosine float64) {
	// Upper-left light casts a small shadow under the bottom-right edge.
	softness := float64(canvas.Bounds().Dx()) * 0.015
	shadowX, shadowY := center[0]+softness*0.25, center[1]+softness*0.4
	for y := range canvas.Bounds().Dy() {
		for x := range canvas.Bounds().Dx() {
			dx, dy := float64(x)-shadowX, float64(y)-shadowY
			across := math.Abs(dx*cosine+dy*sine) - halfWidth
			down := math.Abs(-dx*sine+dy*cosine) - halfHeight
			if across >= softness || down >= softness {
				continue
			}
			distance := math.Hypot(max(0, across), max(0, down))
			fade := max(0, 1-distance/softness)
			keep := 1 - 0.26*fade*fade
			offset := canvas.PixOffset(x, y)
			for channel := range 3 {
				canvas.Pix[offset+channel] = uint8(float64(canvas.Pix[offset+channel])*keep + 0.5)
			}
		}
	}
}
