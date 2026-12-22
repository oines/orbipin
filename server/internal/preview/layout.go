package preview

import (
	"image"
	"strings"

	"golang.org/x/image/font"
)

func str(n Node, k string) string { v, _ := n[k].(string); return v }
func number(n Node, k string, fallback int) int {
	if v, ok := n[k].(float64); ok {
		return int(v)
	}
	return fallback
}

type box struct {
	n                        Node
	kind, align              string
	w, h, gap, pad, px, cols int
	flexX, flexY             bool
	kids                     []*box
	lines                    []string
}

func (p *painter) measure(n Node, width int) *box {
	if warning := str(n, "approximation"); warning != "" {
		p.warn(warning)
	}
	if size := number(n, "font", 11); size < 11 {
		p.warn("Small text may be hard to read")
	}
	b := &box{n: n, kind: str(n, "type"), align: str(n, "align"), pad: 2 * number(n, "padding", 0), gap: 2 * number(n, "gap", 8)}
	frame, _ := n["frame"].(Node)
	avail := max(1, min(width, 2*number(frame, "width", number(frame, "maxWidth", width)))-2*b.pad)
	b.cols = max(1, number(n, "columns", 1))
	switch b.kind {
	case "vstack", "hstack", "zstack", "grid":
		kids, _ := n["children"].([]any)
		childWidth := avail
		if b.kind == "grid" {
			childWidth = max(1, (avail-(b.cols-1)*b.gap)/b.cols)
			b.flexX = true
		}
		for _, raw := range kids {
			k := p.measure(raw.(Node), childWidth)
			// A spacer reserves length along its stack axis only.
			if k.kind == "spacer" {
				if b.kind == "hstack" {
					k.h = 0
				} else {
					k.w = 0
				}
			}
			b.kids = append(b.kids, k)
			if k.kind != "spacer" {
				b.flexX = b.flexX || k.flexX
				b.flexY = b.flexY || k.flexY
			}
			switch b.kind {
			case "vstack":
				b.h += k.h
				b.w = max(b.w, k.w)
				b.flexY = b.flexY || k.kind == "spacer"
			case "hstack":
				b.w += k.w
				b.h = max(b.h, k.h)
				b.flexX = b.flexX || k.kind == "spacer"
			default:
				b.w = max(b.w, k.w)
				b.h = max(b.h, k.h)
			}
		}
		gaps := max(0, len(kids)-1) * b.gap
		switch b.kind {
		case "hstack":
			b.w += gaps
		case "vstack":
			b.h += gaps
		case "grid":
			rows := (len(kids) + b.cols - 1) / b.cols
			b.w = b.w*b.cols + (b.cols-1)*b.gap
			b.h = b.h*rows + max(0, rows-1)*b.gap
		}
	case "spacer":
		b.w = 2 * number(n, "minLength", 0)
		b.h = b.w
	case "divider":
		b.flexX = true
		b.h = 2
	case "canvas", "path":
		b.flexX = true
		b.h = 2 * 72
	case "progress", "gauge", "sparkline":
		b.flexX = true
		b.h = 12
		if b.kind == "gauge" && n["style"] != "linear" {
			b.w = 90
			b.h = 90
			b.flexX = false
		}
		if b.kind == "sparkline" {
			b.h = 72
		}
	case "symbol":
		b.w = 38
		if n["size"] == "small" {
			b.w = 28
		}
		if n["size"] == "large" {
			b.w = 54
		}
		b.h = b.w
	case "shape", "widgetShape", "image":
	default:
		b.px = 2 * map[string]int{"largeTitle": 34, "title": 28, "headline": 17, "subheadline": 15, "body": 17, "callout": 16, "footnote": 13, "caption": 12, "code": 14}[str(n, "style")]
		if b.px == 0 {
			b.px = 34
		}
		if b.kind == "badge" {
			b.px = 24
			b.pad += 8
		}
		if b.kind == "button" || b.kind == "toggle" || b.kind == "link" {
			b.px = 30
			b.pad += 12
			if str(n, "symbol") != "" {
				p.warn("Preview width excludes the " + b.kind + " symbol and spacing; the label may truncate on device")
			}
		}
		if v, ok := n["font"].(float64); ok {
			b.px = max(2, int(v*2))
		}
		lines := number(n, "maxLines", 4)
		if p.compact || b.kind != "text" {
			lines = 1
		}
		f := p.face(b.px)
		b.lines = p.lines(f, p.caption(n), max(1, avail-2*b.pad+4*number(n, "padding", 0)), lines)
		for _, s := range b.lines {
			b.w = max(b.w, font.MeasureString(f, s).Ceil()+1)
		}
		b.h = len(b.lines) * b.lineHeight()
		if b.kind == "toggle" {
			b.w += 76
		}
	}
	b.w, b.flexX = constraint(frame, "width", b.w+2*b.pad, b.flexX)
	b.h, b.flexY = constraint(frame, "height", b.h+2*b.pad, b.flexY)
	return b
}
func (b *box) lineHeight() int { return b.px * 5 / 4 }
func constraint(frame Node, key string, size int, flex bool) (int, bool) {
	if v, ok := frame[key].(float64); ok {
		return int(v) * 2, false
	}
	field := strings.ToUpper(key[:1]) + key[1:]
	return min(max(size, 2*number(frame, "min"+field, 0)), 2*number(frame, "max"+field, 100000)), flex || frame[key] == "fill"
}
func offset(space int, align string) int {
	if space < 0 {
		return 0
	}
	switch align {
	case "trailing", "bottom":
		return space
	case "center":
		return space / 2
	}
	return 0
}
func (p *painter) place(img *image.RGBA, b *box, r image.Rectangle) {
	if b.kind == "spacer" {
		return
	}
	if b.w > r.Dx()+2 || b.h > r.Dy()+2 {
		p.warn("Content may be clipped at the frame edge")
	}
	r = r.Intersect(img.Bounds())
	if r.Empty() {
		return
	}
	canvas := img.SubImage(r).(*image.RGBA)
	if bg := b.n["background"]; bg != nil {
		radius := 2 * number(b.n, "cornerRadius", 0)
		if !p.gradient(canvas, r, radius, bg) {
			if color := p.inkValue(bg); color != "" {
				pill(canvas, r, radius, p.ink(color))
			}
		}
	}
	inner := r.Inset(b.pad)
	if len(b.kids) == 0 {
		p.leaf(canvas, b, r, inner)
		return
	}
	if inner.Empty() {
		return
	}
	switch b.kind {
	case "zstack":
		for _, kid := range b.kids {
			w, h := kid.w, kid.h
			if kid.flexX {
				w = inner.Dx()
			}
			if kid.flexY {
				h = inner.Dy()
			}
			a := strings.ToLower(b.align)
			dx, dy := (inner.Dx()-w)/2, (inner.Dy()-h)/2
			if strings.Contains(a, "leading") {
				dx = 0
			} else if strings.Contains(a, "trailing") {
				dx *= 2
			}
			if strings.Contains(a, "top") {
				dy = 0
			} else if strings.Contains(a, "bottom") {
				dy *= 2
			}
			p.place(canvas, kid, image.Rect(0, 0, w, h).Add(inner.Min.Add(image.Pt(dx, dy))))
		}
	case "grid":
		rows := (len(b.kids) + b.cols - 1) / b.cols
		dw, dh := (inner.Dx()+b.gap)/b.cols, (inner.Dy()+b.gap)/rows
		for i, kid := range b.kids {
			if dw <= b.gap || dh <= b.gap {
				p.warn("Grid cells are too small")
				return
			}
			w, h := dw-b.gap, dh-b.gap
			x := i % b.cols * dw
			y := i / b.cols * dh
			if !kid.flexX {
				x += offset(w-kid.w, b.align)
				w = min(w, kid.w)
			}
			p.place(canvas, kid, image.Rect(x, y, x+w, y+h).Add(inner.Min))
		}
	default:
		p.stack(canvas, b, inner)
	}
}

