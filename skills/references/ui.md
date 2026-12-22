# Local widgets · View v3

`render(ctx)` returns a single node. Plain objects and builders can be mixed. In the HTTP API the script belongs in `source`. The `fallback` property and automation-owned surfaces use the v2 format below. Inspect the installed `/ui.js` for all builder arguments.

```js
function render(ctx) {
  const word = ctx.data.words?.[ctx.state.index ?? 0]
  const heading = {type:"text", text:word?.front || "…", font:24, weight:"bold"}
  if (["inline","circular","rectangular","menuBar"].includes(ctx.family)) return heading
  return VStack([heading, Text(ctx.state.shown ? word?.back || "—" : "•••"),
    Button("Flip").action("flip")]).gap(6).skeleton(!word)
}
```

| Purpose | Builders |
| --- | --- |
| Layout | HStack, VStack, ZStack, Group, Wrap, Grid, Spacer, Divider. Pass an array. Add `.columns(n)` on a grid. ScrollView with a height, List, Form and Section use stacked content in widgets. The detail page scrolls. |
| Content | Text, Markdown, RichText (inline Markdown with links removed), Badge, SFSymbol, Shape, Image, DateText, Timer. Use ISO dates with time zones. Remote image URLs must use declared HTTPS hosts. Include a visible fallback while waiting for initial access. |
| Controls | Button, Toggle and Link. Use `.action(id,params)` on controls or `.onTap(id,params)` on content. A button can wrap a layout. Named action parameters are strings. Inline and menu bar presentations need a compact label. |
| Detail | Menu, Stepper, TextField, TextEditor, SecureField, NumberField, Picker, SegmentedControl, DatePicker, Calendar, Slider, ColorPicker, ImagePicker, MapView. Use `.action("name")` and handle `ctx.params.value`. Photo access requires a declared system operation in onAction. Do not use form fields to collect account credentials. Set map latitude and longitude with `.set({latitude,longitude})`. |
| Feedback | Loading, Skeleton, inline Toast and Alert labels. `.skeleton(true,{effect:"shimmer"})` shimmers only in the app detail view when motion is allowed. Disable unavailable actions. |
| Data | Progress, Gauge and Ring take 0–1. Line, Bar, Area, Pie and Heatmap take a flat array of numbers. Heatmap is row-major. Use `.columns(14).gap(3).height(96)`. |
| Drawing | Canvas and Path accept at most 512 sequential commands such as `[{op:"move",x:0,y:1},{op:"line",x:1,y:0},{op:"stroke",width:2}]`. Coordinates are relative to the drawing bounds. Other ops include curve (x1,y1,x2,y2), rect, ellipse, close and fill. |

Raw types are lowercase, e.g. `{type:"vstack",children:[{type:"text",text:"Hello"}],gap:4}`. `SFSymbol` maps to `symbol` and `MapView` to `map`. Raw actions use `actionId` and `params`. Use stable sibling IDs with `.id(id)`. Keep each layout under 768 nodes / 128 KiB (detail 1536 / 256 KiB), 20 levels deep and 2048 chart points or commands in total. Prefer Heatmap over hundreds of individual squares.

Set dimensions, min/max dimensions, fill, aspectRatio, gap, alignment, layoutPriority and padding in points. Use `.padding({top:4,leading:8,bottom:4,trailing:8})`. Text supports font size, weight, design, lineLimit, lineSpacing, tracking and head/middle/tail truncation. Colors can be semantic, HEX or `{light,dark}`. Background accepts a color, `{colors:[...]}`, `{image:url}` or `"material"`. Use cornerRadius, clip, circle mask, border, shadow, opacity, scale, rotation and offset. Use accessibilityLabel and accessibilityValue when visual meaning is unclear.

Use `.contentTransition("numeric")` or opacity, `.transition("slide")`, scale or opacity, and `.animation("spring")`. Use `.swipe({left:"previous",right:"next"})` in detail only. WidgetKit controls when changes are displayed. An offline PNG cannot prove animation, hit-testing, system permission or live data behavior.

---

# Existing cloud outputs and Live Activities

## View document (`version: 2`)

```json
{
  "version": 2,
  "data": {"count":"8", "progress":0.4},
  "root": {"type":"text","text":{"$ref":"count"},"style":"title"},
  "variants": {"lockScreenCircular":{"type":"gauge","value":{"$ref":"progress"}}}
}
```

