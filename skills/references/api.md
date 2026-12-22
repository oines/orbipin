# Widgets and published displays

Use [View v2 JSON](ui.md) for new displays. The API calls each published display a surface. A widget can stand alone or be one of several outputs of an [automation](automations.md).

## Publish a standalone widget

Send the [example body](../examples/next-class-v2.json) adapted to the user's data to `POST /surfaces`. Include `title` and `view` with `view.version: 2`. Give it a stable `key` of up to 80 bytes. Reusing the same standalone key updates the display. Use `view.variants` for sizes. Optional fields include `cardKey`, `cardTitle`, `cardSymbol`, `presentations` (defaults to `["widget"]`) and a future RFC 3339 `expiresAt`.

A URL tap opens its target on the device. A standalone action only records an event. For a scheduled feed or a button that runs server logic, publish the widget from the automation with `orbipin.surface.publish` and give its buttons matching action triggers. The automation has its own key namespace. Publishing a second standalone copy would create a duplicate.

## Edit the right object

Use `GET /surfaces?status=active`, optionally filtered by `cardId` or `programId`. Match the intended presentation when a card groups several surfaces. Read `GET /surfaces/{id}` using the surface ID, which can differ from the card ID. Its top-level `version` is a revision counter. The layout version is `view.version`.

- With `localWidget`, follow the [experimental local widget API](widgets.md) to edit the existing script. The v2 view is a fallback. A missing `programId` alone does not identify a standalone v2 widget.
- With `programId`, read and update the owning automation so the next run keeps the change. Preserve its other outputs and keys.
- Otherwise use `PUT /surfaces/{id}` with changed fields. Send the complete `view` when changing layout or bound data. To end the display use `POST /surfaces/{id}/end` with an optional final `view`.

## Events

- `GET /events?limit=50&type=&programId=&surfaceId=` to verify runs, deliveries and failures.

Event types: `program.run`, `program.failed`, `job.skipped`, `program.log`, `surface.published`, `surface.updated`, `surface.ended`, `surface.expired`, `action.received`, `delivery`, `device.signed_in`, `device.token_updated`, `live_activity.started`, `live_activity.ended`.


## Error responses

```json
{"error": {"code": "invalid_view", "message": "text.text is required"}}
```

Common codes: `invalid_view`, `view_too_large_for_live_activity`, `surface_ended`, `surface_not_active`, `program_not_found`, `name_taken`, `unauthorized`, `forbidden`.
