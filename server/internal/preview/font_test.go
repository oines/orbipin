package preview

import (
	"strings"
	"testing"
	"time"

	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
)

func TestWordCardPhonetics(t *testing.T) {
	p, err := newPainter(time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	for _, size := range []int{24, 30, 34} {
		f := p.face(size)
		for _, text := range []string{"/briːz/", "/ɡlɪmps/", "/ˈmeləʊ/", "/ˈkɪndl/"} {
			lines := p.lines(f, text, font.MeasureString(f, text).Ceil(), 1)
			if len(lines) != 1 || lines[0] != text || len(p.warnings) > 0 {
				t.Fatalf("size %d %s: %v %v", size, text, lines, p.warnings)
			}
			for _, r := range text {
				advance, measured := f.GlyphAdvance(r)
				bounds, width, bounded := f.GlyphBounds(r)
				rect, mask, _, drawn, ok := f.Glyph(fixed.P(0, size), r)
				if !ok || !measured || !bounded || rect.Empty() || mask == nil || bounds.Empty() ||
					advance <= 0 || width != advance || drawn != advance {
					t.Fatalf("glyph %U measured or painted incorrectly at %d", r, size)
				}
			}
		}
	}
	// Unrelated missing glyphs must still be reported, never papered over.
	p.lines(p.face(30), "\U0010ffff", 300, 1)
	if len(p.warnings) != 1 || !strings.Contains(p.warnings[0], "glyph is missing") {
		t.Fatal("lost a missing-glyph warning", p.warnings)
	}
	if !strings.Contains(FontLicense, "The Noto Project Authors") || !strings.Contains(FontLicense, "Adobe") {
		t.Fatal("missing bundled font copyright")
	}
}
