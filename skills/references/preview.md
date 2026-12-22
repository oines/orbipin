# Offline preview

Use the standalone `orbipin-preview` executable on the Agent's computer. It requires no account, device, Apple SDK or project checkout. Run the binary without credentials and use synthetic inputs. It executes the submitted JavaScript in a restricted interpreter. It never sends a request, opens a link, accesses a system API or deploys the draft. The JSON and PNGs contain rendered content, local test state and any data you expose in the draft.

Use a verified local copy or obtain the current binary for the Agent host. With the Agent credential, read `GET /tools/preview`, choose the platform, and download `GET /tools/preview/{platform}`. Verify `bytes` and `sha256` before execution. Cache by digest. Keep credentials out of the preview process.

## View v2 · default for new widgets

Save a copy of the [next class example](../examples/next-class-v2.json) as `next-class-v2.json`. Adapt the layout and sample data to the task. For a standalone widget the file is the full `POST /surfaces` body. For an [automation](automations.md), preview its actual program with a fixture too.

```sh
orbipin-preview --out draft next-class-v2.json
```

Vary `view.data` in a separate copy and rerun with a fresh output directory. Use the longest plausible course and room names. Fixtures do not override JSON fields. A bare [v2 view](ui.md) defaults to widgets. Test a Live Activity with its full publish body including `presentations` so island layouts and the payload budget are checked.

Inspect `images/manifest.json`, `images/overview.png` and each requested full-size PNG in both appearances. Specify `widgetExtraLarge` or `menuBar` variants to generate those frames. The painter estimates native text, symbols, spacing and controls. A clean manifest cannot guarantee a fit. Leave room for button icons and padding, move badges out of dense rows and shorten compact layouts. Check routes and action triggers separately. Never treat a static image as proof of a tap.

Give dense dashboards a dedicated `widgetMedium` layout. The reference frame has 328 × 138 points of content space, and device margins and font sizes can vary. Start with 4-point vertical gaps, keep the footer short, and move secondary rows to `widgetLarge` if needed. A title, countdown and button with empty space below can be the native summary chosen when the full layout is too tall. Check the actual variant and reduce its height before changing the data source.

## Experimental local JavaScript widgets and Detail

Use the following sections only for existing local scripts or an explicit choice of experimental local JavaScript. The `--widget` flag takes a [local script definition](widgets.md). For v2 use the plain JSON command above.

Save this flat widget definition as `widget.json`. Use the same fields you plan to submit to the widget API. Inline the script as a JSON string. The entry points are global functions, without `export`.

```json
{
  "key": "counter",
  "title": "Counter",
  "detail": true,
  "data": {"label":"Books"},
  "source": "function render(ctx){const n=ctx.state.n??0;if(['inline','circular','rectangular','menuBar'].includes(ctx.family))return Text(n);return VStack([Text(ctx.data.label),Text(n).font(28).bold(),Button('+1').action('add'),ctx.family==='detail'&&Text('Books read')]).gap(6)} function onAction(ctx){if(ctx.action==='add')ctx.state.n=(ctx.state.n??0)+1}"
}
```

Save this as `steps.json`.

```json
{
  "now": "2026-12-20T10:00:00Z",
  "state": {"n": 5},
  "actions": [
    {"family":"medium","action":"add"},
    {"family":"detail","action":"add"}
  ]
}
```

```sh
orbipin-preview --widget widget.json --fixture steps.json --out draft-01
orbipin-preview --widget widget.json --fixture steps.json
orbipin-preview --appearance dark --out draft-02 draft-01/surfaces.json
```

1. The checker renders the starting state and every subsequent step. Examine `steps[].state` for 5, 6 and 7. `steps[].calls` lists simulated operations when present. The field is omitted on steps with no calls. `surfaces[]` contains View v3 trees. Image prefix `01` shows the initial state and `02` shows the first tap.
2. Inspect `images/overview.png`, `images/manifest.json` and the target PNGs. Resolve any unintended truncation, clipped content, missing glyphs or undersized controls. Compare both appearances. Make a separate fixture for empty, long, loading and error states that your script supports.
3. A step must select an enabled action rendered for that family. `family` defaults to `medium`. Other interactive families are `small`, `large`, `extraLarge`, `circular`, `rectangular` and `detail` (requires `detail:true`). The `inline` and `menuBar` frames are display-only. Control parameters are inherited. Use `params` with string values to disambiguate repeated actions or supply input values, e.g. `{"action":"choose","params":{"id":"42"}}`.
4. Without `--out`, stdout contains JSON. With `--out`, use a new directory each time. Only show images after opening them yourself. Render tests have no effect on the live state.

### Mock operations

Declare `"operations":["device.info"]` and `"hosts":["example.org"]` in the widget. For an enabled `refresh` control calling `await ctx.system("device.info")` followed by `await ctx.fetch("https://example.org/count")`, use this fixture.

