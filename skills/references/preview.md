# Offline preview

Use the standalone `orbipin-preview` executable on the Agent's computer. It requires no account, device, Apple SDK or project checkout. Run the binary without credentials and use synthetic inputs. It executes the submitted JavaScript in a restricted interpreter. It never sends a request, opens a link, accesses a system API or deploys the draft. The JSON and PNGs contain rendered content, local test state and any data you expose in the draft.

Use a verified local copy or obtain the current binary for the Agent host. With the Agent credential, read `GET /tools/preview`, choose the platform, and download `GET /tools/preview/{platform}`. Verify `bytes` and `sha256` before execution. Cache by digest. Keep credentials out of the preview process.

## Static widget

Save a copy of the [next class example](../examples/next-class-v2.json) as `next-class-v2.json`. Adapt the layout and sample data to the task. For a standalone widget the file is the full `POST /surfaces` body. For an [automation](automations.md), preview its actual program with a fixture too.

```sh
orbipin-preview --out draft next-class-v2.json
```

Vary `view.data` in a separate copy and rerun with a fresh output directory. Use the longest plausible course and room names. Fixtures do not override JSON fields. A bare [v2 view](ui.md) defaults to widgets. Test a Live Activity with its full publish body including `presentations` so island layouts and the payload budget are checked.

Inspect `images/manifest.json`, `images/overview.png` and each requested full-size PNG in both appearances. Supply `widgetExtraLarge` for that additional iPad frame. The painter estimates native text, symbols, spacing and controls. A clean manifest cannot guarantee a fit. Leave room for button icons and padding, move badges out of dense rows and shorten compact layouts. Check routes and action triggers separately. Never treat a static image as proof of a tap.

Give dense dashboards a dedicated `widgetMedium` layout. The reference frame has 328 × 138 points of content space, and device margins and font sizes can vary. Start with 4-point vertical gaps, keep the footer short, and move secondary rows to `widgetLarge` if needed. A title, countdown and button with empty space below can be the native summary chosen when the full layout is too tall. Check the actual variant and reduce its height before changing the data source.

## Local widget

Preview the exact Surface creation body. See the [local runtime](local.md), [counter](../examples/counter.json) and [sample taps](../examples/counter-actions.json).

```sh
orbipin-preview --fixture counter-actions.json --out draft-counter counter.json
```

The fixture accepts an RFC 3339 `now`, an initial `state` object and up to 12 `actions`. Each tap names an enabled `action` in the current layout. Choose `variant` when needed (default `widgetMedium`). Use `params` to distinguish repeated controls, for example `{"action":"toggle","params":{"id":"keys"}}`. The control supplies the actual arguments.

Check `surfaces.json` and its `steps` in order. The counter starts at 5, goes to 6 and 7, then resets to 0. The first image prefix is 01. Inspect each changed state and try realistic boundary values. Use an empty state to check first installation.

## Cloud automation

Use the [automation fixture guide](automations.md#local-preview) to simulate a run with an event, state and mock HTTP responses. For any saved preview, pass `surfaces.json` as the input to render the resulting layouts again without executing scripts.
