package preview

import (
	_ "embed"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"slices"
	"strconv"
	"strings"
	"time"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

//go:embed fonts/preview.ttf
var typeface []byte

//go:embed fonts/ipa.ttf
var phonetics []byte

//go:embed fonts/OFL.txt
var FontLicense string

// Keep existing metrics and glyphs. Missing phonetic symbols must use the
// same fallback for line wrapping, measurement and actual glyph painting.
type previewFace struct {
	font.Face
	fallback font.Face
}

func (f previewFace) selectFace(r rune) font.Face {
	if r >= 0x014a && r <= 0x1dbf {
		if _, ok := f.Face.GlyphAdvance(r); !ok {
			return f.fallback
		}
	}
	return f.Face
}

func (f previewFace) Glyph(dot fixed.Point26_6, r rune) (image.Rectangle, image.Image, image.Point, fixed.Int26_6, bool) {
	return f.selectFace(r).Glyph(dot, r)
}

func (f previewFace) GlyphBounds(r rune) (fixed.Rectangle26_6, fixed.Int26_6, bool) {
	return f.selectFace(r).GlyphBounds(r)
}

func (f previewFace) GlyphAdvance(r rune) (fixed.Int26_6, bool) {
	return f.selectFace(r).GlyphAdvance(r)
}

func (f previewFace) Close() error {
	return errors.Join(f.Face.Close(), f.fallback.Close())
}

type painter struct {
	family        *opentype.Font
	fallback      *opentype.Font
	faces         map[int]font.Face
	now           time.Time
	dark, compact bool
	warnings      []string
}

func newPainter(now time.Time) (*painter, error) {
	f, err := opentype.Parse(typeface)
	if err != nil {
		return nil, err
	}
	fallback, err := opentype.Parse(phonetics)
	if err != nil {
		return nil, err
	}
	return &painter{family: f, fallback: fallback, faces: map[int]font.Face{}, now: now}, nil
}
func (p *painter) close() {
	for _, f := range p.faces {
		f.Close()
	}
}
func (p *painter) warn(s string) {
	if !slices.Contains(p.warnings, s) {
		p.warnings = append(p.warnings, s)
	}
}
func (p *painter) face(px int) font.Face {
	if f := p.faces[px]; f != nil {
		return f
	}
	options := &opentype.FaceOptions{Size: float64(px), DPI: 72}
	primary, _ := opentype.NewFace(p.family, options)
	ipa, _ := opentype.NewFace(p.fallback, options)
	f := previewFace{primary, ipa}
	p.faces[px] = f
	return f
}
func (p *painter) inkValue(v any) string {
	if obj, ok := v.(Node); ok {
		if colors, ok := obj["colors"].([]any); ok && len(colors) != 0 {
			p.warn("Gradient uses its first color")
			return p.inkValue(colors[0])
		}
		if p.dark {
			return str(obj, "dark")
		}
		return str(obj, "light")
	}
	name, _ := v.(string)
	return name
}
func (p *painter) ink(name string) color.RGBA {
	if strings.HasPrefix(name, "#") && (len(name) == 7 || len(name) == 9) {
		if v, err := strconv.ParseUint(name[1:7], 16, 24); err == nil {
			c := rgb(int(v))
			if len(name) == 9 {
				if alpha, err := strconv.ParseUint(name[7:9], 16, 8); err == nil {
					return opacity(c, float64(alpha)/255)
				}
			}
			return c
		}
	}
	if name == "clear" {
		return color.RGBA{}
	}
	if name == "secondary" {
		name = "muted"
	}
	palette := map[string][2]int{
		"white": {0xffffff, 0xffffff}, "black": {0x0, 0x0}, "gray": {0x8e8e93, 0x8e8e93},
		"red": {0xff3b30, 0xff453a}, "green": {0x34c759, 0x30d158}, "blue": {0x007aff, 0x0a84ff},
		"orange": {0xff9500, 0xff9f0a}, "purple": {0xaf52de, 0xbf5af2}, "yellow": {0xffcc00, 0xffd60a},
		"muted": {0x616975, 0xb5bdc9}, "brand": {0x087858, 0x4bdbad}, "accent": {0x0072dc, 0x5bb3ff}, "success": {0x14894d, 0x46d588}, "warning": {0xb35600, 0xffb141}, "danger": {0xc92c26, 0xff746e}}
	pair, ok := palette[name]
	if !ok {
		pair = [2]int{0x11151b, 0xfafafa}
	}
	if p.dark {
		return rgb(pair[1])
	}
	return rgb(pair[0])
}
func (p *painter) text(img *image.RGBA, x, y int, f font.Face, s string, c color.RGBA, bold bool) {
	drawer := font.Drawer{Dst: img, Src: image.NewUniform(c), Face: f, Dot: fixed.P(x, y)}
	drawer.DrawString(s)
	if bold {
		drawer.Dot = fixed.P(x+1, y)
		drawer.DrawString(s)
	}
}

func (p *painter) tile(dst, src *image.RGBA, area image.Rectangle, label, mode string) {
	pad := max(4, area.Dx()/18)
	box := area.Inset(pad)
	if area.Dx() >= 280 {
		p.text(dst, box.Min.X+1, box.Min.Y+19, p.face(19), label, rgb(0x263540), true)
		p.text(dst, box.Max.X-44, box.Min.Y+19, p.face(15), mode, rgb(0x526477), false)
		box.Min.Y += 30
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	if w > box.Dx() || h > box.Dy() {
		r := min(float64(box.Dx())/float64(w), float64(box.Dy())/float64(h))
		w = int(float64(w) * r)
		h = int(float64(h) * r)
	}
	at := box.Min.Add(image.Pt((box.Dx()-w)/2, (box.Dy()-h)/2))
	xdraw.BiLinear.Scale(dst, image.Rectangle{at, at.Add(image.Pt(w, h))}, src, src.Bounds(), draw.Over, nil)
}

func (p *painter) caption(n Node) string {
	switch n["type"] {
	case "date", "timer":
		val := str(n, "date")
		if n["type"] == "timer" {
			val = str(n, "target")
		}
		t, err := time.Parse(time.RFC3339Nano, val)
		if err != nil {
			return "—"
		}
		t = t.In(p.now.Location())
		d := t.Sub(p.now)
		if n["type"] == "timer" {
			if n["direction"] == "up" {
				d = -d
			}
			sec := max(0, int(d.Round(time.Second)/time.Second))
			if sec >= 3600 {
				return fmt.Sprintf("%d:%02d:%02d", sec/3600, sec/60%60, sec%60)
			}
			return fmt.Sprintf("%d:%02d", sec/60, sec%60)
		}
		switch n["format"] {
		case "date":
			return t.Format("2006-01-02")
		case "relative", "offset":
			return strings.TrimSuffix(d.Round(time.Minute).String(), "0s")
		}
		return t.Format("15:04")
	case "link", "button", "toggle":
		return str(n, "label")
	}
	return str(n, "text")
}

func (p *painter) lines(f font.Face, text string, width, limit int) []string {
	var lines []string
	var line []rune
	var used fixed.Int26_6
	for _, ch := range text {
		adv, ok := f.GlyphAdvance(ch)
		if !ok && ch != '\n' {
			p.warn("A glyph is missing in the preview font")
		}
		if ch == '\n' || (used+adv).Ceil() > width {
			if len(lines)+1 >= limit {
				for len(line) > 0 && font.MeasureString(f, string(line)+"…").Ceil() > width {
					line = line[:len(line)-1]
				}
				line = append(line, '…')
				p.warn("Text may truncate at this size")
				break
			}
			lines = append(lines, string(line))
			line = nil
			used = 0
			if ch == '\n' {
				continue
			}
		}
		line = append(line, ch)
		used += adv
	}
	return append(lines, string(line))
}

func opacity(c color.RGBA, amount float64) color.RGBA {
	alpha := max(0.0, min(1.0, amount))
	return color.RGBA{uint8(float64(c.R) * alpha), uint8(float64(c.G) * alpha), uint8(float64(c.B) * alpha), uint8(float64(c.A) * alpha)}
}
