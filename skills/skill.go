package skills

import (
	"crypto/sha256"
	"embed"
	"fmt"
	"io/fs"
	"strings"
)

//go:embed SKILL.md
var Template string

// Revision identifies the instructions, independent of the host and caller's token.
//
//go:embed references/*.md examples/*.json ui.js widget.js
var files embed.FS

var Revision = revision()

func revision() string {
	digest := sha256.New()
	digest.Write([]byte(Template))
	_ = fs.WalkDir(files, ".", func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			data, _ := files.ReadFile(path)
			fmt.Fprintf(digest, "%s\x00%d\x00", path, len(data))
			digest.Write(data)
		}
		return err
	})
	return fmt.Sprintf("%x", digest.Sum(nil))[:16]
}

func Reference(name string) string {
	data, _ := files.ReadFile("references/" + name)
	return string(data)
}

// Only the embedded public reference tree is reachable here. Never render
// credentials into a reference or example.
func Resource(path string) ([]byte, error) { return files.ReadFile(path) }

func Render(baseURL string) string {
	return render(baseURL, "Use the agent token provided by the user as `ORBIPIN_TOKEN`.")
}

// RenderPrivate is served only after validating the individual Agent credential.
func RenderPrivate(baseURL, token string) string {
	return render(baseURL, "For this private installation, use `"+token+"` as `ORBIPIN_TOKEN`.")
}

func render(baseURL, credentials string) string {
	baseURL = strings.TrimRight(baseURL, "/")
	return strings.NewReplacer(
		"{{ORBIPIN_REVISION}}", Revision,
		"{{ORBIPIN_URL}}", baseURL,
		"{{ORBIPIN_API}}", baseURL+"/api/v1",
		"{{ORBIPIN_AUTH}}", credentials,
	).Replace(Template)
}

//go:embed ui.js
var UI string

//go:embed widget.js
var WidgetBridge string
