# Offline preview font

The local preview binary includes a static, renamed subset of [Noto Sans SC](https://github.com/google/fonts/tree/main/ofl/notosanssc), copyright 2014–2021 Adobe. It is distributed under the [SIL Open Font License 1.1](OFL.txt). Run `orbipin-preview --font-license` to print the full notice. This license applies to the font.

The source file `NotoSansSC[wght].ttf` has SHA-256 `a3041811a78c361b1de50f953c805e0244951c21c5bd412f7232ef0d899af0da`. The subset was produced with fontTools 4.61.1 at weight 450, keeping BMP characters except U+3400–4DFF, excluding hints and layout features. Its family name is OrbiPin Preview. Missing glyphs are reported in the preview manifest.

`ipa.ttf` supplies missing phonetic symbols from [Noto Sans Regular 2.015](https://github.com/notofonts/latin-greek-cyrillic), copyright 2022 The Noto Project Authors, under the same [SIL Open Font License 1.1](OFL.txt). The source `NotoSans-Regular.ttf` has SHA-256 `f5f552c8c5edb61fe6efb824baf4d4de47b1a8689ab4925ff43f7bd6a4ebece5`. The subset was produced with fontTools 4.61.1, keeping U+014A–014B, U+0250–036F and U+1D00–1DBF without hints or layout features. Its family name is OrbiPin Preview IPA.