func (p *painter) stack(img *image.RGBA, b *box, r image.Rectangle) {
	horiz := b.kind == "hstack"
	total, cross := r.Dy(), r.Dx()
	if horiz {
		total, cross = cross, total
	}
	flex, used := 0, (len(b.kids)-1)*b.gap
	for _, k := range b.kids {
		if horiz {
			used += k.w
		} else {
			used += k.h
		}
		if k.kind == "spacer" || horiz && k.flexX || !horiz && k.flexY {
			flex++
		}
	}
	extra := max(0, total-used)
	pos := 0
	if flex == 0 {
		pos = extra / 2
	}
	for _, k := range b.kids {
		size, breadth, stretch, grow := k.h, k.w, k.flexX, k.flexY
		if horiz {
			size, breadth, stretch, grow = k.w, k.h, k.flexY, k.flexX
		}
		if grow || k.kind == "spacer" {
			piece := extra / flex
			size += piece
			extra -= piece
			flex--
		}
		if stretch {
			breadth = cross
		}
		a := b.align
		if horiz && a == "" {
			a = "center"
		}
		base := offset(cross-breadth, a)
		if k.kind != "spacer" {
			area := image.Rect(base, pos, base+breadth, pos+size)
			if horiz {
				area = image.Rect(pos, base, pos+size, base+breadth)
			}
			p.place(img, k, area.Add(r.Min).Intersect(r))
		}
		pos += size + b.gap
	}
}
