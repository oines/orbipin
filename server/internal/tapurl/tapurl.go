// Package tapurl validates user-initiated open actions. Never use it to
// authorize a server request, download an image or send a credential.
package tapurl

import (
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Valid checks syntax without resolving, fetching or rewriting a destination.
// App schemes may have an empty authority (weixin://) or an opaque part
// (mailto:...). The receiving device decides whether it can open the URL.
func Valid(raw string) bool {
	if len(raw) > 4096 || !utf8.ValidString(raw) || strings.ContainsAny(raw, "\"<>^`{|}") ||
		strings.IndexFunc(raw, unicode.IsSpace) != -1 {
		return false
	}
	decoded, err := url.PathUnescape(raw)
	if err != nil || !utf8.ValidString(decoded) {
		return false
	}
	for _, r := range decoded {
		if r == '\\' || unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) {
			return false
		}
	}
	u, err := url.Parse(raw)
	if err != nil || !u.IsAbs() || len(raw) == len(u.Scheme)+1 {
		return false
	}
	if _, password := u.User.Password(); password {
		return false
	}
	switch u.Scheme {
	case "javascript", "vbscript", "data", "file", "blob", "about":
		return false
	case "orbipin":
		// Reserved for a single path segment. A slash inside an ID must be
		// encoded. Do not turn incoming OrbiPin links into redirectors.
		id, ok := strings.CutPrefix(u.EscapedPath(), "/")
		return ok && strings.EqualFold(u.Host, "surface") && u.User == nil &&
			!strings.ContainsAny(raw, "?#") && !strings.Contains(id, "/") &&
			strings.TrimSpace(strings.TrimPrefix(u.Path, "/")) != ""
	case "http", "https":
		if u.Hostname() == "" || strings.HasSuffix(u.Host, ":") {
			return false
		}
		if port := u.Port(); port != "" {
			p, err := strconv.ParseUint(port, 10, 16)
			if err != nil || p == 0 {
				return false
			}
		}
	}
	return true
}
