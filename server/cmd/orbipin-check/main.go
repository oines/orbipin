// Build this command as orbipin-preview to check drafts and render offline PNGs.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/orbipin/orbipin/server/internal/core"
	"github.com/orbipin/orbipin/server/internal/model"
	"github.com/orbipin/orbipin/server/internal/preview"
	"github.com/orbipin/orbipin/server/internal/store"
)

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintf(os.Stderr, "orbipin-preview: %s\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("orbipin-preview", flag.ContinueOnError)
	flags.SetOutput(stderr)
	fixture := flags.String("fixture", "", "local JSON for now, event, state and mock HTTP responses")
	manifest := flags.String("manifest", "", "program manifest (no network beyond mock responses)")
	widget := flags.String("widget", "", "local widget JSON with render(ctx) and optional onAction(ctx)")
	var directory string
	flags.Func("out", "write a private snapshot and PNGs to a new directory", func(path string) error {
		if strings.TrimSpace(path) == "" {
			return errors.New("expected a new directory")
		}
		directory = filepath.Clean(path)
		return nil
	})
	appearance := flags.String("appearance", "both", "PNG appearance: light, dark or both")
	fontLicense := flags.Bool("font-license", false, "print the bundled font license and exit")
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: orbipin-preview [--fixture FILE] [--manifest FILE] [--out NEW_DIR [--appearance light|dark|both]] program.js|view.json|-")
		fmt.Fprintln(stderr, "       orbipin-preview --widget WIDGET.json [--fixture FILE] [--out NEW_DIR]")
		fmt.Fprintln(stderr, "Use - for stdin. Without --out, write only the surfaces JSON to stdout.")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *fontLicense {
		_, err := io.WriteString(stdout, preview.FontLicense)
		return err
	}
	if *appearance != "light" && *appearance != "dark" && *appearance != "both" {
		return errors.New("--appearance must be light, dark or both")
	}
	if (*widget == "" && flags.NArg() != 1) || (*widget != "" && (flags.NArg() != 0 || *manifest != "")) {
		flags.Usage()
		return errors.New("expected one input path")
	}
	var p core.Preview
	var wf preview.WidgetFixture
	if *fixture != "" {
		raw, err := readInput(*fixture, nil, 2<<20)
		if err != nil {
			return err
		}
		var dst any = &p
		if *widget != "" {
			dst = &wf
		}
		if err := object(raw, dst); err != nil {
			return fmt.Errorf("fixture: %w", err)
		}
	}
	if *widget != "" {
		p.Now = wf.Now
	}
	now := time.Now()
	if p.Now != "" {
		t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(p.Now))
		if err != nil {
			return errors.New("fixture.now must be an RFC 3339 timestamp")
		}
		now = t
	}
	// Use one clock for JS and all frames, retaining a fixture's time zone.
	now = now.Truncate(time.Millisecond)
	name := flags.Arg(0)
	if *widget != "" {
		name = *widget
	}
	raw, err := readInput(name, stdin, 8<<20)
	if err != nil {
		return err
	}
	var result snapshot
	ext := strings.ToLower(filepath.Ext(name))
	if *widget != "" {
		var in core.WidgetInput
		if err := object(raw, &in); err != nil {
			return fmt.Errorf("widget: %w", err)
		}
		result.Surfaces, result.Frames, err = preview.RunWidget(ctx, in, wf, now)
	} else if ext == ".json" || ((name == "-" || ext == "") && (raw[0] == '{' || raw[0] == '[')) {
		if *manifest != "" {
			return errors.New("--manifest is only for JavaScript")
		}
		result, err = checkJSON(raw, now.UnixMilli())
	} else {
		source := string(raw)
		program := model.ProgramInput{Source: &source}
		if *manifest != "" {
			data, err := readInput(*manifest, nil, 128<<10)
			if err != nil {
				return err
			}
			var spec struct {
				Name        *string               `json:"name"`
				DisplayName *string               `json:"displayName"`
				Symbol      *string               `json:"symbol"`
				Behaviors   *[]string             `json:"behaviors"`
				Actions     *map[string]string    `json:"actions"`
				SourceFile  string                `json:"sourceFile"`
				Permissions *model.Permissions    `json:"permissions"`
				Triggers    *[]model.TriggerInput `json:"triggers"`
			}
			if err := object(data, &spec); err != nil {
				return fmt.Errorf("manifest: %w", err)
			}
			program.Name, program.Permissions, program.Triggers = spec.Name, spec.Permissions, spec.Triggers
			program.DisplayName, program.Symbol = spec.DisplayName, spec.Symbol
			program.Behaviors, program.Actions = spec.Behaviors, spec.Actions
		}
		result.Surfaces, err = p.Run(ctx, program, now.UnixMilli(), stderr)
		for i, sf := range result.Surfaces {
			if sf.LocalWidget == nil {
				continue
			}
			in := core.WidgetInput{LocalWidgetDefinition: *sf.LocalWidget, Title: sf.Title, Key: *sf.Key, Fallback: sf.View}
			rendered, _, e := preview.RunWidget(ctx, in, preview.WidgetFixture{}, now)
			if e != nil {
				return fmt.Errorf("updated widget %s: %w", in.Key, e)
			}
			result.WidgetUpdates = append(result.WidgetUpdates, update{Key: in.Key, Data: in.Data})
			sf.LocalWidget = nil
			sf.View = rendered[0].View
			result.Surfaces[i] = sf
		}
		result.Notifications = p.Notifications
		result.Requests = p.Requests
	}
	if err != nil {
		return err
	}
	if len(result.Surfaces)+len(result.Notifications) == 0 {
		if directory != "" {
			return errors.New("no surfaces or notifications to render")
		}
		if len(result.Requests) == 0 {
			fmt.Fprintln(stderr, "orbipin-preview: no surfaces published")
		}
	}
	if directory == "" {
		return result.encode(stdout)
	}
	return result.writePreview(stdout, directory, now, *appearance)
}

