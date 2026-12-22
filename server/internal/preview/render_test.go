package preview

import (
	"bytes"
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/orbipin/orbipin/server/internal/model"
)

func TestOfflineFrames(t *testing.T) {
	d := t.TempDir()
	sf := model.Surface{View: json.RawMessage(`{"version":2,"root":{"type":"text","text":"下一节课"},"variants":{"widgetSmall":{"type":"text","maxLines":1,"text":"This title is intentionally far too wide to fit in a small widget"},"islandCompactLeading":{"type":"symbol","name":"timer"},"islandCompactTrailing":{"type":"text","text":"25:00","style":"caption"}}}`), Presentations: []string{"widget", "live_activity"}}
	if err := Write(d, []model.Surface{sf}, time.Unix(0, 0), "both", model.Notification{Title: "课程取消", Body: "下午的课程取消了"}); err != nil {
		t.Fatal(err)
	}
	read := func(name string) []byte {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(d, "images", name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	var manifest struct {
		Frames      []shot
		Approximate bool
	}
	if err := json.Unmarshal(read("manifest.json"), &manifest); err != nil || !manifest.Approximate {
		t.Fatal(err)
	}
	if _, err := png.DecodeConfig(bytes.NewReader(read("overview.png"))); err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, f := range manifest.Frames {
		found[f.Target] = true
		cfg, err := png.DecodeConfig(bytes.NewReader(read(f.File)))
		if err != nil || cfg.Width != f.Width || cfg.Height != f.Height {
			t.Fatal(f, err)
		}
		if f.Target == "widgetSmall" && !strings.Contains(strings.Join(f.Warnings, " "), "truncate") {
			t.Fatal("expected truncation warning")
		}
		if f.Target == "islandCompactLeading" && len(f.Warnings) != 0 {
			t.Fatal(f.Warnings)
		}
		if f.Target == "notification" && len(f.Warnings) != 0 {
			t.Fatal(f.Warnings)
		}
	}
	for _, key := range []string{"islandCompactLeading", "notification", "widgetSmall", "lockScreen"} {
		if !found[key] {
			t.Fatal(key)
		}
	}
	if bytes.Equal(read("01-widgetMedium-light.png"), read("01-widgetMedium-dark.png")) {
		t.Fatal("light and dark frames identical")
	}
	if !strings.Contains(FontLicense, "SIL OPEN FONT LICENSE") {
		t.Fatal("missing font license")
	}
}

func TestShapeOpacityByViewVersion(t *testing.T) {
	// Center pixels from the v2 course banner and contribution grid colors.
	// A one-level drift is visible across an entire translucent fill.
	v2 := targetSet(t, `{"version":2,"root":{"type":"hstack","gap":0,"children":[
		{"type":"shape","kind":"roundedRectangle","color":"brand","opacity":0.1,"cornerRadius":"medium","frame":{"width":20,"height":20}},
		{"type":"shape","kind":"roundedRectangle","color":"muted","opacity":0.08,"cornerRadius":"small","frame":{"width":20,"height":20}}
	]}}`)["widgetMedium"]
	v3 := targetSet(t, `{"version":3,"root":{"type":"hstack","gap":0,"children":[
		{"type":"shape","name":"roundedRectangle","color":"brand","opacity":0.1,"cornerRadius":8,"width":20,"height":20},
		{"type":"shape","name":"roundedRectangle","color":"muted","opacity":0.08,"cornerRadius":4,"width":20,"height":20}
	]}}`)["widgetMedium"]
	p, err := newPainter(time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	for _, test := range []struct {
		name         string
		frame        Target
		dark         bool
		brand, muted int
	}{
		{"v2 light", v2, false, 0xe6f1ee, 0xf2f3f4},
		{"v3 light", v3, false, 0xe6f2ee, 0xf2f3f4},
		{"v2 dark", v2, true, 0x233231, 0x2a2b30},
		{"v3 dark", v3, true, 0x233231, 0x2a2c31},
	} {
		img := p.frame(test.frame, test.dark)
		if a, b := img.RGBAAt(52, 52), img.RGBAAt(92, 52); a != rgb(test.brand) || b != rgb(test.muted) {
			t.Errorf("%s: unexpected translucent colors %v %v", test.name, a, b)
		}
	}
}

func TestControlSymbolsWarnWithoutChangingPreviewWidth(t *testing.T) {
	p, err := newPainter(time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	for _, version := range []string{"2", "3"} {
		for _, kind := range []string{"button", "toggle"} {
			value := ""
			if kind == "toggle" {
				value = `,"isOn":true`
				if version == "3" {
					value = `,"value":true`
				}
			}
			render := func(symbol string) []byte {
				raw := `{"version":` + version + `,"root":{"type":"` + kind + `","label":"刷新","actionId":"refresh"` + value + symbol + `}}`
				return p.frame(targetSet(t, raw)["widgetMedium"], false).Pix
			}
			plain := render("")
			if len(p.warnings) != 0 {
				t.Fatalf("v%s plain %s: %v", version, kind, p.warnings)
			}
			icon := render(`,"symbol":"arrow.clockwise"`)
			if !bytes.Equal(plain, icon) || !strings.Contains(strings.Join(p.warnings, " "), "width excludes the "+kind+" symbol") {
				t.Errorf("v%s %s did not preserve layout and warn about the omitted symbol: %v", version, kind, p.warnings)
			}
		}
	}
}

// Regression: a short CI island lost both ends of its footer on-device.
// Check actual drawn glyphs rather than only the configured corner radius.
func TestExpandedIslandInsetAndIntrinsicHeight(t *testing.T) {
	frames := targetSet(t, `{"version":2,"root":{"type":"text","text":"CI"},"variants":{
		"islandExpandedLeading":{"type":"symbol","name":"clock"},
		"islandExpandedTrailing":{"type":"text","text":"6:53","style":"caption"},
		"islandExpandedCenter":{"type":"text","text":"CI","style":"subheadline"},
		"islandExpandedBottom":{"type":"hstack","children":[
			{"type":"text","text":"运行中","style":"caption","color":"brand"},
			{"type":"spacer"},{"type":"text","text":"oines/orbipin","style":"caption"}]}}}`, "live_activity")
	p, err := newPainter(time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	island := p.frame(frames["islandExpandedBottom"], true)
	w, h := island.Bounds().Dx(), island.Bounds().Dy()
	if w != 732 || h < 200 || h > 232 || island.RGBAAt(15, 38).A != 0 {
		t.Fatalf("unexpected short island mask: %dx%d", w, h)
	}
	left, right := w, 0
	for y := h - 68; y < h; y++ {
		for x := range w {
			pixel := island.RGBAAt(x, y)
			if pixel.G > 80 && pixel.A != 0 {
				left = min(left, x)
				right = max(right, x)
			}
		}
	}
	if left < 64 || left > 80 || right < w-80 || right >= w-64 {
		t.Fatalf("footer not inside the island's safe rectangle: %d...%d", left, right)
	}
	lock := p.frame(frames["lockScreen"], true)
	if lock.Bounds().Dy() != 128 {
		t.Fatalf("a single-line lock screen activity expanded to %d", lock.Bounds().Dy())
	}
}
