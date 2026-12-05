package main

import (
	"image"
	"math"
	"slices"

	"golang.org/x/image/math/f64"
)

func paintPriceGlare(canvas *image.RGBA, paper image.Image, transform f64.Aff3, view *photoVariant, ids []int) {
	var core image.Rectangle
	for i, row := range view.Rows {
		if !slices.Contains(ids, row.ID) || row.Visibility == "hidden" {
			continue
		}
		view.GlareRows = append(view.GlareRows, row.ID)
		view.Rows[i].Visibility = "partial"
		// Cover the right-hand price column, leaving each description readable.
		for _, v := range []float64{0.05, 0.80} {
			for _, u := range []float64{0.78, 1.02} {
				point := rowPoint(row, u, v)
				core = core.Union(image.Rectangle{Min: point, Max: point.Add(image.Pt(1, 1))})
			}
		}
	}
	if core.Empty() {
		return
	}
	halo := max(3, core.Dx()/9)
	area := core.Inset(-halo).Intersect(canvas.Bounds())
	determinant := transform[0]*transform[4] - transform[1]*transform[3]
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			// Restrict the reflection to the projected paper, including at a cropped edge.
			tx, ty := float64(x)+0.5-transform[2], float64(y)+0.5-transform[5]
			px := int(math.Floor((transform[4]*tx - transform[1]*ty) / determinant))
			py := int(math.Floor((transform[0]*ty - transform[3]*tx) / determinant))
			if _, _, _, alpha := paper.At(px, py).RGBA(); alpha == 0 {
				continue
			}
			dx := max(0, core.Min.X-x, x-core.Max.X+1)
			dy := max(0, core.Min.Y-y, y-core.Max.Y+1)
			strength := max(0, 1-math.Hypot(float64(dx), float64(dy))/float64(halo))
			// The core is saturated. A gradual falloff preserves some paper near the edge.
			strength *= strength
			offset := canvas.PixOffset(x, y)
			for channel := range 3 {
				value := float64(canvas.Pix[offset+channel])
				canvas.Pix[offset+channel] = uint8(math.Round(value + (255-value)*strength))
			}
		}
	}
}

func rowPoint(row projectedRow, x, y float64) image.Point {
	var point [2]int
	for axis := range 2 {
		top := float64(row.Corners[0][axis])*(1-x) + float64(row.Corners[1][axis])*x
		bottom := float64(row.Corners[3][axis])*(1-x) + float64(row.Corners[2][axis])*x
		point[axis] = int(math.Round(top*(1-y) + bottom*y))
	}
	return image.Pt(point[0], point[1])
}
