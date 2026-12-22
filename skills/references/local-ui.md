# Experimental local JavaScript · View v3

Use [View v2](ui.md) for new widgets by default. Use the builders below only when editing a local script or when the user explicitly chooses experimental local JavaScript.

`render(ctx)` returns a single node. Plain objects and builders can be mixed. In the HTTP API the script belongs in `source`. Read the [local widget API](widgets.md) for the definition and permissions. The optional `fallback` and surfaces published by automations use [View v2](ui.md). Inspect [ui.js](../ui.js) for builder arguments.

```js
function render(ctx) {
  const word = ctx.data.words?.[ctx.state.index ?? 0]
  const heading = {type:"text", text:word?.front || "…", font:24, weight:"bold"}
  if (["inline","circular","rectangular","menuBar"].includes(ctx.family)) return heading
  return VStack([heading, Text(ctx.state.shown ? word?.back || "—" : "•••"),
    Button("Flip").action("flip")]).gap(6).skeleton(!word)
}
function onAction(ctx) {
  if (ctx.action === 'flip') ctx.state.shown = !ctx.state.shown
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
