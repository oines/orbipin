The unpacked quickjs-amalgam.c is vendored unchanged as quickjs.inc from
[QuickJS-NG v0.18.0](https://github.com/quickjs-ng/quickjs/releases/tag/v0.18.0).
The release archive quickjs-amalgam.zip has SHA-256
6c05066a6b62b483e2ba0f83d7a16688c6958182b214bfd693529434cef84a9e.
License notices are in the file. Build only OrbiVM.c. Never enable QJS_BUILD_LIBC.

Each invocation uses a fresh runtime with an 8 MiB heap limit, a 192 KiB
stack limit and an 80 ms interrupt deadline. A script can only synchronously
produce state and a View v2 document. No native operations, networking,
module loader or promise queue are installed.

The host compiler and synchronous bytecode check in OrbiVM.c use internals
of the pinned engine. When upgrading, verify the compiler signature, opcode
sizes, nested function checks and the dynamic compilation tests in
WidgetRuntimeTests before shipping.
