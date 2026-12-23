---
name: orbipin
description: Create and edit OrbiPin widgets, run automations and send device requests. Preview layouts, build offline counters and flashcards, connect APIs, schedule updates, send notifications, and request calendar, reminder, alarm, timer or location actions.
---

# OrbiPin

Server URL: {{ORBIPIN_URL}}
API base: {{ORBIPIN_API}}
Skill revision: {{ORBIPIN_REVISION}}

{{ORBIPIN_AUTH}} Append API paths below to that base. Send JSON with `Authorization: Bearer <ORBIPIN_TOKEN>` only to this base, without redirects. Read public references without authentication. Keep credentials, private links and user data out of examples, logs and preview files.

## Choose by outcome

Use the user's language. Pick the execution model yourself. Clarify only if requirements conflict, such as live API access while offline.

- **Widget** — For fixed content, countdowns or links, publish a [View document]({{ORBIPIN_URL}}/references/ui.md) with `POST /surfaces`. Adapt the [class schedule]({{ORBIPIN_URL}}/examples/next-class-v2.json). For offline interactions or per-device progress, publish a [local script]({{ORBIPIN_URL}}/references/local.md) on the same endpoint. See the [counter]({{ORBIPIN_URL}}/examples/counter.json).
- **Automation** — For API requests, credentials, schedules, webhooks, shared progress or server actions, use a [cloud program]({{ORBIPIN_URL}}/references/automations.md). Its [runtime]({{ORBIPIN_URL}}/references/runtime.md) can publish widgets and [Live Activities]({{ORBIPIN_URL}}/references/live-activities.md) or send [notifications]({{ORBIPIN_URL}}/references/notifications.md).
- **Device request** — For a one-time task on iPhone or iPad, read [operations and approval]({{ORBIPIN_URL}}/references/requests.md). Check `GET /capabilities` and the relevant group. Submit one `POST /requests` with a unique key and explicit reason. While pending or executing, keep the turn active and follow `GET /requests/{id}?wait=25` until a terminal result. Continue the original task using only confirmed results. Check individual outcomes for partial results. Verify uncertain writes before trying again.

## Edit existing work

Find the intended display using the [Surface API]({{ORBIPIN_URL}}/references/api.md). Read it first. With a `programId`, edit the owning `/programs/{id}`. Otherwise edit the existing `/surfaces/{id}`. Preserve IDs, stable keys, user data, unrelated layouts and actions.

## Verify

Use the [offline checker]({{ORBIPIN_URL}}/references/preview.md). Inspect full-size PNGs, warnings, long values, tap sequences and both appearances. Show the preview when requested. A preview request alone does not authorize deployment. After an authorized write, read back the intended fields. Verify the job outcome before reporting a cloud run as successful. Widget refresh timing is controlled by the OS.

Compare `GET /health` → `skillRevision` with this Skill. On change fetch `GET /skill/private` with the existing credential. Preserve local edits and refresh only after successful retrieval.
