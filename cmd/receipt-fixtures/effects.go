package main

import (
	"fmt"
	"image"
	"math"
	"math/rand/v2"
	"strings"

	"golang.org/x/image/draw"
)

type enabledEffects struct{ coffee, tear, fold, bend, blur, clutter bool }

type paperEffects struct {
	Coffee *coffeeEffect `json:"coffee,omitempty"`
	Tear   *tearEffect   `json:"tear,omitempty"`
	Fold   *foldEffect   `json:"fold,omitempty"`
}

type coffeeEffect struct {
	Center [2]float64 `json:"center"`
	Radius float64    `json:"radius_of_width"`
	Phase  float64    `json:"phase"`
}

type tearEffect struct {
	Center float64 `json:"center_y"`
	Span   float64 `json:"half_span_of_height"`
	Depth  float64 `json:"depth_of_width"`
	Phase  float64 `json:"phase"`
}

type foldEffect struct {
	Kind     string  `json:"kind"`
	Position float64 `json:"position_y"`
	Strength float64 `json:"strength"`
}

type blurEffect struct {
	Center [2]float64 `json:"center"`
	Radius [2]float64 `json:"radius"`
	Pixels int        `json:"kernel_radius_px"`
}

func effectSelection(seed uint64, names string) (enabledEffects, error) {
	if names == "random" {
		r := rand.New(rand.NewPCG(seed, 10))
		geometry := r.IntN(3)
		return enabledEffects{coffee: r.IntN(2) == 0, tear: r.IntN(3) == 0,
			fold: geometry == 1, bend: geometry == 2, blur: r.IntN(2) == 0, clutter: r.IntN(2) == 0}, nil
	}
	var enabled enabledEffects
	if names == "" {
		return enabled, nil
	}
	choices := map[string]*bool{"coffee": &enabled.coffee, "tear": &enabled.tear,
		"fold": &enabled.fold, "bend": &enabled.bend, "blur": &enabled.blur, "clutter": &enabled.clutter}
	for name := range strings.SplitSeq(names, ",") {
		flag, ok := choices[strings.TrimSpace(name)]
		if !ok {
			return enabledEffects{}, fmt.Errorf("unknown photo effect %q", name)
		}
		*flag = true
	}
	if enabled.fold && enabled.bend {
		return enabledEffects{}, fmt.Errorf("choose a fold or a bend for the same piece of paper")
	}
	return enabled, nil
}

func paperRecipe(seed uint64, enabled enabledEffects) *paperEffects {
	var effects paperEffects
	if enabled.coffee {
		r := rand.New(rand.NewPCG(seed, 11))
		effects.Coffee = &coffeeEffect{[2]float64{0.12 + r.Float64()*0.16, 0.50 + r.Float64()*0.26},
			0.17 + r.Float64()*0.05, r.Float64() * 2 * math.Pi}
	}
	if enabled.tear {
		r := rand.New(rand.NewPCG(seed, 12))
		effects.Tear = &tearEffect{0.45 + r.Float64()*0.14, 0.10 + r.Float64()*0.08,
			0.14 + r.Float64()*0.12, r.Float64() * 2 * math.Pi}
	}
	if enabled.fold || enabled.bend {
		r := rand.New(rand.NewPCG(seed, 13))
		kind := "fold"
		if enabled.bend {
			kind = "bend"
		}
		effects.Fold = &foldEffect{kind, 0.33 + r.Float64()*0.12, 0.18 + r.Float64()*0.10}
	}
	if effects == (paperEffects{}) {
		return nil
	}
	return &effects
}

func preparePaper(clean image.Image, rows []printedRow, effects *paperEffects) (*image.RGBA, []projectedRow) {
	paper := image.NewRGBA(clean.Bounds())
	draw.Draw(paper, paper.Bounds(), clean, clean.Bounds().Min, draw.Src)
	var mapped []projectedRow
	for _, row := range rows {
		l, t, r, b := row.Bounds[0], row.Bounds[1], row.Bounds[2], row.Bounds[3]
		mapped = append(mapped, projectedRow{ID: row.ID, Corners: [4][2]int{{l, t}, {r, t}, {r, b}, {l, b}}})
	}
	if effects == nil {
		return paper, mapped
	}
	if effects.Coffee != nil {
		paintCoffee(paper, *effects.Coffee)
	}
	if effects.Tear != nil {
		tearPaper(paper, mapped, *effects.Tear)
	}
	if effects.Fold != nil {
		paper = foldPaper(paper, mapped, *effects.Fold)
	}
	return paper, mapped
}

func paintCoffee(paper *image.RGBA, stain coffeeEffect) {
	w, h := float64(paper.Bounds().Dx()), float64(paper.Bounds().Dy())
	cx, cy, radius := stain.Center[0]*w, stain.Center[1]*h, stain.Radius*w
	area := image.Rect(int(cx-radius*1.25), int(cy-radius*1.25), int(cx+radius*1.25)+1, int(cy+radius*1.25)+1)
	area = area.Intersect(paper.Bounds())
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			dx, dy := float64(x)-cx, (float64(y)-cy)*1.12
			angle := math.Atan2(dy, dx)
			rim := 1 + 0.10*math.Sin(3*angle+stain.Phase) + 0.045*math.Cos(9*angle)
			distance := math.Hypot(dx, dy) / radius
			intensity := 0.36*max(0, 1-math.Abs(distance-rim)/0.12) + 0.10*max(0, rim-distance)
			offset := paper.PixOffset(x, y)
			for channel, multiplier := range [3]float64{0.28, 0.55, 0.79} {
				paper.Pix[offset+channel] = uint8(float64(paper.Pix[offset+channel]) * (1 - intensity*multiplier))
			}
		}
	}
}

