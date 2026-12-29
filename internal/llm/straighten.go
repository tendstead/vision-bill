package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png" // decoder for previews
	"slices"
)

const (
	// straightenMaxPixels bounds the memory used to decode a preview.
	straightenMaxPixels = 4_000_000
	// cropMargin widens the crop on every side, as a fraction of the photo.
	cropMargin = 0.02
	// minCropSide rejects a detected paper that is implausibly small.
	minCropSide = 0.1
)

// ErrOrientationUnclear means the model gave contradicting answers.
var ErrOrientationUnclear = errors.New("the photo orientation is unclear")

// PhotoEdit is a rotation in clockwise quarter turns followed by a crop. The
// crop edges are fractions of the rotated photo, as in the web photo editor.
type PhotoEdit struct {
	Turns  int     `json:"turns"`
	Left   float64 `json:"l"`
	Top    float64 `json:"t"`
	Right  float64 `json:"r"`
	Bottom float64 `json:"b"`
}

var (
	uprightSchema = map[string]any{"type": "object", "required": []string{"upright"},
		"properties": map[string]any{"upright": map[string]any{"type": "integer", "enum": []int{1, 2, 3, 4}}}}
	paperSchema = map[string]any{"type": "object", "required": []string{"box_2d"},
		"properties": map[string]any{"box_2d": map[string]any{"type": "array", "minItems": 4, "maxItems": 4,
			"items": map[string]any{"type": "integer", "minimum": 0, "maximum": 1000}}}}
)

// SuggestEdit asks the model how to turn and crop a photo so that the receipt
// is upright and fills the frame. preview is a reduced JPEG or PNG copy.
func SuggestEdit(ctx context.Context, p Provider, model string, preview []byte) (PhotoEdit, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(preview))
	if err != nil {
		return PhotoEdit{}, fmt.Errorf("decode preview: %w", err)
	}
	if cfg.Width*cfg.Height > straightenMaxPixels {
		return PhotoEdit{}, fmt.Errorf("preview is too large: %dx%d", cfg.Width, cfg.Height)
	}
	decoded, _, err := image.Decode(bytes.NewReader(preview))
	if err != nil {
		return PhotoEdit{}, fmt.Errorf("decode preview: %w", err)
	}
	var rotations [4]Image
	for turns := range rotations {
		data, err := encodeJPEG(rotate(decoded, turns))
		if err != nil {
			return PhotoEdit{}, err
		}
		rotations[turns] = Image{Name: "photo.jpg", MediaType: "image/jpeg", Data: data}
	}
	turns, err := uprightTurns(ctx, p, model, rotations)
	if err != nil {
		return PhotoEdit{}, err
	}
	edit := PhotoEdit{Turns: turns, Right: 1, Bottom: 1}
	var paper struct {
		Box [4]float64 `json:"box_2d"` // top, left, bottom, right in thousandths
	}
	if err := askJSON(ctx, p, model, []Image{rotations[turns]}, paperSchema,
		"Detect the receipt paper in this photo, including its whole printed area. Answer only with JSON: "+
			`{"box_2d": [ymin, xmin, ymax, xmax]} with coordinates normalized to 0-1000.`, &paper); err != nil {
		return PhotoEdit{}, err
	}
	b := paper.Box
	if b[3]-b[1] < 1000*minCropSide || b[2]-b[0] < 1000*minCropSide {
		return edit, nil
	}
	upright := rotate(decoded, turns)
	w, h := float64(upright.Rect.Dx()), float64(upright.Rect.Dy())
	crop := growToPaper(upright, image.Rect(int(b[1]/1000*w), int(b[0]/1000*h), int(b[3]/1000*w), int(b[2]/1000*h)))
	edit.Left, edit.Top = max(0, float64(crop.Min.X)/w-cropMargin), max(0, float64(crop.Min.Y)/h-cropMargin)
	edit.Right, edit.Bottom = min(1, float64(crop.Max.X)/w+cropMargin), min(1, float64(crop.Max.Y)/h+cropMargin)
	return edit, nil
}

