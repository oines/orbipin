The unpacked quickjs-amalgam.c is vendored unchanged as quickjs.inc from
[QuickJS-NG v0.18.0](https://github.com/quickjs-ng/quickjs/releases/tag/v0.18.0).
The release archive quickjs-amalgam.zip has SHA-256
6c05066a6b62b483e2ba0f83d7a16688c6958182b214bfd693529434cef84a9e.
License notices are in the file. Build only OrbiVM.c. Never enable QJS_BUILD_LIBC.
The app uses a fresh VM per operation so script globals cannot leak between
renders, actions or accounts. The interrupt budget covers script execution and
queued promise jobs. External requests have separate limits.
