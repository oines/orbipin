### Notifications

For ordinary OrbiPin notifications, set `permissions.notifications` to `true`, describe the condition in `behaviors` and call `orbipin.notify` when it happens. iOS requires notification permission. A notification-only program needs no card.

```js
export function run(ctx) {
  const event = ctx.event.payload;
  if (event.failed && event.buildId) {
    orbipin.notify({
      key: "failure-" + event.buildId,
      title: "构建失败",
      body: "第 " + event.buildId + " 次构建未通过测试。点按查看日志。",
      onTap: { url: "https://github.com/oines/orbipin/actions/runs/" + encodeURIComponent(String(event.buildId)) }
    });
  }
}
```

Omit `onTap` for a regular notification. Otherwise choose one target, just as for cards, buttons and links.

- `onTap: {url}` opens the requested website, local dashboard, installed app or OrbiPin card. Use the actual destination, never include credentials or private tokens. URLs travel in the push. The complete APNs payload must fit in 4096 bytes.
- `onTap: {actionId, params?}` runs the owning program on a deliberate tap, including for notification-only programs. Declare exactly one enabled matching action trigger and document what it does in `actions`. Make the tap's effect clear in the alert text. The device receives a notification reference. The server checks the receiving device, program and version and accepts the action at most once across devices within 24 hours of creation. Handle the action event before checking alert conditions so tapping never sends the same alert again.

For example, declare an `ack` action trigger and state permission for this notification. The action payload has `notificationId` instead of `surfaceId`.

```js
export function run(ctx) {
  const event = ctx.event;
  if (event.type === "action") {
    if (event.payload.actionId === "ack") {
      orbipin.state.set("lastAcknowledged", event.payload.params.runId);
    }
    return;
  }
  const runId = String(event.payload.buildId || "");
  if (!runId || !event.payload.failed) return;
  orbipin.notify({
    key: "failed-" + runId,
    title: "构建失败",
    body: "点按确认已知晓",
    onTap: {actionId: "ack", params: {runId}}
  });
}
```

Use a stable event key. The same program and key are deduplicated for 24 hours. Choose a new key for the next occurrence. For a repeating check, also remember the last observed status so an unchanged condition stays quiet. One alert per run, up to 10 per account per rolling hour. Required fields are nonblank single lines, up to 120 characters for `key`, 60 for `title`, and 200 for `body`. Delivery is queued only after the run succeeds, for registered devices in this account. Pending alerts expire after five minutes. Inspect `delivery` events for `data.kind = notification`. Apple may defer or suppress delivery.
