package preview

import (
	"image"
	"image/color"
	"math"
	"sort"

	"golang.org/x/image/vector"
)

func opacity(c color.RGBA, amount float64) color.RGBA {
	alpha := max(0.0, min(1.0, amount))
	return color.RGBA{uint8(float64(c.R) * alpha), uint8(float64(c.G) * alpha), uint8(float64(c.B) * alpha), uint8(float64(c.A) * alpha)}
}

// Match the SwiftUI widget charts' zero-inclusive domain and row-major
// heatmap. The supplied rectangle has already been clipped to the frame.
func (p *painter) widgetPlot(img *image.RGBA, n Node, r image.Rectangle, tint, muted color.RGBA) {
	values, _ := n["values"].([]any)
	if len(values) == 0 {
		return
	}
	lo, hi, total := 0.0, 0.0, 0.0
	series := make([]float64, len(values))
	for i, raw := range values {
		value, _ := raw.(float64)
		x := max(-1e12, min(1e12, value))
		series[i] = x
		lo = min(lo, x)
		hi = max(hi, x)
		total += max(0, x)
	}
	span := max(hi-lo, 0.000001)
	w, h := r.Dx(), r.Dy()
	count := len(series)
	switch n["plot"] {
	case "heatmap":
		cols := number(n, "columns", 14)
		rows := (count + cols - 1) / cols
		side := min(w/cols, h/rows)
		gap := min(2*number(n, "gap", 2), side*3/5)
		if side < 3 {
			p.warn("Heatmap cells are too small")
		}
		for i, v := range series {
			x, y := i%cols, i/cols
			rect := image.Rect(w*x/cols, h*y/rows, w*(x+1)/cols-gap, h*(y+1)/rows-gap).Add(r.Min)
			c := opacity(tint, 0.2+0.8*(v-lo)/span)
			if v == 0 {
				c = muted
			}
			pill(img, rect, side/5, c)
		}
	case "pie":
		if total <= 0 {
			return
		}
		cumulative := make([]float64, count)
		sum := 0.0
		for i, v := range series {
			sum += max(0, v)
			cumulative[i] = sum / total * 2 * math.Pi
		}
		center, radius := r.Min.Add(image.Pt(w/2, h/2)), min(w, h)/2
		for y := -radius; y < radius; y++ {
			for x := -radius; x < radius; x++ {
				if x*x+y*y > radius*radius {
					continue
				}
				theta := math.Atan2(float64(x), float64(-y))
				if theta < 0 {
					theta += 2 * math.Pi
				}
				i := sort.Search(count, func(i int) bool { return cumulative[i] > theta })
				c := opacity(tint, 1-0.8*float64(i)/float64(count))
				x0, y0 := center.X+x, center.Y+y
				under := img.RGBAAt(x0, y0)
				bg := opacity(under, 1-float64(c.A)/255)
				img.SetRGBA(x0, y0, color.RGBA{R: c.R + bg.R, G: c.G + bg.G, B: c.B + bg.B, A: 255})
			}
		}
	case "bar", "area", "line":
		y := func(v float64) int { return min(h-1, int((hi-v)/span*float64(h))) }
		base := y(0)
		var path *vector.Rasterizer
		if n["plot"] == "area" {
			path = vector.NewRasterizer(w, h)
			path.MoveTo(0, float32(base))
		}
		var last image.Point
		for i, v := range series {
			at := image.Pt(i*(w-1)/max(1, count-1), y(v))
			if n["plot"] == "bar" {
				x := i * w / count
				rect := image.Rect(x, min(at.Y, base), x+max(1, w*4/(count*5)), max(at.Y, base))
				pill(img, rect.Add(r.Min), 4, tint)
			} else if path != nil {
				path.LineTo(float32(at.X), float32(at.Y))
			} else if i > 0 {
				line(img, last.Add(r.Min), at.Add(r.Min), 2, tint)
			}
			last = at
		}
		if path != nil {
			path.LineTo(float32(w), float32(base))
			path.ClosePath()
			path.Draw(img, r, image.NewUniform(opacity(tint, .25)), image.Point{})
		}
	}
}
