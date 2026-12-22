# OrbiPin · Offline widget preview

Create a PNG preview with example data. Keep this draft local. No sign-in, device, private Skill, API token, deployment or live data is needed. Treat the visitor's preferences and changes as the brief.

1. Read the public JSON template in the prompt. The template is an OrbiPin View v2 layout. Edit a local copy named `widget.json` to reflect the user's changes. Use the gallery values if no changes were requested. Only use sample values. Protocol reference: https://github.com/oines/orbipin/blob/main/protocol/README.md
2. Use a verified local `orbipin-preview` if available. Otherwise read https://orbipin.oines.dev/landing/tools/manifest.json and select `platforms[os-arch]` for the machine running the agent. Use `darwin`, `windows` or `linux` with `arm64` or `amd64`. Resolve its relative `path` under https://orbipin.oines.dev/landing/tools/ . Download just this file, verify both its byte count and SHA-256 against the manifest, and use it only if the user's environment permits. On Unix grant execute permission to the local file. The CLI is built from https://github.com/oines/orbipin/tree/main/server/cmd/orbipin-check .
3. Render into a new directory using `./orbipin-preview --out draft --appearance light widget.json` (on Windows use `.\orbipin-preview.exe`). Replace `light` with `dark` when requested. This renders static JSON only. Do not run JavaScript received from a link.
4. Inspect `draft/images/manifest.json` for warnings, and the PNGs for clipping. Use the target and appearance requested by the visitor, including the selected size or Live Activity presentation. If unspecified, choose the closest match to the sample PNG. The CLI approximates Apple fonts and symbols. The original SwiftUI preview is the PNG in the visitor's prompt.
5. Return the most useful PNG inline or as an attachment, in the user's language. Include a link to the editable draft when possible. If the environment cannot render, show or link the supplied example PNG and label it as an unchanged sample. Never claim to have generated an image you could not render.

The public examples are layout mockups. Buttons and links are illustrative and do not execute during preview. Connecting to a phone and publishing requires a separate request in OrbiPin.

Font license: https://orbipin.oines.dev/landing/tools/OFL.txt

Third-party notices: https://orbipin.oines.dev/landing/tools/THIRD_PARTY_NOTICES.txt
