// Package preview produces offline, approximate raster previews from resolved
// View documents. No system fonts, Apple SDK, network or browser are required.
package preview

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"time"

	"github.com/orbipin/orbipin/server/internal/model"
)

type shot struct {
	Surface    int      `json:"surface"`
	Target     string   `json:"target"`
	Appearance string   `json:"appearance"`
	File       string   `json:"file"`
	Width      int      `json:"width"`
	Height     int      `json:"height"`
	Warnings   []string `json:"warnings,omitempty"`
}

// Write streams frames into a new directory. With several surfaces the
// overview is an index, and each original remains available at 2x.
func Write(directory string, surfaces []model.Surface, now time.Time, appearance string, alerts ...model.Notification) error {
	dir := filepath.Join(directory, "images")
	if len(surfaces)+len(alerts) == 0 || len(surfaces)+len(alerts) > 32 {
		return fmt.Errorf("preview expects 1–32 surfaces and notifications in total")
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		return err
	}
	sets := make([][]Target, 0, len(surfaces)+len(alerts))
	for _, sf := range surfaces {
		frames, err := Targets(sf)
		if err != nil {
			return err
		}
		sets = append(sets, frames)
	}
	for _, a := range alerts {
		sets = append(sets, []Target{{Key: "notification", Label: "Notification", W: 360, H: 126, Padding: 15, Radius: 24, Root: regionStack("vstack", 4,
			Node{"type": "text", "text": "OrbiPin", "style": "caption", "color": "muted"},
			Node{"type": "text", "text": a.Title, "style": "headline", "weight": "semibold", "maxLines": float64(1)},
			Node{"type": "text", "text": a.Body, "style": "subheadline", "maxLines": float64(3)})}})
	}
	modes := []string{appearance}
	if appearance == "both" {
		modes = []string{"light", "dark"}
	} else if appearance != "light" && appearance != "dark" {
		return fmt.Errorf("expected light, dark or both")
	}
	var frames []shot
	var labels []string
	for i, items := range sets {
		for _, target := range items {
			for _, mode := range modes {
				if mode == "dark" && target.Dark && len(modes) > 1 {
					continue
				}
				if target.Dark {
					mode = "dark"
				}
				frames = append(frames, shot{Surface: i + 1, Target: target.Key, Appearance: mode, File: fmt.Sprintf("%02d-%s-%s.png", i+1, target.Key, mode)})
				labels = append(labels, target.Label)
			}
		}
	}
	if len(frames) == 0 {
		return fmt.Errorf("no supported preview targets")
	}
	p, err := newPainter(now)
	if err != nil {
		return err
	}
	defer p.close()
	cols := min(4, len(frames))
	rows := (len(frames) + cols - 1) / cols
	cell := min(416, 6800/rows)
	// Cap overview memory for bulk inputs. The originals are never downsampled.
	overview := image.NewRGBA(image.Rect(0, 0, cell*cols, cell*rows))
	draw.Draw(overview, overview.Bounds(), image.NewUniform(rgb(0xe9edf1)), image.Point{}, draw.Src)
	for i := range frames {
		f := &frames[i]
		var target Target
		for _, t := range sets[f.Surface-1] {
			if t.Key == f.Target {
				target = t
				break
			}
		}
		out := p.frame(target, f.Appearance == "dark")
		f.Width, f.Height = out.Bounds().Dx(), out.Bounds().Dy()
		f.Warnings = p.warnings
		if err := save(filepath.Join(dir, f.File), out); err != nil {
			return err
		}
		x, y := i%cols*cell, i/cols*cell
		p.tile(overview, out, image.Rect(x, y, x+cell, y+cell), fmt.Sprintf("%02d  %s", f.Surface, labels[i]), f.Appearance)
	}
	if err := save(filepath.Join(dir, "overview.png"), overview); err != nil {
		return err
	}
	b, err := json.MarshalIndent(struct {
		Approximate bool   `json:"approximate"`
		Frames      []shot `json:"frames"`
	}{true, frames}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "manifest.json"), b, 0600)
}
func save(path string, img image.Image) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	err = (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(f, img)
	if e := f.Close(); err == nil {
		err = e
	}
	return err
}
func rgb(c int) color.RGBA { return color.RGBA{uint8(c >> 16), uint8(c >> 8), uint8(c), 255} }
