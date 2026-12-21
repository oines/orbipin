package tapurl

import (
	"strings"
	"testing"
)

func TestDeviceTapTargets(t *testing.T) {
	for _, raw := range []string{
		"weixin://", "app+foo.v1://screen?id=1", "My-App:///path?x=1#anchor", "myapp:perform",
		"http://localhost:8080/任务?room=A%203", "https://192.168.1.11:8443", "http://[::1]:65535",
		"https://user@example.org/path?a=1&b=2", "HTTP://nas.local:80/admin", "https://例子.测试/今日",
		"tel:+123", "mailto:me@example.org?subject=hello%20there", "orbipin://SURFACE/card%2Fwidget",
		"myapp:" + strings.Repeat("a", 4096-len("myapp:")),
	} {
		if !Valid(raw) {
			t.Errorf("rejected valid target %.60q", raw)
		}
	}
	for _, raw := range []string{
		"", "x:", "no-scheme", "//github.com", ":bad", "1bad:app", "ht tps://example.org",
		"https:", "https://", "http:/path", "https://:443/", "https://a:", "https://host:0", "https://host:65536",
		"javascript:alert(0)", "FiLe:///private", "data:text/plain,x", "blob:foo", "ABOUT:blank", "vbscript:run",
		"app://user:password@target", "https://host/a%", "app://abc?bad=%FF", "https://host/<script>",
		"https://bad\n.example", "http://a/%0D", "abc://?z=%5c", "https://host/\u202e", "abc://?x=%E2%80%AE",
		"orbipin://open/target", "orbipin://surface", "orbipin://surface/%20", "orbipin://surface/a/b",
		"orbipin://surface/a?exit=1", "orbipin://surface/a#fragment", "orbipin://user@surface/a",
		"app:" + strings.Repeat("子", 1500),
	} {
		if Valid(raw) {
			t.Errorf("accepted invalid target %.60q", raw)
		}
	}
}
