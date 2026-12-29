package llm

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"math"
	"testing"
)

// markedPreview is a black 40x20 PNG with a red top left corner.
func markedPreview(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 40, 20))
	for y := range 20 {
		for x := range 40 {
			c := color.RGBA{A: 255}
			if x < 8 && y < 8 {
				c.R = 255
			}
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// scripted answers chat calls in order and records them.
type scripted struct {
	Provider
	replies []string
	calls   [][]Image
}

func (s *scripted) Chat(_ context.Context, _ string, msgs []Message, opts ChatOptions) (string, error) {
	s.calls = append(s.calls, msgs[0].Images)
	if opts.Schema == nil {
		return "", errors.New("no reply schema")
	}
	if len(s.calls) > len(s.replies) {
		return "", errors.New("no reply left")
	}
	return s.replies[len(s.calls)-1], nil
}

func upright(n string) string { return `{"upright": ` + n + `}` }

func TestSuggestEditVotes(t *testing.T) {
	const paper = `{"box_2d": [0, 0, 1000, 1000]}`
	// The orders start at rotation 0, 2, 1 and 3.
	for name, c := range map[string]struct {
		replies []string
		turns   int
		err     error
	}{
		"two equal answers":      {[]string{upright("2"), upright("4"), paper}, 1, nil},
		"first image is a habit": {[]string{upright("1"), upright("2"), upright("3"), upright("1"), paper}, 3, nil},
		"majority of four":       {[]string{upright("3"), upright("2"), upright("2"), upright("3"), paper}, 2, nil},
		"tie":                    {[]string{upright("1"), upright("1"), upright("4"), upright("4")}, 0, ErrOrientationUnclear},
	} {
		p := &scripted{replies: c.replies}
		edit, err := SuggestEdit(context.Background(), p, "m", markedPreview(t))
		if !errors.Is(err, c.err) || edit.Turns != c.turns || len(p.calls) != len(c.replies) {
			t.Errorf("%s: got %+v, %v after %d calls", name, edit, err, len(p.calls))
		}
	}
}

func TestSuggestEditCropsTheTurnedPhoto(t *testing.T) {
	p := &scripted{replies: []string{upright("2"), upright("4"), `{"box_2d": [200, 10, 800, 700]}`}}
	edit, err := SuggestEdit(context.Background(), p, "m", markedPreview(t))
	if err != nil {
		t.Fatal(err)
	}
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
	if !near(edit.Left, 0) || !near(edit.Top, 0.2-cropMargin) || !near(edit.Right, 0.7+cropMargin) || !near(edit.Bottom, 0.8+cropMargin) {
		t.Errorf("crop = %+v", edit)
	}
	// The paper is searched in the photo turned clockwise: red moves to the top right.
	img, _, err := image.Decode(bytes.NewReader(p.calls[2][0].Data))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 20 || b.Dy() != 40 {
		t.Fatalf("turned size = %v", b)
	}
	if r, _, _, _ := img.At(17, 2).RGBA(); r < 0x8000 {
		t.Error("photo was not turned clockwise")
	}

	p = &scripted{replies: []string{upright("1"), upright("3"), `{"box_2d": [500, 500, 510, 510]}`}}
	if edit, err = SuggestEdit(context.Background(), p, "m", markedPreview(t)); err != nil || edit != (PhotoEdit{Right: 1, Bottom: 1}) {
		t.Errorf("implausible paper must not crop: %+v, %v", edit, err)
	}
}

func TestGrowToPaperNeverCutsTheReceipt(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 400, 600))
	paper := image.Rect(100, 50, 300, 560)
	for y := range 600 {
		for x := range 400 {
			c := color.RGBA{R: 120, G: 80, B: 40, A: 255}
			if image.Pt(x, y).In(paper) {
				c = color.RGBA{R: 235, G: 232, B: 225, A: 255}
			}
			img.Set(x, y, c)
		}
	}
	got := growToPaper(img, image.Rect(120, 200, 290, 400))
	if !paper.In(got) || got.Dx() > paper.Dx()+20 || got.Dy() > paper.Dy()+20 {
		t.Errorf("grown box = %v, paper = %v", got, paper)
	}
	if around := image.Rect(80, 30, 320, 580); growToPaper(img, around) != around {
		t.Error("a box around the paper must stay as it is")
	}
}

func TestSuggestEditRejectsBadInput(t *testing.T) {
	p := &scripted{}
	if _, err := SuggestEdit(context.Background(), p, "m", []byte("not an image")); err == nil || len(p.calls) != 0 {
		t.Error("undecodable preview reached the model")
	}
	for _, reply := range []string{"sorry", upright("7")} {
		if _, err := SuggestEdit(context.Background(), &scripted{replies: []string{reply}}, "m", markedPreview(t)); err == nil {
			t.Errorf("reply %q accepted", reply)
		}
	}
}
