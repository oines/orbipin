## Surfaces and events

Fetch a program’s active cards with `GET /surfaces?programId={id}&status=active`. A sanitized copy of the response can be previewed directly as JSON. Different sizes of one widget belong in `view.variants`. For an existing standalone card with no `programId`, update it directly by surface ID. Keep direct publication for explicit standalone requests.

- `POST /surfaces` with `{key?, cardKey?, cardTitle?, cardSymbol?, title, presentations?, view, expiresAt?}`. The same `key` updates a standalone surface.
- `PUT /surfaces/{id}` with `{title?, presentations?, view?, expiresAt?}`.
- `POST /surfaces/{id}/end` with optional `{view}`.
- `GET /surfaces?status=active`.
- `GET /events?limit=50&type=&programId=&surfaceId=` to verify runs, deliveries and failures.

Event types: `program.run`, `program.failed`, `job.skipped`, `program.log`, `surface.published`, `surface.updated`, `surface.ended`, `surface.expired`, `action.received`, `delivery`, `device.signed_in`, `device.token_updated`, `live_activity.started`, `live_activity.ended`.


## Error responses

```json
{"error": {"code": "invalid_view", "message": "text.text is required"}}
```

Common codes: `invalid_view`, `view_too_large_for_live_activity`, `surface_ended`, `surface_not_active`, `program_not_found`, `name_taken`, `unauthorized`, `forbidden`.
