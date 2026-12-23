# Offline interactions

Use a local Surface when each device should keep its own progress. The definition syncs across devices. Each device maintains an independent JSON state object, initially `{}`. Signing out clears local progress.

Send `{key, title, script, data?}` to [POST /surfaces](api.md). The [counter](../examples/counter.json) is a complete request. Use a stable key, a plain JavaScript string of at most 32 KiB, and an optional JSON object with the initial configuration. Keep configuration and state within 64 KiB each. Keep secrets out of both.

```js
function render(ctx) {
  const n = ctx.state.count ?? 0
  const number = {type:"text", text:String(n), style:"largeTitle"}
  return {
    version: 2,
    root: {type:"vstack", gap:8, children:[
      number,
      {type:"button", label:"+1", actionId:"add"}
    ]},
    variants: {lockScreenInline:{type:"text", text:String(n)}}
  }
}
function onAction(ctx) {
  if (ctx.action === "add") ctx.state.count = (ctx.state.count ?? 0) + 1
}
```

- `render(ctx)` returns one complete [View document](ui.md) with a root and optional variants. It reads `ctx.data`, `ctx.state` and `ctx.now` (Unix milliseconds). Use a native timer with an ISO timestamp for a running countdown. A saved layout is a snapshot, so reading the clock does not schedule future executions.
- Build dates from `ctx.now`. Use ISO strings or UTC methods for identical output across hosts. Local date methods use UTC during preview and initial validation, and the device time zone on the device.
- `onAction(ctx)` handles every action on this widget. Branch on `ctx.action`, use string values in `ctx.params` and update or replace `ctx.state`. A toggle provides its target in `ctx.params.value` as `"true"` or `"false"`. The device validates the resulting view before committing the new state. Keep state keys compatible across edits.
- Both functions run synchronously. Use only plain JSON values and finite numbers. Use bundled assets for images and a URL link for explicit user navigation. For API access, periodic updates or shared state, use a [cloud automation](automations.md). For an approved device operation use a [device request](requests.md).
- Preview from the same request body and exercise taps with a [fixture](preview.md). Check the initial view with empty state and a representative saved state.
