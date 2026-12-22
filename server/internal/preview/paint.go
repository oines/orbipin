package preview

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"

	"golang.org/x/image/font"
)

func (p *painter) frame(t Target, dark bool) *image.RGBA {
	p.warnings = nil
	p.dark = dark
	p.compact = t.Key == "lockScreenInline" || t.Key == "lockScreenCircular" || t.Key == "menuBar" || t.Key == "islandMinimal" || t.Key == "islandCompactLeading"
	px, py := 2*t.horizontalInset(), 2*t.Padding
	b := p.measure(t.Root, 2*t.W-2*px)
	height := 2 * t.H
	if !b.flexY {
		switch t.Key {
		case "islandExpandedBottom":
			height = min(height, max(200, b.h+2*py))
		case "lockScreen":
			height = min(height, max(128, b.h+2*py))
		}
	}
	r := image.Rect(0, 0, t.W*2, height)
	img := image.NewRGBA(r)
	bg := rgb(0xffffff)
	if dark {
		bg = rgb(0x1f2024)
	}
	if t.Dark {
		bg = rgb(0x010102)
	}
	draw.Draw(img, r, image.NewUniform(bg), image.Point{}, draw.Src)
	bounds := image.Rect(px, py, r.Dx()-px, r.Dy()-py)
	w, h := min(b.w, bounds.Dx()), min(b.h, bounds.Dy())
	if b.flexX {
		w = bounds.Dx()
	}
	if b.flexY {
		h = bounds.Dy()
	}
	at := bounds.Min
	if t.Dark || t.Key == "lockScreenCircular" || t.Key == "lockScreen" || t.Key == "menuBar" {
		at.X += (bounds.Dx() - w) / 2
	}
	if t.Dark || t.Key == "lockScreen" || t.Key == "lockScreenCircular" || t.Key == "lockScreenInline" || t.Key == "menuBar" {
		at.Y += (bounds.Dy() - h) / 2
	}
	p.place(img, b, image.Rect(0, 0, w, h).Add(at))
	// Clip the entire composited frame, including an overflowing child.
	radius := 2 * t.Radius
	for y := range radius {
		for x := range radius {
			if (x-radius)*(x-radius)+(y-radius)*(y-radius) > radius*radius {
				for _, dx := range []int{x, r.Dx() - x - 1} {
					for _, dy := range []int{y, r.Dy() - y - 1} {
						img.SetRGBA(dx, dy, color.RGBA{})
					}
				}
			}
		}
	}
	return img
}
func pill(dst *image.RGBA, r image.Rectangle, radius int, c color.RGBA) {
	if r.Empty() {
		return
	}
	radius = min(radius, r.Dx()/2, r.Dy()/2)
	src := image.NewUniform(c)
	if radius == 0 {
		draw.Draw(dst, r, src, image.Point{}, draw.Over)
		return
	}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		d := max(0, radius-min(y-r.Min.Y, r.Max.Y-y-1))
		inset := radius - int(math.Round(math.Sqrt(float64(radius*radius-d*d))))
		draw.Draw(dst, image.Rect(r.Min.X+inset, y, r.Max.X-inset, y+1), src, image.Point{}, draw.Over)
	}
}

func line(dst *image.RGBA, a, b image.Point, r int, c color.RGBA) {
	dx, dy := b.X-a.X, b.Y-a.Y
	count := max(1, int(math.Abs(float64(dx))), int(math.Abs(float64(dy))))
	for i := 0; i <= count; i++ {
		x, y := a.X+dx*i/count, a.Y+dy*i/count
		pill(dst, image.Rect(x-r, y-r, x+r+1, y+r+1), r, c)
	}
}
func arc(img *image.RGBA, r image.Rectangle, value float64, stroke int, c color.RGBA) {
	center := r.Min.Add(r.Size().Div(2))
	radius := float64(min(r.Dx(), r.Dy())/2 - stroke - 1)
	if radius <= 0 {
		return
	}
	prev := center.Add(image.Pt(0, -int(radius)))
	for i := 1; i <= int(180*value); i++ {
		angle := float64(i) * math.Pi / 90
		at := center.Add(image.Pt(int(math.Round(radius*math.Sin(angle))), -int(math.Round(radius*math.Cos(angle)))))
		line(img, prev, at, stroke, c)
		prev = at
	}
}