func tearPaper(paper *image.RGBA, rows []projectedRow, tear tearEffect) {
	w, h := paper.Bounds().Dx(), paper.Bounds().Dy()
	limits := make([]int, h)
	for y := range h {
		relative := (float64(y)/float64(h) - tear.Center) / tear.Span
		depth := max(0, 1-math.Abs(relative)) * (0.90 + 0.10*math.Sin(relative*34+tear.Phase))
		limits[y] = int(float64(w) * (1 - tear.Depth*depth))
		clear(paper.Pix[paper.PixOffset(limits[y], y):paper.PixOffset(w, y)])
	}
	for i, row := range rows {
		left, right := row.Corners[0][0], row.Corners[1][0]
		visible, clipped := false, false
		for y := row.Corners[0][1]; y < row.Corners[3][1]; y++ {
			visible = visible || limits[y] > left
			clipped = clipped || limits[y] < right
		}
		if !visible {
			rows[i].Visibility = "hidden"
		} else if clipped {
			rows[i].Visibility = "partial"
		}
	}
}

func foldPaper(paper *image.RGBA, rows []projectedRow, fold foldEffect) *image.RGBA {
	w, h := float64(paper.Bounds().Dx()), float64(paper.Bounds().Dy())
	hinge := h * fold.Position
	project := func(y float64) (destY, scale, shift float64) {
		beyond := max(0, y-hinge)
		distance := beyond / (h - hinge)
		curve := beyond
		if fold.Kind == "bend" {
			curve *= distance
		}
		return y - fold.Strength*curve, 1 - fold.Strength*curve/h, w * 0.055 * distance
	}
	height, _, _ := project(h)
	// An oblique camera gives the lower plane a different baseline angle.
	slope := fold.Strength * 0.34
	warped := image.NewRGBA(image.Rect(0, 0, int(w), int(math.Ceil(height+w*slope/2))))
	type scanLine struct {
		source     int
		scale      float64
		shift      float64
		brightness float64
	}
	scan := make([]scanLine, int(math.Ceil(height)))
	sourceY := 0
	for y := range scan {
		for sourceY+1 < int(h) {
			next, _, _ := project(float64(sourceY + 1))
			if next > float64(y)+0.5 {
				break
			}
			sourceY++
		}
		_, scale, shift := project(float64(sourceY))
		shade := 1 - 0.14*math.Exp(-math.Abs(float64(sourceY)-hinge)/12) -
			0.10*max(0, float64(sourceY)-hinge)/(h-hinge)
		scan[y] = scanLine{sourceY, scale, shift, shade}
	}
	for y := range warped.Bounds().Dy() {
		for x := range warped.Bounds().Dx() {
			flatY := float64(y)
			if flatY > hinge {
				angle := (float64(x) - w/2) * slope / (height - hinge)
				flatY = hinge + (flatY-hinge)/(1+angle)
			}
			if flatY >= float64(len(scan)) {
				continue
			}
			line := scan[int(flatY)]
			sourceX := int(math.Floor((float64(x)+0.5-w/2-line.shift)/line.scale + w/2))
			if sourceX < 0 || sourceX >= int(w) {
				continue
			}
			from, to := paper.PixOffset(sourceX, line.source), warped.PixOffset(x, y)
			for channel := range 3 {
				warped.Pix[to+channel] = uint8(float64(paper.Pix[from+channel]) * line.brightness)
			}
			warped.Pix[to+3] = paper.Pix[from+3]
		}
	}
	for i := range rows {
		for j, point := range rows[i].Corners {
			y, scale, shift := project(float64(point[1]))
			x := (float64(point[0])-w/2)*scale + w/2 + shift
			y += (x - w/2) * slope * max(0, y-hinge) / (height - hinge)
			rows[i].Corners[j] = [2]int{int(math.Round(x)), int(math.Round(y))}
		}
	}
	return warped
}

func blurPhoto(canvas *image.RGBA, blur blurEffect) {
	source := append([]byte(nil), canvas.Pix...)
	w, h := float64(canvas.Bounds().Dx()), float64(canvas.Bounds().Dy())
	cx, cy := blur.Center[0]*w, blur.Center[1]*h
	rx, ry := blur.Radius[0]*w, blur.Radius[1]*h
	area := image.Rect(int(cx-rx), int(cy-ry), int(cx+rx)+1, int(cy+ry)+1).Intersect(canvas.Bounds())
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			distance := math.Hypot((float64(x)-cx)/rx, (float64(y)-cy)/ry)
			radius := int(math.Round(float64(blur.Pixels) * max(0, 1-distance)))
			if radius == 0 {
				continue
			}
			sample := image.Rect(x-radius, y-radius, x+radius+1, y+radius+1).Intersect(canvas.Bounds())
			var rgb [3]int
			for sy := sample.Min.Y; sy < sample.Max.Y; sy++ {
				for sx := sample.Min.X; sx < sample.Max.X; sx++ {
					offset := canvas.PixOffset(sx, sy)
					for channel := range 3 {
						rgb[channel] += int(source[offset+channel])
					}
				}
			}
			offset := canvas.PixOffset(x, y)
			for channel := range 3 {
				canvas.Pix[offset+channel] = uint8(rgb[channel] / (sample.Dx() * sample.Dy()))
			}
		}
	}
}
