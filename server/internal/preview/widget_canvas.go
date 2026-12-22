package preview

import (
	"image"
	"image/color"
	"math"

	"golang.org/x/image/vector"
)

type canvasPoint struct{ x, y float64 }

func (a canvasPoint) add(b canvasPoint) canvasPoint { return canvasPoint{a.x + b.x, a.y + b.y} }
func (a canvasPoint) sub(b canvasPoint) canvasPoint { return canvasPoint{a.x - b.x, a.y - b.y} }
func (a canvasPoint) scale(k float64) canvasPoint   { return canvasPoint{a.x * k, a.y * k} }
func (a canvasPoint) length() float64               { return math.Hypot(a.x, a.y) }

type contour struct {
	points []canvasPoint
	closed bool
}

// Subdivide by the maximum second derivative to keep the chord error below
// a fraction of one pixel. Bound work independently of the declared frame.
func (c *contour) curve(b, d, e canvasPoint) {
	a := c.points[len(c.points)-1]
	bend := max(a.sub(b.scale(2)).add(d).length(), b.sub(d.scale(2)).add(e).length())
	n := min(256, max(1, int(math.Ceil(math.Sqrt(6*bend)))))
	for i := 1; i <= n; i++ {
		t := float64(i) / float64(n)
		u := 1 - t
		pt := a.scale(u * u * u).add(b.scale(3 * u * u * t)).add(d.scale(3 * u * t * t)).add(e.scale(t * t * t))
		c.points = append(c.points, pt)
	}
}

// Stroke geometry consists of butt-ended strips and miter joins, all with
// the same winding. They share one coverage mask so translucent joins are
// composited only once. Acute corners past the miter limit use a bevel.
func (c contour) stroke(z *vector.Rasterizer, radius float64) {
	var first, prev canvasPoint
	start := c.points[0]
	a := start
	join := func(at, left, right canvasPoint) {
		turn := left.x*right.y - left.y*right.x
		if turn == 0 {
			return
		}
		if turn > 0 {
			left, right = left.scale(-1), right.scale(-1)
		} else {
			left, right = right, left
		}
		begin, end := at.add(left), at.add(right)
		z.MoveTo(float32(at.x), float32(at.y))
		z.LineTo(float32(begin.x), float32(begin.y))
		denom := 1 + (left.x*right.x+left.y*right.y)/(radius*radius)
		if denom >= 0.02 { // miter length <= 10 times the stroke radius
			m := at.add(left.add(right).scale(1 / denom))
			z.LineTo(float32(m.x), float32(m.y))
		}
		z.LineTo(float32(end.x), float32(end.y))
		z.ClosePath()
	}
	segment := func(b canvasPoint) {
		d := b.sub(a)
		size := d.length()
		if size < 1e-7 {
			return
		}
		normal := canvasPoint{-d.y, d.x}.scale(radius / size)
		if prev == (canvasPoint{}) {
			first = normal
		} else {
			join(a, prev, normal)
		}
		p, q, r, s := a.add(normal), a.sub(normal), b.sub(normal), b.add(normal)
		z.MoveTo(float32(p.x), float32(p.y))
		z.LineTo(float32(q.x), float32(q.y))
		z.LineTo(float32(r.x), float32(r.y))
		z.LineTo(float32(s.x), float32(s.y))
		z.ClosePath()
		a, prev = b, normal
	}
	for _, b := range c.points[1:] {
		segment(b)
	}
	if c.closed {
		segment(start)
		join(start, prev, first)
	}
}

func (c contour) fill(z *vector.Rasterizer) {
	z.MoveTo(float32(c.points[0].x), float32(c.points[0].y))
	for _, p := range c.points[1:] {
		z.LineTo(float32(p.x), float32(p.y))
	}
	z.ClosePath()
}

// Canvas and Path share the iOS command stream. Coordinates are relative
// to this drawing, while stroke widths are measured in points at 2x.
func paintCanvas(img *image.RGBA, node Node, frame image.Rectangle, tint color.RGBA) {
	clip := frame.Intersect(img.Bounds())
	if clip.Empty() || tint.A == 0 {
		return
	}
	w, h := float64(frame.Dx()), float64(frame.Dy())
	var path []contour
	var raster vector.Rasterizer
	flush := func(radius float64) {
		defer func() { path = path[:0] }()
		// Restrict the working mask to the visible extent of this paint
		// operation. A path with off-screen coordinates cannot grow it.
		x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
		for _, part := range path {
			if len(part.points) < 2 {
				continue
			}
			for _, p := range part.points {
				x0, y0, x1, y1 = min(x0, p.x), min(y0, p.y), max(x1, p.x), max(y1, p.y)
			}
		}
		if x0 > x1 {
			return
		}
		r := image.Rect(int(math.Floor(x0)), int(math.Floor(y0)), int(math.Ceil(x1)), int(math.Ceil(y1)))
		r = r.Inset(-int(math.Ceil(10 * radius))).Add(frame.Min).Intersect(clip)
		if r.Empty() {
			return
		}
		raster.Reset(r.Dx(), r.Dy())
		offset := canvasPoint{float64(r.Min.X - frame.Min.X), float64(r.Min.Y - frame.Min.Y)}
		for _, part := range path {
			if len(part.points) < 2 {
				continue
			}
			for i := range part.points {
				part.points[i] = part.points[i].sub(offset)
			}
			if radius > 0 {
				part.stroke(&raster, radius)
			} else {
				part.fill(&raster)
			}
		}
		raster.Draw(img, r, image.NewUniform(tint), image.Point{})
	}
	commands, _ := node["commands"].([]any)
	for _, raw := range commands {
		cmd := raw.(Node) // checkTree validated all commands before painting.
		num := func(k string, d, lo, hi float64) float64 {
			if v, ok := cmd[k].(float64); ok {
				return min(hi, max(lo, v))
			}
			return d
		}
		point := func(suffix string) canvasPoint {
			return canvasPoint{num("x"+suffix, 0, -2, 2) * w, num("y"+suffix, 0, -2, 2) * h}
		}
		p := point("")
		op := str(cmd, "op")
		switch op {
		case "move":
			path = append(path, contour{points: []canvasPoint{p}})
		case "line", "curve":
			if len(path) == 0 {
				continue
			}
			if last := path[len(path)-1]; last.closed {
				path = append(path, contour{points: []canvasPoint{last.points[0]}})
			}
			part := &path[len(path)-1]
			if op == "line" {
				part.points = append(part.points, p)
			} else {
				part.curve(point("1"), point("2"), p)
			}
		case "rect", "ellipse":
			dx, dy := num("width", 0, 0, 2)*w, num("height", 0, 0, 2)*h
			if op == "rect" {
				path = append(path, contour{closed: true, points: []canvasPoint{p, {p.x + dx, p.y}, {p.x + dx, p.y + dy}, {p.x, p.y + dy}}})
			} else if dx > 0 && dy > 0 {
				n := min(256, 4*max(3, int(math.Ceil(math.Sqrt(max(dx, dy))))))
				ellipse := contour{closed: true, points: make([]canvasPoint, n)}
				for i := range n {
					s, c := math.Sincos(2 * math.Pi * float64(i) / float64(n))
					ellipse.points[i] = canvasPoint{p.x + (1+c)*dx/2, p.y + (1+s)*dy/2}
				}
				path = append(path, ellipse)
			}
		case "close":
			if len(path) > 0 {
				path[len(path)-1].closed = true
			}
		case "fill":
			flush(0)
		case "stroke":
			flush(num("width", 1, 0.1, 32))
		}
	}
	flush(1)
}