- Optional document-level `onTap` sets the background destination or action for a card, widget or Live Activity. Keep it alongside `root`. Individual links and server actions keep their own behavior.
- `root` (required) is the fallback layout. `variants` is optional; define each surface independently.
- `data` (optional): up to 32 keys matching `^[a-zA-Z_][a-zA-Z0-9_]{0,31}$`. Values may be a string (≤512 chars), finite number (±1e9), boolean, or number array (≤60 items).

### Data binding

Any bindable value/style field accepts `{"$ref": "dataKey"}` instead of a literal. The server validates and both clients resolve it before rendering (no expressions or code).

```json
{ "type": "progress", "value": { "$ref": "progress" }, "color": { "$ref": "tone" } }
```

- Bindable: `text`, style/weight/design/color, `symbol.name/size/weight`, image `source.url`/`source.name`/`alt`, shape `color`/`opacity`, `timer.target/direction/style/weight/design/color`, `date.date/format/style/weight/design/color`, `progress.value/color`, `gauge.value/style/color`, `sparkline.values/style/color`, `badge.text/tone`, `button.label/actionId/url/style/symbol/disabled`, `toggle.label/isOn/actionId/symbol`, `onTap.url`, `link.label/url/actionId/symbol/style`, and `params` values.
- Not bindable (structural): `type`, `children`, `gap`, `align`, `columns`, `minLength`, `maxLines`, `frame`, `padding`, `image.fit`, `image.cornerRadius`, `shape.kind`, `shape.cornerRadius`.
- A `$ref` must exist in `data`; the resolved value must satisfy the field's type, enum, length and range constraints.

### Conditional display

Any **non-root** node may include `when`; when false the node is removed before layout (gaps close automatically).

```json
{"type": "badge", "text": "已到", "tone": "success", "when": {"ref": "arrived", "op": "eq", "value": true}}
{"type": "text", "text": "标题", "when": {"all": [{"ref": "count", "op": "gte", "value": 3}, {"not": {"ref": "hidden"}}]}}
```

- Leaf: `{"ref": key, "op": "truthy" | "exists" | "eq" | "ne" | "gt" | "gte" | "lt" | "lte", "value": primitive}`. `op` defaults to `truthy`; `eq/ne` take a string/number/boolean and require matching type; numeric ops require a number on both sides.
- Missing keys make `truthy`, `exists`, and all comparisons false.
- `truthy`: true boolean, non-zero number, non-empty string/array.
- Groups: `{"all": [...]}`, `{"any": [...]}` (1–8 items), `{"not": {...}}`; depth ≤4, at most 16 leaf conditions per `when`.
- `when` is rejected on the document `root` and on variant roots. To omit a variant, leave it undefined.

### Common attributes (all nodes)

| field | description |
| --- | --- |
| `when` | Conditional display (non-root nodes). |
| `frame` | Size constraints in points: `width`/`height` = integer `8..400` or `"fill"`; `minWidth`/`maxWidth`/`minHeight`/`maxHeight` = integer `0..400`. Numeric `width`/`height` cannot combine with same-axis min/max; `"fill"` may combine with min/max (`max ≥ min`). `image` and `shape` **require** both `width` and `height`. |
| `padding` | Inner padding token: `0`, `4`, `8`, `12`, `16`, `20`, `24`. Padding is applied inside `frame` (frame is the outer size). |

### Styles and enums