// growToPaper moves the edges of the detected box outwards while there is
// still paper next to them. Models often place an edge inside the receipt, and
// a crop must never cut off printed rows. On a background as bright as the
// paper the box grows to the whole photo, which is harmless.
func growToPaper(img *image.RGBA, box image.Rectangle) image.Rectangle {
	light := func(x, y int) (luma, chroma int) {
		p := img.Pix[img.PixOffset(x, y):]
		r, g, b := int(p[0]), int(p[1]), int(p[2])
		return (r + g + b) / 3, max(r, g, b) - min(r, g, b)
	}
	// The paper is the bright part inside the box: its 80th luma percentile
	// and the median colour cast of the pixels near that brightness.
	var lumas, chromas [256]int
	for y := box.Min.Y; y < box.Max.Y; y++ {
		for x := box.Min.X; x < box.Max.X; x++ {
			l, _ := light(x, y)
			lumas[l]++
		}
	}
	white := percentile(lumas, 0.8)
	for y := box.Min.Y; y < box.Max.Y; y++ {
		for x := box.Min.X; x < box.Max.X; x++ {
			if l, c := light(x, y); l*10 >= white*9 {
				chromas[c]++
			}
		}
	}
	cast := percentile(chromas, 0.5)
	isPaper := func(strip image.Rectangle) bool {
		n := 0
		for y := strip.Min.Y; y < strip.Max.Y; y++ {
			for x := strip.Min.X; x < strip.Max.X; x++ {
				if l, c := light(x, y); l*4 > white*3 && c < cast+25 {
					n++
				}
			}
		}
		return n*20 > strip.Dx()*strip.Dy()
	}
	step := max(4, max(img.Rect.Dx(), img.Rect.Dy())/160)
	for {
		before := box
		for _, side := range []struct {
			strip image.Rectangle
			edge  *int
			to    int
		}{
			{image.Rect(box.Min.X, box.Min.Y-step, box.Max.X, box.Min.Y), &box.Min.Y, box.Min.Y - step},
			{image.Rect(box.Min.X, box.Max.Y, box.Max.X, box.Max.Y+step), &box.Max.Y, box.Max.Y + step},
			{image.Rect(box.Min.X-step, box.Min.Y, box.Min.X, box.Max.Y), &box.Min.X, box.Min.X - step},
			{image.Rect(box.Max.X, box.Min.Y, box.Max.X+step, box.Max.Y), &box.Max.X, box.Max.X + step},
		} {
			if strip := side.strip.Intersect(img.Rect); !strip.Empty() && isPaper(strip) {
				*side.edge = side.to
			}
		}
		box = box.Intersect(img.Rect)
		if box == before {
			return box
		}
	}
}

// percentile returns the smallest value with at least the given share of counts.
func percentile(counts [256]int, share float64) int {
	total := 0
	for _, n := range counts {
		total += n
	}
	seen := 0
	for value, n := range counts {
		seen += n
		if float64(seen) >= share*float64(total) {
			return value
		}
	}
	return 255
}

// uprightTurns shows the model all four rotations and asks for the upright
// one. A single answer leans towards the first image, so it asks in two orders.
// When the answers differ it asks in the other two and takes the majority.
func uprightTurns(ctx context.Context, p Provider, model string, rotations [4]Image) (int, error) {
	ask := func(first int) (int, error) {
		shown := make([]Image, 4)
		for i := range shown {
			shown[i] = rotations[(first+i)%4]
		}
		var answer struct {
			Upright int `json:"upright"`
		}
		if err := askJSON(ctx, p, model, shown, uprightSchema,
			"The four images show the same photo of a printed receipt in four rotations. In exactly one of them the "+
				"printed text is upright and reads normally from left to right. Answer only with JSON: "+
				`{"upright": <number of that image, 1 to 4>}`, &answer); err != nil {
			return 0, err
		}
		if answer.Upright < 1 || answer.Upright > 4 {
			return 0, fmt.Errorf("unexpected answer %d", answer.Upright)
		}
		return (first + answer.Upright - 1) % 4, nil
	}
	var votes [4]int
	for i, first := range []int{0, 2, 1, 3} {
		turns, err := ask(first)
		if err != nil {
			return 0, err
		}
		votes[turns]++
		if i == 1 && votes[turns] == 2 {
			return turns, nil
		}
	}
	most := slices.Max(votes[:])
	best := slices.Index(votes[:], most)
	if most == 1 || slices.Contains(votes[best+1:], most) {
		return 0, ErrOrientationUnclear
	}
	return best, nil
}

func askJSON(ctx context.Context, p Provider, model string, images []Image, schema map[string]any, prompt string, out any) error {
	reply, err := p.Chat(ctx, model, []Message{{Role: "user", Text: prompt, Images: images}}, ChatOptions{Schema: schema})
	if err != nil {
		return err
	}
	if err := json.Unmarshal([]byte(replyJSON(reply)), out); err != nil {
		return fmt.Errorf("unexpected reply: %w", err)
	}
	return nil
}

// rotate turns src clockwise by the given number of quarter turns.
func rotate(src image.Image, turns int) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	size := image.Rect(0, 0, w, h)
	if turns%2 == 1 {
		size = image.Rect(0, 0, h, w)
	}
	dst := image.NewRGBA(size)
	for y := range h {
		for x := range w {
			dx, dy := x, y
			switch turns {
			case 1:
				dx, dy = h-1-y, x
			case 2:
				dx, dy = w-1-x, h-1-y
			case 3:
				dx, dy = y, w-1-x
			}
			dst.Set(dx, dy, src.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return dst
}

func encodeJPEG(img image.Image) ([]byte, error) {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 90}); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
