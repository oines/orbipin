package preview

import (
	"encoding/json"
	"image"
	"image/color"
	"strings"
	"testing"
	"time"
)

func TestCanvasAndPathGeometry(t *testing.T) {
	p, err := newPainter(time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	for _, kind := range []string{"canvas", "path"} {
		frames := targetSet(t, `{"version":3,"root":{"type":"`+kind+`","width":100,"height":80,"color":{"light":"#007755","dark":"#66EEFF"},"commands":[
			{"op":"rect","x":-0.3,"y":0.1,"width":0.5,"height":0.2},
			{"op":"ellipse","x":0.3,"y":0.1,"width":0.2,"height":0.2},{"op":"fill"},
			{"op":"move","x":0.65,"y":0.1},{"op":"line","x":0.9,"y":0.1},
			{"op":"line","x":0.9,"y":0.3},{"op":"close"},{"op":"stroke","width":2},
			{"op":"move","x":0.1,"y":0.75},
			{"op":"curve","x1":0.1,"y1":0.35,"x2":0.9,"y2":0.35,"x":0.9,"y":0.75},
			{"op":"stroke","width":3},
			{"op":"move","x":0.1,"y":0.9},{"op":"line","x":1.12,"y":0.9}
		]}}`, "widget")
		for _, dark := range []bool{false, true} {
			f := frames["widgetMedium"]
			drawn := p.frame(f, dark)
			if len(p.warnings) > 0 {
				t.Fatalf("unexpected drawing warning %v", p.warnings)
			}
			fg, bg := rgb(0x007755), rgb(0xffffff)
			if dark {
				fg, bg = rgb(0x66eeff), rgb(0x1f2024)
			}
			check := func(x, y int, want color.RGBA) {
				t.Helper()
				actual := drawn.RGBAAt(2*f.horizontalInset()+x, 2*f.Padding+y)
				if actual != want {
					t.Errorf("%s dark=%v (%d,%d) got %v want %v", kind, dark, x, y, actual, want)
				}
			}
			check(-1, 32, bg) // clipped rectangle
			check(0, 32, fg)
			check(40, 32, bg) // fill reset the path before stroke
			check(80, 32, fg) // ellipse center, then outside the ellipse
			check(61, 17, bg)
			check(155, 32, fg) // final diagonal from close
			check(168, 26, bg)
			check(181, 14, fg) // square miter corner
			check(100, 72, fg) // midpoint of cubic, not a straight line
			check(100, 76, bg)
			check(100, 120, bg)
			check(50, 142, bg) // 1pt implicit stroke = 2 pixels
			check(50, 143, fg)
			check(50, 144, fg)
			check(50, 145, bg)
			check(199, 144, fg)
			check(200, 144, bg)
		}
	}
}

func TestCanvasWindingAndClipping(t *testing.T) {
	var node Node
	err := json.Unmarshal([]byte(`{"type":"canvas","commands":[
		{"op":"rect","width":1,"height":1},
		{"op":"move","x":0.25,"y":0.25},{"op":"line","x":0.25,"y":0.75},
		{"op":"line","x":0.75,"y":0.75},{"op":"line","x":0.75,"y":0.25},{"op":"fill"}
	]}`), &node)
	if err != nil {
		t.Fatal(err)
	}
	// The clip trims the right half without rescaling the path. The inner
	// subpath runs in the opposite direction to leave a hole on fill.
	img := image.NewRGBA(image.Rect(10, 10, 110, 130))
	paintCanvas(img, node, image.Rect(20, 20, 200, 120), rgb(0xff3344))
	if img.RGBAAt(40, 70).A != 255 || img.RGBAAt(95, 70).A != 0 || img.RGBAAt(19, 70).A != 0 || img.RGBAAt(20, 120).A != 0 {
		t.Fatal("wrong winding or bounds")
	}
}

func TestCanvasCommandValidation(t *testing.T) {
	commands := make([]any, 513)
	for i := range commands {
		commands[i] = Node{"op": "close"}
	}
	canvas := Node{"type": "canvas", "commands": commands[:512]}
	combined := Node{"type": "vstack", "children": []any{canvas, canvas, canvas, canvas}}
	if _, err := checkTree(combined, false, nil); err != nil {
		t.Fatal(err)
	}
	for _, sample := range []struct {
		node   Node
		reason string
	}{
		{Node{"type": "path", "commands": commands}, "512"},
		{Node{"type": "canvas", "commands": commands, "skeleton": true}, "512"},
		{Node{"type": "vstack", "children": []any{combined, Node{"type": "bar", "values": []any{float64(0)}}}}, "chart budget"},
		{Node{"type": "canvas", "commands": []any{Node{"op": "fillImage"}}}, "drawing op"},
		{Node{"type": "path", "commands": []any{Node{"op": "move", "x": "0.5"}}}, "finite number"},
		{Node{"type": "canvas", "commands": []any{"line"}}, "drawing op"},
	} {
		if _, err := checkTree(sample.node, false, nil); err == nil || !strings.Contains(err.Error(), sample.reason) {
			t.Errorf("expected %q, got %v", sample.reason, err)
		}
	}
}
