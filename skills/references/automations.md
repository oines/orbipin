# Automations

An automation is called a program in the API. It can run without any widget, send notifications, or publish multiple [View v2](ui.md) displays through the [cloud runtime](runtime.md). For a standalone display without server logic, use [`POST /surfaces`](api.md).

For local drafts, go straight to Local preview. For existing workspace programs, start with `GET /programs`. For automation output, find its `cardId` in `GET /surfaces` and follow `programId`. Edit that program so changes survive its next run.

Use one program for work the user wants to manage together. Before publishing a new or changed layout, preview it locally with typical and challenging inputs. Keep test data local. A request to preview or test alone does not authorize publishing or a live run.

- Create with `POST /programs`. Read `GET /programs/{id}` before editing. `PUT /programs/{id}` with the changed fields and `expectedUpdatedAt` from that read. On conflict, read again and merge. Preserve other outputs and existing keys.
- Run with `POST /programs/{id}/run` and `{"payload":{}}` when needed. This is a real run, including alerts and external writes. Match `jobId` to `data.jobId` in `GET /events?programId={id}`. Look for `program.run` with `completed`, a retry, `program.failed` or `job.skipped`.
- Pause or resume with `PATCH /programs/{id}` and `{"enabled":false,"expectedUpdatedAt":"…"}` or `true`. `DELETE /programs/{id}` permanently deletes the program and its cards.
- To retire one output, end its surface and remove its publication from the program. The app controls display locations. Hiding a card leaves its program and alerts running.

### Local preview

Reuse a verified local `orbipin-preview` when available. To install it, choose the Agent host's OS and CPU. `GET /tools/preview` lists `platforms` for `linux`, `darwin` and `windows` on `amd64` or `arm64`. Download `GET /tools/preview/{platform}` (e.g. `linux-amd64`), verify `bytes` and `sha256`, then cache the executable by digest. Windows uses `orbipin-preview.exe`.

```sh
orbipin-preview --manifest manifest.json --fixture fixture.json --out draft program.js
orbipin-preview --out layout view.json
```

Use a fresh output directory per case. The tool runs offline with mock credentials and no gVisor. Run only trusted JS. Keep credentials and private URLs out of fixtures and output. For JS, use the intended manifest with `name`, `displayName`, `symbol`, `behaviors`, `actions`, `permissions` and `triggers` as applicable. Omitting `permissions` implicitly allows mocked hosts and can hide a missing HTTP permission.

Each fixture represents one run. For example, simulate a tap on the reading counter below with seven books already counted.

```json
{"event":{"type":"action","payload":{"actionId":"finish","params":{}}},"state":{"books":7}}
```

#### Test changing values

- Exercise the program's actual input path. For JS, vary `event.payload`, initial `state` or mocked `http` responses. HTTP matches method and full URL, and `body` is a string. For static JSON, edit a copy of the bound `view.data` or literal node values directly. Fixtures do not override JSON fields.
- For variable text, compare a typical value with a long, valid one. Also try missing data, large numbers or errors when relevant. A single-line `text.text` can clip well below its 240-character limit. For oversized upstream input, verify the program produces a valid fallback.
- For example, if the program reads `JSON.parse(response.body).name`, compare `我的博客` with this mock in `long.json`. Adapt the URL and fields to the program.

```json
{"http":[{"method":"GET","url":"https://example.com/status","status":200,"body":"{\"name\":\"华南生产环境 · 个人博客与图片存储服务可用性监控\",\"status\":\"online\"}"}]}
```

```sh
orbipin-preview --manifest manifest.json --fixture long.json --out draft-long program.js
```

#### Inspect the results

- Compare `surfaces.json` with the expected values, expiry and notifications. In `images/manifest.json`, inspect each frame's optional `warnings` **even on exit 0**. Open `images/overview.png` and the relevant full-size PNGs. Check light/dark contrast, clipping, missing glyphs and placeholders.
- For Live Activities, preview the full publish body with `title`, `view` and `presentations` including `"live_activity"`. A bare View v2 JSON defaults to widgets and skips the 4096-byte Live Activity check and island previews. Inspect the Lock Screen and all three island layouts (minimal, compact left/right, expanded). Ensure long labels leave the important status, value or timer visible.
- Island frames are always dark. `islandCompactLeading` combines both sides and `islandExpandedBottom` combines the expanded regions.
- If content is lost, use a shorter label or a dedicated compact variant, preserve detail on larger layouts, then rerun the same cases. Report material warnings and what remains unverified. PNGs approximate Apple fonts, symbols and cropping. They cannot verify device delivery or interaction. If tools or image viewing are unavailable, say which checks you could perform.

#### Test behavior

