// No libc module, file loader, native objects, JIT or threads exposed to widget scripts.
#include "include/OrbiVM.h"
#include "quickjs.inc"

struct OrbiVM {
    JSRuntime *rt;
    JSContext *ctx;
    uint64_t deadline;
};

static int interrupt_widget(JSContext *ctx, void *opaque) {
    return clock_gettime_nsec_np(CLOCK_MONOTONIC) > ((OrbiVM *)opaque)->deadline;
}

OrbiVM *orbi_vm_new(void) {
    OrbiVM *vm = calloc(1, sizeof(*vm));
    if (!vm) return NULL;
    vm->rt = JS_NewRuntime();
    if (!vm->rt) { free(vm); return NULL; }
    JS_SetMemoryLimit(vm->rt, 8 * 1024 * 1024);
    JS_SetMaxStackSize(vm->rt, 192 * 1024);
    JS_SetCanBlock(vm->rt, false);
    vm->ctx = JS_NewContext(vm->rt);
    if (!vm->ctx) { orbi_vm_destroy(vm); return NULL; }
    JS_SetInterruptHandler(vm->rt, interrupt_widget, vm);
    return vm;
}

// Each VM has one owner. Swift tasks can resume on different threads after
// awaiting a system operation. Never retain a JS stack across that boundary.
char *orbi_eval(OrbiVM *vm, const char *script) {
    JS_UpdateStackTop(vm->rt);
    vm->deadline = clock_gettime_nsec_np(CLOCK_MONOTONIC) + 80000000;
    JSValue value = JS_Eval(vm->ctx, script, strlen(script), "widget.js", JS_EVAL_TYPE_GLOBAL);
    if (JS_IsException(value)) return NULL;
    size_t size = 0;
    const char *utf8 = JS_ToCStringLen(vm->ctx, &size, value);
    char *out = utf8 && size <= 512 * 1024 ? strndup(utf8, size) : NULL;
    if (utf8) JS_FreeCString(vm->ctx, utf8);
    JS_FreeValue(vm->ctx, value);
    for (int i = 0; JS_IsJobPending(vm->rt); ++i) {
        JSContext *ctx;
        if (i >= 256 || interrupt_widget(vm->ctx,vm) || JS_ExecutePendingJob(vm->rt, &ctx) < 0) {
            free(out);
            return NULL;
        }
    }
    return out;
}

void orbi_vm_destroy(OrbiVM *vm) {
    JS_UpdateStackTop(vm->rt);
    if (vm->ctx) JS_FreeContext(vm->ctx);
    JS_FreeRuntime(vm->rt);
    free(vm);
}
