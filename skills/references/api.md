# Surface API

A surface is a published display. Use one stable key (up to 80 UTF-8 bytes) for each output. A card can group several surfaces.

## Create

- Static widget. Send [a complete example](../examples/next-class-v2.json) adapted to the user to `POST /surfaces` with `key`, `title` and `view`. Reusing the standalone key updates that static display. Optional metadata includes `cardTitle`, `cardSymbol`, `cardKey`, `presentations` and a future RFC 3339 `expiresAt`. Set a grouping key at creation and keep it stable.
- Offline widget. Send `key`, `title`, [`script`](local.md) and optional configuration `data` to `POST /surfaces`. Presentation is `widget`. The service generates a read-only initial `view`. The device renders the interactive document and owns progress. A key collision returns `409 duplicate_key`.
- Cloud widget. Create an [automation](automations.md) and publish from its `run(ctx)`. Each automation owns its keys. Use one matching action trigger for each button that runs server logic.

URL taps open their destination. A static display records action events. Local controls run the device script. Cloud controls go to their owning program.

## Edit

Read `GET /surfaces?status=active`, optionally filtered by `cardId` or `programId`. Match the right presentation and fetch `GET /surfaces/{id}` using the surface ID. Keep `cardId`, `key` and `cardKey` distinct.

1. With `programId`, read and update the owning `/programs/{programId}`. Preserve its other outputs.
2. Otherwise use `PUT /surfaces/{id}` with the changed fields and `expectedVersion` from the top-level revision. Send the complete `view` for a static layout edit. For a script, submit changed `script` or `data` fields only. Omitted configuration is preserved. For a requested switch from static to local, use the same ID and key and supply a script. To return to static, explicitly send `"script":""` and a complete `view`.

On a version conflict, read again and merge the intended change. To end a display use `POST /surfaces/{id}/end`. Check `GET /events?limit=50&programId={id}` for runs, deliveries and failures. Responses to errors include `error.code` and `error.message`.
