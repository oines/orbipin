# Experimental local JavaScript widgets

Use [View v2](ui.md) and [the surface API](api.md) for new widgets by default. This reference covers existing local scripts or an explicit choice to use experimental local JavaScript. Explain that native layouts and response times can differ from offline previews. An older app’s default prompt mentioning `/api/v1/widgets` alone is not an opt-in.

See [v3 layout syntax](local-ui.md), the [counter widget](../examples/counter.json) and its [action fixture](../examples/counter-actions.json).

One widget can have different layouts on each device. The server distributes its definition and external data. The device runs the script. Desktop placement is managed by the OS. Rendering and local actions use no hosted JS quota. Cloud actions run an automation.

- `GET /widgets` lists local JavaScript widgets in `widgets`. `GET /widgets/{id}` returns a surface including `id`, `key`, `title`, `cardSymbol`, `version`, the v2 `view` fallback and `localWidget` containing the script and declarations.
- `POST /widgets` takes a **flat** JSON object. Supply a stable ASCII `key` of up to 80 bytes, `title`, and `source`. Optional fields are `symbol`, `data` (object), `hosts` (exact public HTTPS hostnames), `operations` (local capability IDs), `detail` (boolean), `automationId` and `fallback` (View v2). Default fallback is the title. Never include credentials in a script or its data.
- `PUT /widgets/{id}` is a full definition replacement. Flatten the existing `localWidget`, add `title`, `key`, `symbol` from `cardSymbol`, `fallback` from `view` and `expectedVersion` from `version`. Change only the intended fields. Omit `data` to preserve current data. On 409 refresh and merge. The key cannot change. Removing `automationId` disconnects the writer.
- `PUT /widgets/{id}/data` takes `{"data":{...}}`. It replaces only data. `DELETE /widgets/{id}` removes the widget. An existing automation remains independent.
- Cloud writer example. Create an automation with `permissions.surfaces` enabled. Set its ID as `automationId` on the widget. Its `export function run(ctx)` can call `orbipin.widget.update("github",{weeks:[],total:0})`. Pausing the automation preserves local functionality. Deleting it disconnects its local widgets. Automation-owned v2 outputs retain their previous lifecycle.

## Permissions and destinations

For HealthKit or HomeKit, put the action in the in-app detail view. Call `ctx.system` from the user's foreground tap after authorization. Store only what the display needs in `ctx.state` and show the last refresh time. A Home Screen render can display that local snapshot but cannot request fresh readings. Do not put the result in cloud `data`, the v2 fallback, or an Agent response. Editing the script or its declared access may require renewed consent.

- Use a display-only View v2 fallback. Older devices can show it before widget approval. Omit `onTap`, buttons, toggles, links and remote images from the root and all variants, including hidden children. A bundled image can use a literal `source.kind` of `asset`.
- In View v3, declare the exact host of every `Image` and `background.image` URL, including in Detail. As with `ctx.fetch`, use HTTPS on the default port or 443 without URL credentials. A `Link` opens only on a user tap. Keep personal data out of its destination.
- Widgets declaring `device.storage`, a `health.*` operation or a `home.*` operation must omit `hosts`. Their layouts cannot include links, maps, remote images or image backgrounds. They may combine `device.info`, `device.battery`, `device.network`, `device.storage` and `haptics.play` with operations from **one** of HealthKit or HomeKit when available. Other operations, including clipboard, sharing, file export, messaging and shortcuts, are unavailable in these widgets. Check the capability catalog before using optional groups. `device.storage` shows capacity in a native dialog and returns only whether it was displayed.

## Device runtime

Use a plain script up to 32 KiB. Define synchronous `function render(ctx)` returning one v3 node. `ctx.family` is small, medium, large, extraLarge, inline, circular, rectangular, menuBar or detail. Opt in to detail in the definition. Render is side-effect free. For unsupported layouts provide a compact default. Use `ctx.data` for external input and `ctx.state` for durable per-device progress, each at most 64 KiB. Source changes preserve this state. Keep keys compatible or initialize missing fields. Signing out clears this account's local widget state and leaves scheduled alarms alone.

Define `function onAction(ctx)` or `async function onAction(ctx)` for user taps. Branch on `ctx.action` and read string values from `ctx.params`. Change `ctx.state` directly. A thrown error discards uncommitted state. Earlier real device operations cannot be rolled back. Await one operation at a time, at most 12 per tap. No access to API tokens, OS objects, imports or a DOM.

```js
function render(ctx) {
  return VStack([Text(ctx.state.shown ? ctx.data.answer : ctx.data.question).font(22),
    Button("Flip").action("flip")]).gap(10)
}
function onAction(ctx) {
  if (ctx.action === "flip") ctx.state.shown = !ctx.state.shown
}
```

Use `await ctx.system("timer.start", params)` only after declaring that exact capability. Check the current catalog for parameters, OS version, required access and foreground requirements. On a first sensitive action the user reviews the widget's access in the app. The OS must also grant required permissions. Use a detail action for foreground pickers. Users own the device. Do not send private results to a third party without permission.

`await ctx.fetch("https://example.org/status", {method:"GET"})` returns `{status,body}` with a text body. Declare `example.org` in hosts. HTTPS port 443 only, no redirects, cookies or credentials. Optional methods POST, PUT, PATCH and DELETE take a string body. Headers are limited to Accept, Content-Type, If-None-Match and If-Modified-Since. Replies are limited to 256 KiB. Store a smaller summary. For secrets, automatic updates and large workloads prefer an automation.

## Local, cloud and link controls

Use a local action to mutate state. Use a cloud action when the server must run a named task with the automation's grants. The widget must set `automationId`. On that automation add `{"kind":"action","config":{"actionId":"rerun"}}` to triggers. A tap sends the action name and string parameters only. The linked automation can call `orbipin.widget.update` when it has new data. A submission receipt means queued. Check the job before reporting success. A cloud action does not also call onAction.

```js
function render(ctx) {
  return HStack([
    Button("Next").action("next"),
    Button("Run again").cloudAction("rerun", {runId:String(ctx.data.id)}),
    Link("Logs", ctx.data.logsURL)
  ])
}
function onAction(ctx) {
  if (ctx.action === "next") ctx.state.index = (ctx.state.index ?? 0) + 1
}
```

Raw cloud buttons use `actionId:"cloud:rerun"`. Use a configured name up to 80 bytes excluding the prefix, at most 16 string parameters, keys up to 64 bytes and values up to 256 bytes. The prefix is reserved. The cloud receives `ctx.event.type === "action"` and `ctx.event.payload.actionId === "rerun"`. The server verifies the widget revision, linked automation and trigger before enqueueing. Offline-only protected widgets cannot send cloud actions. Use Link for explicit user navigation with a supported web or app URL. Prefer Universal Links when a web fallback exists.