- `color`: `text` (default), `muted`, `brand`, `accent`, `success`, `warning`, `danger`.
- `style` (font scale for `text`, `timer`, `date`): `largeTitle`, `title`, `headline`, `subheadline`, `body` (default), `callout`, `footnote`, `caption`, `code`.
- `weight`: `regular`, `medium`, `semibold`, `bold` (omit to use the text style's native weight).
- `design`: `default`, `rounded`, `serif`, `monospaced` (`code` style defaults to monospaced).
- `align` (text, grid cells): `leading`, `center`, `trailing`.
- `hstack.align`: `top`, `center` (default), `bottom`.
- `vstack.align`: `leading` (default), `center`, `trailing`.
- `zstack.align`: `topLeading`, `top`, `topTrailing`, `leading`, `center` (default), `trailing`, `bottomLeading`, `bottom`, `bottomTrailing`.
- `gap`: `0`, `4`, `8`, `12`, `16`, `20`, `24` (default `8`; `zstack` has no `gap`).
- `tone`: `neutral` (default), `brand`, `success`, `warning`, `danger`.
- `symbol.size`: `small`, `medium` (default), `large`.
- `button.style`: `primary`, `secondary` (default), `plain`.
- `gauge.style`: `circular` (default), `linear`.
- `image.fit`: `fit` (default), `fill`; `image.cornerRadius`: `none` (default), `small`, `medium`, `large`, `full`.
- `shape.kind`: `rectangle`, `roundedRectangle`, `circle`, `capsule`; `shape.cornerRadius`: `small`, `medium`, `large` (default `medium`, for `roundedRectangle`).
- `timer.direction`: `down` (default), `up`.
- `date.format`: `time` (default), `date`, `relative`, `offset`.

### Primitives

**Layout**

| type | fields | notes |
| --- | --- | --- |
| `hstack` | `children` (required, ≤24), `gap` (default 8), `align` (default `center`) | Horizontal stack. |
| `vstack` | `children` (required, ≤24), `gap` (default 8), `align` (default `leading`) | Vertical stack. |
| `zstack` | `children` (required, ≤24), `align` (default `center`) | Overlay; combine with `shape` for backgrounds. |
| `grid` | `children` (required, ≤24), `columns` (1–4, default 2), `gap` (default 8), `align` (default `leading`) | Equal-width cells, row-major. |
| `spacer` | `minLength` (0–200, default 0) | Flexible gap; expands along the stack's main axis. |
| `divider` | — | Native separator. |

**Content**

| type | fields |
| --- | --- |
| `text` | `text` (required, 1–240 chars), `style`, `weight`, `design`, `color`, `align`, `maxLines` (1–4). |
| `symbol` | `name` (required SF Symbol, ≤80), `size`, `weight`, `color`. |
| `image` | `source` (required) + `frame` with `width` and `height` (required). `source`: `{"kind":"url","url":"https://…"}` or `{"kind":"asset","name":"asset-name"}`. Also `fit`, `cornerRadius`, `alt` (accessibility label, ≤80). URL image domains are not allowlisted for rendering; they are downloaded by widgets / app previews only. |
| `shape` | `frame` with `width` and `height` (required), `kind`, `color` (default `muted`), `opacity` (0.05–1, default 1), `cornerRadius`. |
| `badge` | `text` (required, 1–40 chars), `tone` (default `neutral`). |

**Data**

| type | fields |
| --- | --- |
| `timer` | `target` (required RFC 3339), `direction` (default `down`), `style`, `weight`, `design`, `color`. Uses native system timer text; never tick it from a program. |
| `date` | `date` (required RFC 3339), `format` (default `time`), `style`, `weight`, `design`, `color`. Native system date styles; `relative`/`offset` update automatically. |
| `progress` | `value` (required 0–1), `color` (default `brand`). Linear progress. |
| `gauge` | `value` (required 0–1), `style` (default `circular`), `color` (default `brand`). |
| `sparkline` | `values` (required 1–60 numbers, each ±1e9), `style` (`line` default or `bar`), `color` (default `brand`). Set `frame.height`; default height is 24pt. A single value draws a centered line / half-height bar. |

**Interaction**

| type | fields |
| --- | --- |
| `button` | Required `label` (1–40) and one tap target (see below). Optional `style`, `symbol`. For program actions only, `disabled` defaults to false and `params` accepts ≤16 string values of ≤256 characters each. |
| `toggle` | `label` (required), `isOn` (required bool), `actionId` (required), `params`, `symbol`. Boolean state only; system switches optimistically, confirm via a new publish. |
| `link` | `label` (required, 1–40), one tap target, optional `symbol` and `style` (`primary`, `secondary`, `plain`). Omit the style for a standard link. |

### Variants and fallback

| variant | surface | when omitted |
| --- | --- | --- |
| `widgetSmall` / `widgetMedium` / `widgetLarge` / `widgetExtraLarge` | WidgetKit system widgets (`systemSmall`…`systemExtraLarge`; Extra Large is iPad/Mac/Vision Pro only, not iPhone) | `root` |
| `lockScreenCircular` / `lockScreenRectangular` / `lockScreenInline` | Lock Screen accessory widgets (`accessoryCircular` / `Rectangular` / `Inline`) | `root` |
| `lockScreen` | Live Activity Lock Screen / banner (iPhone, iPad, StandBy, non-island banner) | `root` |
| `islandMinimal` | Dynamic Island minimal (multiple activities, StandBy top) | `root` |
| `islandCompactLeading` / `islandCompactTrailing` | Dynamic Island compact leading/trailing; trailing may be omitted | Leading → `islandMinimal` → `root`; trailing has no fallback |
| `islandExpandedLeading` / `islandExpandedTrailing` / `islandExpandedCenter` / `islandExpandedBottom` | Dynamic Island expanded regions | If none of the four are defined, `lockScreen` (else `root`) is placed in `Bottom`; if only some are defined the rest stay empty |
| `menuBar` | macOS app menu bar item (`MenuBarExtra`; WidgetKit has no menuBar family) | `root` |

### Surface capabilities and graceful degradation

| surface | button / toggle | link | remote image URL | constraints |
| --- | --- | --- | --- | --- |
| system widgets (`widget*`) | Supported (iOS 17+, `AppIntent`; locked device requires unlock) | Supported from `systemSmall` up | Supported (prefetched by widget timeline and cached; placeholder on failure) | Only WidgetKit-supported SwiftUI views; no scrolling lists or text input |
| `lockScreenCircular` / `lockScreenRectangular` | Supported (iPhone/iPad) | `Rectangular` only; `Circular` degrades to plain text | Supported (prefetch cache; vibrant monochrome on Lock Screen) | Very small; single-line text enforced (`Circular`); circular clipping |
| `lockScreenInline` | Not supported → static summary | Not supported → static summary | Not supported | Single line: first text/timer/date + SF Symbol flattened into system `Label`/`Text` |
| `lockScreen` (Live Activity) | Supported (`LiveActivityIntent`, runs in app process; locked device requires unlock) | Supported | No network: cached image or placeholder | Content taller than ~160pt may be truncated by the system; no network; active up to 8h, stays on Lock Screen up to 4h after ending |
| `islandMinimal` / compact leading & trailing | Not supported → static controls | Not supported → plain text | Cached image or placeholder only | Must fit narrow/limited width (e.g., 28pt circle in landscape); single-line truncation; a whole-activity tap follows the document target if set |
| expanded Dynamic Island regions | Supported (iOS 17+) | Supported | Cached image or placeholder only | No custom background color; expansion animations ≤2s |
| `menuBar` | The drop-down offers visible buttons, toggles and the card action | In the drop-down, whole-card target and visible links from `variants.menuBar` or `root` | Placeholder (no network) | Single-line status item |

Degradation rules (automatic, never an error):

- Unsupported interaction: `button` renders as a non-interactive styled label (preserving `disabled` opacity), `toggle` as a static switch, `link` as muted plain text.
- Unsupported remote images: `image` with `kind: url` renders a neutral placeholder sized by its required frame; missing assets use the same placeholder.
- Compact surfaces (`island*Compact*`, `islandMinimal`, `menuBar`, `lockScreenInline`, `lockScreenCircular`): `text` without `maxLines` truncates to one line; `lockScreenInline` flattens to a single-line summary.
- Missing variants use the fallback table above. Missing expanded Dynamic Island regions are omitted.
- A Live Activity's `content-state` only carries `root`, `data`, `onTap`, `lockScreen` and the seven `island*` variants. Widget, lock screen widget and menu bar variants are stripped and excluded from the 4 KB budget.

Limits and validation:

- Serialized view ≤32 KB; ≤256 nodes; depth ≤12; ≤24 children per container; ≤16 `params`.
- Surfaces with `presentations` containing `live_activity`: server measures APNs `content-state` + `attributes` (including filtered `root`, `data`, `onTap`, Lock Screen and island variants). Over 4096 bytes returns `view_too_large_for_live_activity`. Apple limits a Live Activity to 8 hours active + up to 4 hours on the Lock Screen.
- Unknown `type`/fields, out-of-range enums, missing or type-mismatched bindings, invalid condition types, invalid frames, or missing `image`/`shape` frames return `invalid_view`.
- Interactions carry either a URL or a server action ID and optional string parameters. Clients execute no downloaded scripts.

### Open a URL on tap

For a button or text link, choose **exactly one** target. Use `onTap: {url}` to open a website or an installed app, or `onTap: {actionId, params?}` to run an action in the owning program. Flat `url` or `actionId` with optional `params` also work. Do not mix flat targets with `onTap`. Only actions can have `disabled` and `params`. A `toggle` always uses a flat `actionId`. Use the same `onTap` shape on the view or the notification itself. Omit it to keep the default behavior.

For a failed build use the actual run URL. Show a separate retry control only if the program has a matching trigger, handles retries, and the user requested them.

```js
const url = "https://github.com/oines/orbipin/actions/runs/" + encodeURIComponent(String(runId));
orbipin.notify({key: "failed-" + runId, title: "构建失败", body: "点按查看本次构建", onTap: {url}});
orbipin.surface.publish({
  key: "ci", title: "构建失败",
  view: {version: 2, onTap: {url}, root: {type: "vstack", children: [
    {type: "button", label: "查看详情", style: "primary", onTap: {url}},
    {type: "link", label: "重试构建", onTap: {actionId: "retry", params: {runId: String(runId)}}}
  ]}}
});
```

Use only trusted destinations. Opening a URL does not trigger the program or require any `permissions.http` entry. Use HTTP(S) for websites or the documented scheme of an installed app. The API returns a URL target as `link` and a program action as `button`. A URL button defaults to `secondary`, an action link to `plain`. Older builds can ignore notification and background destinations or render a URL button as an ordinary link. Include an explicit, visible HTTPS link when supporting these builds.

```json
{
  "version": 2,
  "data": {"details": "http://nas.local:8080/jobs/42"},
  "onTap": {"url": {"$ref": "details"}},
  "root": {"type": "link", "label": "打开日历", "style": "primary", "url": "calshow://"}
}
```

The whole-card target applies to background taps. Use a visible control as well for important actions. Inline Lock Screen and compact or minimal Dynamic Island presentations cannot execute a Button intent directly. Use an expanded presentation for those actions. Small and rectangular Lock Screen widgets have one URL target. Set `view.onTap` explicitly or use a single `link` there. Confirm the handoff on a device where the destination app is installed. The local preview preserves targets without opening them.

Use an absolute URL up to 4096 UTF-8 bytes. Web URLs may use HTTP or HTTPS, including local hosts and explicit ports. Installed apps can handle custom schemes such as `weixin://`, `myapp://detail/42`, `mailto:` or `tel:` with a valid target. OrbiPin reserves `orbipin://surface/<encoded-id>` for its own cards. Encode spaces as `%20`. Avoid passwords, tokens, control characters, raw whitespace and backslashes. File, script and inline data URLs are rejected. These rules apply only to user taps. Images and script network requests keep their existing restrictions.

### Refresh a widget

For a user-requested refresh button use `{type: "button", label: "刷新", symbol: "arrow.clockwise", actionId: "refresh"}`. Declare `{"kind":"action","config":{"actionId":"refresh"}}` in `triggers` and add `"refresh":"重新获取最新数据并更新此卡片"` to `actions`. Run the same read-only fetch and publish code on the initial manual run, scheduled runs and refresh taps. Reuse the original surface `key` and `cardKey`. Keep the button on the refreshed card. A tap enqueues work. WidgetKit controls repaint timing. Do not promise an immediate screen update.

### Interactive actions

Use the same `actionId` (1–80 UTF-8 bytes, nonblank) for the control, its action trigger and the `actions` description. Card actions record `action.received` and run the owning program with `ctx.event.payload`. Republish to confirm the new state. A standalone card only records the event. A URL target opens on the device.


## Card design

- Lead with the most useful value. Add a caption only if it changes a decision, such as a location or a failure reason.
- Choose an SF Symbol for `cardSymbol`. Use HTTPS artwork with explicit dimensions and alt text, or a named asset already shipped in the app.
- Use `timer` and `date` for local updates. Use real measurements for charts, progress and status badges.
- Compose each size separately. Keep minimal and compact layouts to a symbol and a short value. Give a Live Activity its own Lock Screen and expanded island layouts.