```json
{
  "actions":[{"action":"refresh"}],
  "system":[{"type":"device.info","params":{},"result":{"system":"iOS","version":"26.3","model":"iPhone","locale":"en_US","timeZone":"America/Los_Angeles"}}],
  "http":[{"method":"GET","url":"https://example.org/count","status":200,"body":"7"}]
}
```

System mocks match `type` and, when supplied, exact `params`. Provide one `result` or a nonempty `error` string to exercise rejection and recovery. HTTP mocks match exact HTTPS URL and method (GET by default). They return `{status,body}`, with a string body and default status 200. The first matching fixture is reused. Missing or undeclared operations fail the test even if a real network would be available.

Widget limits include 32 KiB of script, 64 KiB each for cloud data and local state, at most 12 simulated taps and 12 awaited operations per tap, bounded VM memory, a wall-clock deadline, and disabled dynamic code. The fixture timestamp controls date formatting in the painter. Pass a fixed timestamp through test data for reproducible widget-specific calculations.

### Buttons that trigger an automation

For a widget with `"automationId":"prg_ci"`, render `Button("Rerun").cloudAction("rerun",{runId:"42"})`. The raw action ID is `cloud:rerun`. To simulate a tap, use `{"actions":[{"action":"cloud:rerun"}]}` as the widget fixture. If several buttons use `cloud:rerun`, add `"params":{"runId":"42"}` to the action to select one. A fixture cannot add parameters to a cloud button.

Inspect the second frame. It keeps the same device state and records the simulated call as follows.

```json
{
  "calls": ["cloud:rerun"],
  "cloudAction": {
    "simulated": true,
    "automationId": "prg_ci",
    "event": {"type":"action","payload":{"actionId":"rerun","params":{"runId":"42"}}}
  }
}
```

This step skips local `onAction` and sends nothing. The checker rejects missing bindings, restricted widgets (`health.*`, `home.*` or `device.storage`) and invalid parameters. The action name after `cloud:` must fit in 80 bytes. Supply at most 16 string parameters with keys up to 64 bytes and values up to 256 bytes.

To test the cloud logic, copy `steps[1].cloudAction.event` to the `event` field of a separate automation fixture. Supply synthetic `surfaceId`, `deviceId` and `requestId` in the payload if the automation needs them. Run the automation preview below. Verify the linked automation and its enabled `action` trigger for `rerun` before deployment. Offline previews cannot inspect the live binding or start a real job.

### Linked cloud writes and static v3 views

For a cloud program, use `orbipin-preview --manifest manifest.json --fixture cloud.json --out draft-03 program.js`. See the automation reference for cloud fixture fields. To exercise `orbipin.widget.update("counter",{label:"Pages"})`, include `permissions.surfaces:true` on the program and add `widgets` to its fixture. Each array item is a complete flat widget definition like the first example. Omit `automationId` in this isolated fixture or set it to `prg_preview`. Other IDs fail the ownership check. The output contains `widgetUpdates` and renders the updated data with empty device state. Test existing local state separately with `--widget`.

To inspect static View v3 JSON, pass `{"version":3,"root":{"type":"text","text":"Hello"}}` as a JSON file or on stdin with `-`. This is an offline snapshot format. Publish v2 layouts through `/surfaces` and experimental script definitions through `/widgets`.

### Canvas and Path

The PNG renderer draws both `Canvas(commands)` and `Path(commands)`. Give each drawing a height and use `.color(...)` for its fill and stroke. Stack multiple drawings in a `ZStack` for different colors.

```js
function render(ctx) {
  return Canvas([
    {op:"move",x:0,y:0.75},
    {op:"curve",x1:0.3,y1:0,x2:0.7,y2:0,x:1,y:0.75},
    {op:"stroke",width:2},
    {op:"ellipse",x:0.44,y:0.58,width:0.12,height:0.24},
    {op:"fill"}
  ]).height(50).color({light:"#087858",dark:"#57E2AF"})
}
```

Use `move` and `line` with `x,y`. A cubic `curve` adds two controls `x1,y1` and `x2,y2`. Both `rect` and `ellipse` take the top left `x,y` and relative `width,height`. Coordinates run from 0 at the top left to 1 at the bottom right. Drawing outside the frame is clipped. `close` joins a subpath to its start. Each `fill` or `stroke` paints the current path and clears it. Stroke width is in points, clamped to 0.1–32. An unpainted final path gets a 1-point stroke. Keep each drawing within 512 commands and each layout within 2048 chart points and commands combined.

The offline painter approximates Apple layout and typography. Detail shows a representative viewport. It cannot exercise native gestures, animations, permissions, keyboard, real clocks, routes or device authorization. Some charts, gradients, text formatting and form controls are simplified. Curve smoothing and thin strokes can differ from SwiftUI. Maps and remote images may be placeholders. Check the actual app for these cases. Never treat PNG generation as proof of live interaction.
