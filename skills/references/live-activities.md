## One program, different layouts

For a manual `focus-timer` program, use `displayName: "专注计时"`, `symbol: "timer"` and `behaviors: ["到时结束实时活动。"]`. Use this module as its `source` and run with `{"payload":{"minutes":25}}`. The device counts down locally. The card expires at the target time.

```js
export function run(ctx) {
  const minutes = Number(ctx.event.payload.minutes ?? 25);
  if (!Number.isInteger(minutes) || minutes < 1 || minutes > 120) {
    throw new Error("Choose a duration from 1 to 120 minutes");
  }
  const end = new Date(Date.parse(ctx.now) + minutes * 60000).toISOString();
  const icon = { type: "symbol", name: "timer", color: "brand" };
  const label = { type: "text", text: "专注中", style: "headline", weight: "semibold" };
  const time = { type: "timer", target: end, style: "title", design: "rounded" };
  const space = { type: "spacer" };
  const title = { type: "hstack", gap: 4, children: [icon, label] };
  const finish = { type: "hstack", gap: 4, children: [
    { type: "date", date: end, format: "time", style: "subheadline", color: "muted" },
    { type: "text", text: "结束", style: "subheadline", color: "muted" }
  ] };
  const countdown = { ...time, style: "largeTitle", weight: "bold" };
  const details = { type: "vstack", children: [title, finish] };
  const row = { type: "hstack", children: [title, space, time] };
  const small = { type: "vstack", children: [title, space, countdown, finish] };
  const horizontal = { type: "hstack", children: [details, space, countdown] };
  const medium = { type: "hstack", children: [
    { type: "vstack", children: [space, horizontal, space] }
  ] };
  const stack = { type: "vstack", align: "center", gap: 16, children: [
    space, { ...icon, size: "large" }, label, countdown, finish, space
  ] };
  const large = { type: "hstack", children: [space, stack, space] };
  orbipin.surface.publish({
    key: "focus", title: "专注中", cardTitle: "专注计时", cardSymbol: "timer",
    presentations: ["widget", "live_activity"], expiresAt: end,
    view: {
      version: 2, root: row,
      variants: {
        widgetSmall: small, widgetMedium: medium, widgetLarge: large, widgetExtraLarge: large,
        lockScreenCircular: { ...icon, size: "large" },
        lockScreenRectangular: { type: "vstack", gap: 4, children: [title, time] },
        lockScreenInline: { type: "hstack", children: [icon, { ...time, style: "subheadline" }] },
        lockScreen: horizontal,
        islandMinimal: icon, islandCompactLeading: icon,
        islandCompactTrailing: { ...time, style: "caption" },
        islandExpandedBottom: horizontal
      }
    }
  });
}
```

Keep each surface's `key` stable. One publication can serve both a widget and Live Activity. For different lifetimes, publish two surfaces with separate keys and a shared `cardKey`, `cardTitle` and `cardSymbol`. End only the temporary surface. Omit `cardKey` for independent cards.