func (p *painter) leaf(img *image.RGBA, b *box, outer, r image.Rectangle) {
	if r.Empty() {
		return
	}
	n := b.n
	ink := p.ink(p.inkValue(n["color"]))
	muted := rgb(0xe4e8ed)
	if p.dark {
		muted = rgb(0x383b42)
	}
	brand := p.ink("brand")
	if n["color"] != nil {
		brand = ink
	}
	switch b.kind {
	case "hstack", "vstack", "zstack", "grid", "spacer":
		return
	case "divider":
		pill(img, r, 0, muted)
		return
	case "canvas", "path":
		if a, ok := n["opacity"].(float64); ok {
			ink = opacity(ink, a)
		}
		paintCanvas(img, n, r, ink)
		return
	case "shape", "widgetShape":
		radius := map[string]int{"none": 0, "small": 8, "medium": 16, "large": 28, "full": 800}[str(n, "cornerRadius")]
		switch n["kind"] {
		case "circle", "capsule":
			radius = 800
		case "roundedRectangle":
			if n["cornerRadius"] == nil {
				radius = 16
			}
		default:
			radius = 0
		}
		if n["color"] == nil {
			ink = p.ink("muted")
		}
		if a, ok := n["opacity"].(float64); ok {
			if b.kind == "shape" {
				// View v2 quantizes straight alpha before premultiplication.
				ink = color.RGBAModel.Convert(color.NRGBA{ink.R, ink.G, ink.B, uint8(255 * a)}).(color.RGBA)
			} else {
				ink = opacity(ink, a)
			}
		}
		if b.kind == "widgetShape" {
			radius = 2 * number(n, "cornerRadius", radius/2)
		}
		pill(img, r, radius, ink)
		return
	case "image":
		pill(img, r, 12, muted)
		p.warn("Image represented by a placeholder; no asset was fetched")
		p.symbol(img, r, "photo", p.ink("muted"))
		return
	case "symbol":
		p.symbol(img, r, str(n, "name"), ink)
		return
	case "gauge", "progress":
		v, _ := n["value"].(float64)
		v = max(0, min(1, v))
		if b.kind == "gauge" && n["style"] != "linear" {
			arc(img, r, 1, 4, muted)
			arc(img, r, v, 4, brand)
			return
		}
		pill(img, r, 12, muted)
		r.Max.X = r.Min.X + int(float64(r.Dx())*v)
		pill(img, r, 12, brand)
		return
	case "sparkline":
		if n["plot"] != nil {
			p.widgetPlot(img, n, r, brand, muted)
			return
		}
		vals, _ := n["values"].([]any)
		if len(vals) == 0 {
			return
		}
		lo, hi := 1e10, -1e10
		for _, v := range vals {
			x, _ := v.(float64)
			lo = min(lo, x)
			hi = max(hi, x)
		}
		var prev image.Point
		for i, v := range vals {
			x, _ := v.(float64)
			t := .5
			if hi != lo {
				t = (x - lo) / (hi - lo)
			}
			at := r.Min.Add(image.Pt(2+i*max(0, r.Dx()-5)/max(1, len(vals)-1), 2+int((1-t)*float64(max(0, r.Dy()-5)))))
			if n["style"] == "bar" {
				w := max(1, r.Dx()/len(vals))
				x := r.Min.X + w*i
				pill(img, image.Rect(x, at.Y, x+max(1, w-3), r.Max.Y), 3, brand)
			} else if len(vals) == 1 {
				line(img, at, image.Pt(r.Max.X-2, at.Y), 2, brand)
			} else if i > 0 {
				line(img, prev, at, 2, brand)
			}
			prev = at
		}
		return
	case "badge":
		if n["tone"] != "neutral" && n["tone"] != nil {
			ink = p.ink(str(n, "tone"))
		}
		pill(img, outer.Inset(2*number(n, "padding", 0)), 18, muted)
	case "button", "link":
		ink = brand
		if n["style"] == "primary" {
			pill(img, outer.Inset(2*number(n, "padding", 0)), 20, rgb(0x087858))
			ink = rgb(0xffffff)
		} else if n["style"] == "secondary" || (n["style"] != "plain" && b.kind == "button") {
			pill(img, outer.Inset(2*number(n, "padding", 0)), 20, muted)
		}
		if n["disabled"] == true {
			ink = p.ink("muted")
		}
	case "toggle":
		y := (r.Max.Y + r.Min.Y) / 2
		track := image.Rect(r.Max.X-62, y-17, r.Max.X, y+17)
		x := track.Min.X + 17
		if n["isOn"] == true {
			x = track.Max.X - 17
			muted = brand
		}
		pill(img, track, 18, muted)
		pill(img, image.Rect(x-13, y-13, x+13, y+13), 13, rgb(0xffffff))
	}
	if len(b.lines) == 0 {
		return
	}
	f := p.face(b.px)
	y := r.Min.Y + (r.Dy()-len(b.lines)*b.lineHeight())/2 + b.lineHeight()/2 + int(float64(b.px)*.36)
	for _, s := range b.lines {
		width := font.MeasureString(f, s).Ceil()
		x := r.Min.X + offset(r.Dx()-width, b.align)
		p.text(img, x, y, f, s, ink, n["weight"] == "bold" || n["weight"] == "semibold" || n["style"] == "headline")
		y += b.lineHeight()
	}
}

// Use simple geometric stand-ins. No Apple icon artwork is redistributed.
func (p *painter) symbol(img *image.RGBA, r image.Rectangle, name string, c color.RGBA) {
	mid := r.Min.Add(r.Size().Div(2))
	size := min(r.Dx(), r.Dy(), 64)
	at := func(x, y int) image.Point { return mid.Add(image.Pt(x*size/24, y*size/24)) }
	stroke := max(1, size/24)
	switch strings.Split(name, ".")[0] {
	case "timer", "clock", "stopwatch":
		arc(img, image.Rectangle{at(-11, -10), at(11, 12)}, 1, stroke, c)
		line(img, mid, at(0, -6), stroke, c)
		line(img, mid, at(5, 3), stroke, c)
		if name != "clock" {
			line(img, at(-2, -11), at(2, -11), stroke, c)
		}
	case "checkmark":
		if strings.Contains(name, "circle") {
			arc(img, r, 1, stroke, c)
		}
		line(img, at(-5, 0), at(-1, 4), stroke, c)
		line(img, at(-1, 4), at(6, -4), stroke, c)
	case "photo":
		line(img, at(-9, 5), at(-2, -3), stroke, c)
		line(img, at(-2, -3), at(6, 5), stroke, c)
		line(img, at(1, 0), at(6, -4), stroke, c)
		line(img, at(6, -4), at(11, 3), stroke, c)
	default:
		p.warn("Symbol placeholder: " + name)
		arc(img, r, 1, stroke, c)
		line(img, at(0, -3), at(0, 3), stroke, c)
	}
}
