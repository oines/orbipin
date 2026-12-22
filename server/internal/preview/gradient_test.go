package preview

import (
	"image"
	"testing"
)

func TestWidgetGradientMatchesAppearanceAndRespectsCorners(t *testing.T) {
	for _, dark := range []bool{false, true} {
		p := &painter{dark: dark}
		r := image.Rect(3, 5, 104, 106)
		dst := image.NewRGBA(r)
		if !p.gradient(dst, r, 8, Node{"colors": []any{Node{"light": "#ff0000", "dark": "#0000ff"}, "#00ff00", "#ffffff"}}) {
			t.Fatal("gradient missing")
		}
		first := dst.RGBAAt(7, 9)
		if dark != (first.B > first.R) || dst.RGBAAt(53, 55).G != 255 || dst.RGBAAt(97, 99).R < 215 || dst.RGBAAt(3, 5).A != 0 {
			t.Fatal("wrong gradient direction, stop, appearance or radius")
		}
	}
}