type update struct {
	Key  string          `json:"key"`
	Data json.RawMessage `json:"data"`
}

type snapshot struct {
	Frames        []preview.WidgetFrame `json:"steps,omitempty"`
	WidgetUpdates []update              `json:"widgetUpdates,omitempty"`
	Surfaces      []model.Surface       `json:"surfaces"`
	Notifications []model.Notification  `json:"notifications,omitempty"`
	Requests      []model.RequestInput  `json:"requests,omitempty"`
}

func (s snapshot) writePreview(stdout io.Writer, directory string, now time.Time, appearance string) error {
	if err := os.Mkdir(directory, 0700); err != nil {
		return fmt.Errorf("--out requires a new directory: %w", err)
	}
	snapshot := filepath.Join(directory, "surfaces.json")
	file, err := os.OpenFile(snapshot, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if err := errors.Join(s.encode(file), file.Close()); err != nil {
		return err
	}
	if err := preview.Write(directory, s.Surfaces, now, appearance, s.Notifications...); err != nil {
		return err
	}
	_, err = fmt.Fprintf(stdout, "%s\n%s\n", snapshot, filepath.Join(directory, "images", "overview.png"))
	return err
}

func (s snapshot) encode(w io.Writer) error {
	out := json.NewEncoder(w)
	out.SetEscapeHTML(false)
	return out.Encode(s)
}

func readInput(name string, stdin io.Reader, limit int64) ([]byte, error) {
	if name != "-" {
		file, err := os.Open(name)
		if err != nil {
			return nil, err
		}
		defer file.Close()
		stdin = file
	}
	if stdin == nil {
		return nil, errors.New("use stdin only for the program or JSON document")
	}
	b, err := io.ReadAll(io.LimitReader(stdin, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("%s exceeds %d bytes", name, limit)
	}
	b = bytes.TrimSpace(bytes.TrimPrefix(b, []byte{0xef, 0xbb, 0xbf}))
	if len(b) == 0 || !utf8.Valid(b) {
		return nil, fmt.Errorf("%s must contain UTF-8 text", name)
	}
	return b, nil
}

func object(raw []byte, dst any) error {
	if len(raw) == 0 || raw[0] != '{' || !json.Valid(raw) {
		return errors.New("expected a single JSON object")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	return decoder.Decode(dst)
}

func checkJSON(raw []byte, now int64) (snapshot, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		return snapshot{}, err
	}
	var result snapshot
	var items []json.RawMessage
	switch {
	case top["surfaces"] != nil || top["notifications"] != nil:
		if metadata := top["steps"]; metadata != nil {
			if err := json.Unmarshal(metadata, &result.Frames); err != nil {
				return snapshot{}, fmt.Errorf("steps: %w", err)
			}
		}
		if metadata := top["widgetUpdates"]; metadata != nil {
			if err := json.Unmarshal(metadata, &result.WidgetUpdates); err != nil {
				return snapshot{}, fmt.Errorf("widgetUpdates: %w", err)
			}
		}
		if data := top["surfaces"]; data != nil {
			if err := json.Unmarshal(data, &items); err != nil || items == nil {
				return snapshot{}, errors.New("surfaces must be an array")
			}
		}
		if data := top["notifications"]; data != nil {
			var alerts []map[string]any
			if err := json.Unmarshal(data, &alerts); err != nil || alerts == nil || len(alerts) > 1 {
				return snapshot{}, errors.New("notifications must be an array with at most one item")
			}
			for _, input := range alerts {
				alert, err := model.ParseNotification(input)
				if err != nil {
					return snapshot{}, err
				}
				result.Notifications = append(result.Notifications, alert)
			}
		}
	case top["view"] != nil:
		items = []json.RawMessage{raw}
	default:
		title := "Preview"
		one, err := json.Marshal(model.SurfaceInput{View: raw, Title: &title})
		if err != nil {
			return snapshot{}, err
		}
		items = []json.RawMessage{one}
	}
	if len(items) > store.MaxSurfaces {
		return snapshot{}, store.ErrSurfaceLimit
	}
	result.Surfaces = make([]model.Surface, 0, len(items))
	seen := map[string]bool{}
	for i, item := range items {
		var sf model.Surface
		var err error
		if json.Unmarshal(item, &sf) == nil && preview.IsWidgetView(sf.View) {
			if sf.ID == "" {
				sf.ID = fmt.Sprintf("preview_widget_%d", i)
				sf.Status = "active"
				sf.Version = 1
				sf.CreatedAt = model.FormatMs(now)
				sf.UpdatedAt = sf.CreatedAt
				sf.Presentations = []string{"widget"}
				if sf.Title == "" {
					sf.Title = "Preview"
				}
			}
			sf.LocalWidget = nil
			_, err = preview.Targets(sf)
		} else {
			sf, err = core.PreviewSurface(item, now)
		}
		if err != nil {
			return snapshot{}, fmt.Errorf("surfaces[%d]: %w", i, err)
		}
		if seen[sf.ID] {
			return snapshot{}, fmt.Errorf("surfaces[%d]: duplicate ID", i)
		}
		seen[sf.ID] = true
		result.Surfaces = append(result.Surfaces, sf)
	}
	return result, nil
}
