package preview

import (
	"image"
	"image/color"
	"image/draw"
	"math"
)

// Same start, end and evenly spaced stops as the device's SwiftUI gradient.
// A single scanline bounds temporary memory independently of nesting depth.
func (p *painter) gradient(dst *image.RGBA, rect image.Rectangle, radius int, background any) bool {
	props, _ := background.(Node)
	raw, _ := props["colors"].([]any)
	if len(raw) == 0 || rect.Empty() {
		return false
	}
	stops := make([]color.RGBA, min(len(raw), 10))
	for i := range stops {
		stops[i] = p.ink(p.inkValue(raw[i]))
	}
	if len(stops) == 1 {
		pill(dst, rect, radius, stops[0])
		return true
	}
	w, h := rect.Dx(), rect.Dy()
	row := image.NewRGBA(image.Rect(0, 0, w, 1))
	radius = max(0, min(radius, w/2, h/2))
	total := float64(w*w + h*h)
	for y := 0; y < h; y++ {
		d := max(0, radius-min(y, h-y-1))
		inset := radius - int(math.Round(math.Sqrt(float64(radius*radius-d*d))))
		for x := inset; x < w-inset; x++ {
			pos := ((float64(x)+0.5)*float64(w) + (float64(y)+0.5)*float64(h)) * float64(len(stops)-1) / total
			i := min(int(pos), len(stops)-2)
			a, b := stops[i], stops[i+1]
			f := pos - float64(i)
			mix := func(low, high uint8) uint8 { return uint8(float64(low)*(1-f) + float64(high)*f + 0.5) }
			row.SetRGBA(x, 0, color.RGBA{R: mix(a.R, b.R), G: mix(a.G, b.G), B: mix(a.B, b.B), A: mix(a.A, b.A)})
		}
		r := image.Rect(rect.Min.X+inset, rect.Min.Y+y, rect.Max.X-inset, rect.Min.Y+y+1)
		draw.Draw(dst, r, row, image.Pt(inset, 0), draw.Over)
	}
	return true
}
