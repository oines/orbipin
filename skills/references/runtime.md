# Cloud automation runtime (`orbipin`)

Publish [View v2](ui.md) with `orbipin.surface.publish`. Use a stable key per output. The same automation can publish multiple widgets or run without a display.

```js
const res = orbipin.fetch("https://api.github.com/repos/OWNER/REPO/releases", {
  headers: { "User-Agent": "orbipin", "Accept": "application/vnd.github+json" }
}); // -> {status, headers, body} ; body is a string

const prev = orbipin.state.get("cursor"); // any | null
orbipin.state.set("cursor", { id: 42 });
orbipin.state.delete("cursor");
const all = orbipin.state.list("prefix:"); // -> { [key]: value }

const sf = orbipin.surface.publish({
  key: "release-status",              // same key upserts
  title: "Release v1.4.0",
  presentations: ["widget", "live_activity"], // default ["widget"]
  // Optional expiresAt must be a future RFC 3339 timestamp.
  view: {version:2, root:{type:"text", text:"Release v1.4.0"}}
});
orbipin.surface.update(sf.id, { view: nextView });
orbipin.surface.end(sf.id, { view: finalView }); // optional final view
orbipin.surface.get(sf.id);
orbipin.surface.list();

// Use a name declared in permissions.secrets and approved for this program.
// The host adds Authorization: Bearer … or X-API-Key (type: "apiKey").
orbipin.fetch("https://api.github.com/user", {
  credential: { name: "GITHUB_TOKEN", type: "bearer" }
});
orbipin.log("message", { any: "json" });
```

JS can read its staged state and views. They commit together on success. An exception discards both, while diagnostic logs remain. A failed job can retry up to three attempts in total. Once an external write may have been sent, automatic retry stops. Verify the upstream outcome before retrying manually.

## Update data for an experimental local JavaScript widget

Only for an existing or explicitly chosen [experimental local widget](widgets.md), link the automation ID in its definition. Give the automation surface write permission. Then use `orbipin.widget.update("words", {words: items})` inside the exported run function. The argument must be an object. The return value contains just the widget id and version. The write participates in the same commit as state. It cannot replace the user's widget code, read interaction state or change the widget's capabilities. For fixture-based testing, include the matching widget in the offline preview fixture.
