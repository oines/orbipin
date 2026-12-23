package api_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/orbipin/orbipin/server/internal/api"
)

func TestPublicInformationPages(t *testing.T) {
	// These pages must work without a session, database, Apple or sandbox.
	app := api.NewHosted(nil, nil, nil, nil, nil, "https://orbipin.oines.dev")
	for _, tc := range []struct{ path, accept, lang, title, link, term string }{
		{"/privacy", "", "en", "Privacy Policy", "/support?lang=en", "Delete Account"},
		{"/privacy", "zh-Hans-CN,en;q=0.9", "zh-Hans", "隐私政策", "/support?lang=zh", "删除账号"},
		{"/privacy?lang=zh", "en-US", "zh-Hans", "隐私政策", "/support?lang=zh", "删除账号"},
		{"/support", "zh;q=0.1,en-US;q=0.8", "en", "Support", "/privacy?lang=en", "GitHub Issues"},
		{"/support", "fr,zh-TW;q=0.5", "zh-Hans", "使用帮助", "/privacy?lang=zh", "GitHub Issues"},
		{"/support?lang=en", "zh", "en", "Support", "/privacy?lang=en", "GitHub Issues"},
		{"/support?lang=%3Cscript%3E", "zh;q=0,en", "en", "Support", "/privacy?lang=en", "GitHub Issues"},
	} {
		t.Run(tc.title+"/"+tc.accept, func(t *testing.T) {
			r := httptest.NewRequest("GET", tc.path, nil)
			r.Host = "untrusted.example"
			r.Header.Set("Authorization", "Bearer private-value")
			r.Header.Set("Accept-Language", tc.accept)
			w := httptest.NewRecorder()
			app.ServeHTTP(w, r)
			h := w.Header()
			if w.Code != http.StatusOK || h.Get("Content-Language") != tc.lang || h.Get("Content-Type") != "text/html; charset=utf-8" || h.Get("Content-Length") != strconv.Itoa(w.Body.Len()) {
				t.Fatalf("unexpected page headers %d %v", w.Code, h)
			}
			if h.Get("Vary") != "Accept-Language" || h.Get("Referrer-Policy") != "no-referrer" || h.Get("Set-Cookie") != "" || h.Get("Cache-Control") != "private, no-store, no-transform" {
				t.Fatal("missing page privacy headers")
			}
			const policy = "default-src 'none'; script-src 'self'; style-src 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'"
			if got := h.Get("Content-Security-Policy"); got != policy {
				t.Errorf("unexpected policy %q", got)
			}
			body := w.Body.String()
			const contact = `<!--email_off--><a href="mailto:lky02@icloud.com">lky02@icloud.com</a><!--/email_off-->`
			if n := strings.Count(body, contact); n == 0 || strings.Count(body, "lky02@icloud.com") != 2*n {
				t.Error("each contact link must be readable and exempt from email rewriting")
			}
			for _, want := range []string{"<h1>" + tc.title + "</h1>", tc.link, tc.term, `lang="` + tc.lang + `"`, "TestFlight", "prefers-color-scheme:dark", "width=device-width"} {
				if !strings.Contains(body, want) {
					t.Errorf("missing %q", want)
				}
			}
			if tc.path == "/privacy" && !strings.Contains(body, "Akamai Cloud") {
				t.Error("missing hosting disclosure")
			}
			// Both public pages explain when a one-time disclosure happens.
			requestTerms := []string{"Share precise location once", "iOS 26", "iPhone"}
			if tc.lang == "zh-Hans" {
				requestTerms[0] = "分享一次精准位置"
			}
			if strings.HasPrefix(tc.path, "/privacy") {
				requestTerms = append(requestTerms, `id="requests"`, "24", "AI", `id="widgets"`, "JavaScript", "APNs",
					"Cloudflare Tunnel")
				if tc.lang == "zh-Hans" {
					requestTerms = append(requestTerms, "在通知中批准简单请求", "地图快照", "不能发起网络请求或访问系统服务", "不会自动同步", "加密存储", "离线试用四个", "不会创建或绑定自动化")
				} else {
					requestTerms = append(requestTerms, "Approve simple requests in notifications", "map snapshot", "without network requests or access to device services", "does not automatically sync", "encrypts request inputs", "try all four examples offline", "without creating or linking an automation")
				}
			} else {
				requestTerms = append(requestTerms, "#requests", "#widgets")
			}
			for _, term := range requestTerms {
				if !strings.Contains(body, term) {
					t.Errorf("missing device request disclosure %q", term)
				}
			}
			if strings.HasPrefix(tc.path, "/support") {
				entryPoints := []string{"Try Examples First", "Example Widgets", "Word Cards", "Connect My Agent", "Allow and Create Prompt", "Create with an Agent", "Copy Prompt", "Settings → Agents", "How to Add to Your Home Screen", "Copy Editing Prompt for Agent", "Settings → Permissions", "When to run", "Run history", "Copy webhook URL", "Delete Automation"}
				if tc.lang == "zh-Hans" {
					entryPoints = []string{"先试玩示例", "示例小组件", "今日单词", "接入我的 Agent", "允许并生成指令", "让 Agent 创建", "复制指令", "设置 → Agent", "如何添加到主屏幕", "复制给 Agent 的修改指令", "设置 → 权限", "运行条件", "运行记录", "复制 Webhook 地址", "删除自动化"}
					entryPoints = append(entryPoints, "专注计时", "计数器", "出门清单", "离线试用", "离线使用", "不会创建或绑定自动化", "不会响铃，也不会启动实时活动", "不会覆盖原有自动化和数据")
				} else {
					entryPoints = append(entryPoints, "Focus Timer", "Counter", "Before You Leave", "Try all four widgets offline", "each example works offline", "without creating or linking an automation", "does not ring or start a Live Activity", "leaves those automations and their data intact")
				}
				for _, text := range entryPoints {
					if !strings.Contains(body, text) {
						t.Errorf("missing support instructions for %q", text)
					}
				}
			}
			for _, forbidden := range []string{"data-cfemail", "Settings → Automations", "Removed cards", "已移除卡片", "设置 → 自动化", "scripts and their versions", "脚本及历史版本", "Example Programs", "示例程序", "Copy Creation Prompt", "复制创建指令", "<form", "<iframe", "private-value", "untrusted.example", "@import", "ZgotmplZ"} {
				if strings.Contains(body, forbidden) {
					t.Errorf("unexpected %q", forbidden)
				}
			}
		})
	}
}
func TestPublicPagesAreReadOnly(t *testing.T) {
	server := httptest.NewServer(api.NewHosted(nil, nil, nil, nil, nil, ""))
	defer server.Close()
	for _, path := range []string{"/privacy", "/support"} {
		resp, err := server.Client().Head(server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != 200 || resp.ContentLength < 1 || len(body) != 0 {
			t.Fatalf("invalid HEAD %s", path)
		}
		for _, method := range []string{"POST", "DELETE"} {
			req, _ := http.NewRequest(method, server.URL+path, nil)
			resp, err := server.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != 405 {
				t.Errorf("%s %s = %d", method, path, resp.StatusCode)
			}
		}
	}
}