- Fixtures accept `manual`, `action`, `webhook` and the device request callback types above. Preview a request-only program without `--out` and inspect `requests` in the resulting JSON. No device is contacted. An injected tap bypasses routing. Cross-check each control that runs an action against the action trigger, handler and `actions` entry. Check the resulting card after the tap. Verify URL targets against the user's request without visiting them. Do not simulate a server action for a navigation-only control.
- Use RFC 3339 `now` and read `ctx.now` in JS for reproducible timers. The fixture does not freeze `Date.now()`. Interval and cron configurations are checked, but scheduled events cannot be simulated directly.
- Runs do not share state or prior cards. For uptime alerts, seed the previous status separately for first failure, continued outage and recovery. Check that only intended transitions emit alerts. For expected silence with no card or notification, omit `--out` and inspect stdout JSON. There is nothing to render.


### Example program

Run once to publish the counter. Each tap adds a book.

```json
{
  "name": "reading",
  "displayName": "Books read",
  "symbol": "book.fill",
  "behaviors": ["Keeps a running total across your devices."],
  "actions": {"finish": "Count a finished book"},
  "permissions": {"state": true, "surfaces": true},
  "triggers": [{"kind": "action", "config": {"actionId": "finish"}}],
  "source": "export function run(ctx) { let n = orbipin.state.get('books') ?? 0; if (ctx.event.type === 'action' && ctx.event.payload.actionId === 'finish') orbipin.state.set('books', ++n); orbipin.surface.publish({key:'total', title:'Books read', cardSymbol:'book.fill', view:{version:2, root:{type:'vstack',children:[{type:'text',text:String(n),style:'largeTitle'},{type:'button',label:'+1',actionId:'finish'}]}}}); }"
}
```


## Program model

Use these optional top-level fields in the user’s language. Keep labels short and omit filler. On source changes, send updated `behaviors` and `actions` together with the code. Omitted descriptions are cleared when the source changes.

| Field | Purpose |
| --- | --- |
| `displayName` | User-facing name, up to 60 characters. Keep it recognizable when there is no active card. |
| `symbol` | SF Symbol name for the program, up to 80 ASCII characters. Each card may have its own `cardSymbol`. |
| `behaviors` | Up to 10 single lines of 160 characters each. Explain conditions and results, e.g. “Alerts me when a build fails.” |
| `actions` | Map each `actionId` to its effect. Up to 24 entries, IDs up to 80 bytes, single-line descriptions up to 120 characters. Mention external changes, e.g. “Retry failed jobs on GitHub”. |

These descriptions explain intent. Check actual behavior against code, triggers, permissions and run events. Clear text with `""`, behaviors with `[]` and actions with `{}`.

- `name`: stable unique slug matching `[a-z0-9][a-z0-9-]{1,63}`.
- `source`: ES module that exports `export function run(ctx) { ... }`. It runs synchronously with a timeout (8s), memory limit (32 MiB), and source limit (64 KB).
- `permissions`:
  - `http`: allowed hostnames for `orbipin.fetch` (`api.github.com` or `.example.com`). No schemes or wildcards; redirects are re-checked.
  - `state`: allow persistent key-value state (default `true`).
  - `surfaces`: allow publishing/updating cards (default `true`).
  - `requests`: allow a device request for user review (default `false`).
  - `notifications`: allow the program to stage a notification (default `false`).
  - `secrets` lists requested names. The user must save a value and approve this program in the OrbiPin app. Source or permission changes require fresh approval. Hosted requests cannot reach private networks. Credential injection requires a single exact HTTPS host on port 443. Authenticated requests do not follow redirects.
- `triggers`:
  - `{"kind":"interval","config":{"everySeconds":300}}`
  - `{"kind":"cron","config":{"expr":"*/10 * * * *"}}`
  - `{"kind":"webhook","config":{}}` → response includes `webhookUrl`
  - `{"kind":"action","config":{"actionId":"mark-arrived"}}`

`ctx` passed to `run`:

```json
{
  "trigger": {"kind": "interval", "id": "trg_...", "config": {"everySeconds": 300}},
  "event": {"id": "job_...", "type": "trigger", "payload": {"scheduledAtMs": 1797487800000}},
  "jobId": "job_...",
  "now": "2026-12-17T06:10:00Z"
}
```

Trigger payloads:
- action: `ctx.event.payload = {surfaceId, actionId, params, deviceId, requestId}`
- webhook: `ctx.event.payload = {body, contentType}`
- A manual run passes only the `payload` member of the JSON request to `ctx.event.payload`. Accept new configuration only on explicit manual runs.
- The interval or cron rule is in `ctx.trigger.config`. Scheduled events have `scheduledAtMs` in their payload.
- When updating permissions or triggers, include the full intended set for that field. Rebuild triggers from `kind` and `config` only. Keep webhook URLs private.

Hosted limits per account are 10 programs, up to 8 triggers per program, and 5 scheduled triggers total. Intervals start at 300 seconds. Use a webhook for timely events. Each execution supports up to 4 fetch calls. Keep state under 128 keys and 1 MiB per program. Reuse surface keys or IDs for updates because a workspace retains up to 128 surfaces including history.
