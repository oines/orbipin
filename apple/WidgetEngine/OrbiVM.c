#include "include/OrbiVM.h"
#include "quickjs.inc"

static int expired(JSContext *ctx, void *opaque) {
    return clock_gettime_nsec_np(CLOCK_MONOTONIC) > *(uint64_t *)opaque;
}

// QuickJS-NG's public JS_Eval also enables string compilation from inside JS.
// Use the pinned engine's compiler directly without installing IntrinsicEval.
// Check nested functions as well: an async function can queue work even when
// the caller doesn't return its promise. No promise runtime or job pump exists.
static bool synchronous(JSValueConst value, unsigned depth) {
    if (JS_VALUE_GET_TAG(value) != JS_TAG_FUNCTION_BYTECODE) return true;
    const JSFunctionBytecode *fn = JS_VALUE_GET_PTR(value);
    if ((fn->func_kind & JS_FUNC_ASYNC) || depth > 128) return false;
    for (int i = 0; i < fn->cpool_count; i++) {
        if (!synchronous(fn->cpool[i], depth + 1)) return false;
    }
    for (int pc = 0; pc < fn->byte_code_len; ) {
        uint8_t op = fn->byte_code_buf[pc];
        if (op == OP_import) return false;
        pc += short_opcode_info(op).size;
    }
    return true;
}

static JSValue load_script(JSContext *ctx, const char *text, const char *filename) {
    JSValue code = __JS_EvalInternal(ctx, ctx->global_obj, text, strlen(text), filename, 1,
                                     JS_EVAL_TYPE_GLOBAL | JS_EVAL_FLAG_STRICT | JS_EVAL_FLAG_COMPILE_ONLY, -1);
    if (JS_IsException(code)) return code;
    if (!synchronous(code, 0)) {
        JS_FreeValue(ctx, code);
        return JS_ThrowTypeError(ctx, "async functions and imports are not supported");
    }
    return JS_EvalFunction(ctx, code); // consumes code
}

static char *exception_message(JSContext *ctx) {
    JSValue exception = JS_GetException(ctx);
    const char *text = JS_ToCString(ctx, exception);
    char *copy = text ? strndup(text, 1024) : NULL;
    if (text) JS_FreeCString(ctx, text);
    JS_FreeValue(ctx, exception);
    return copy;
}

// Each invocation owns its entire VM, including all globals, native values
// and the deadline. Nothing survives across calls or thread boundaries.
char *orbi_run(const char *source, const char *bridge, const char *json, char **error) {
    *error = NULL;
    JSRuntime *rt = JS_NewRuntime();
    if (!rt) return NULL;
    JS_SetMemoryLimit(rt, 8 * 1024 * 1024);
    JS_SetMaxStackSize(rt, 192 * 1024);
    JS_SetCanBlock(rt, false);
    uint64_t deadline = clock_gettime_nsec_np(CLOCK_MONOTONIC) + 80000000;
    JS_SetInterruptHandler(rt, expired, &deadline);

    char *output = NULL;
    JSValue entry = JS_UNDEFINED, args[2] = {JS_UNDEFINED, JS_UNDEFINED};
    JSValue result = JS_UNDEFINED;
    JSContext *ctx = JS_NewContextRaw(rt);
    if (!ctx) goto done;
    if (JS_AddIntrinsicBaseObjects(ctx) || JS_AddIntrinsicJSON(ctx) ||
        JS_AddIntrinsicDate(ctx) || JS_AddIntrinsicRegExp(ctx) || JS_AddIntrinsicMapSet(ctx)) {
        goto failed;
    }
    entry = load_script(ctx, bridge, "bridge.js");
    if (JS_IsException(entry)) goto failed;
    args[0] = JS_ParseJSON(ctx, json, strlen(json), "input.json");
    if (JS_IsException(args[0])) goto failed;
    args[1] = load_script(ctx, source, "surface.js");
    if (JS_IsException(args[1])) goto failed;
    result = JS_Call(ctx, entry, JS_UNDEFINED, 2, args);
    if (JS_IsException(result)) goto failed;
    if (!JS_IsString(result) || JS_IsJobPending(rt)) {
        *error = strdup("expected synchronous JSON result");
        goto done;
    }
    size_t size;
    const char *text = JS_ToCStringLen(ctx, &size, result);
    if (!text) goto failed;
    if (size <= 128 * 1024) output = strndup(text, size);
    else *error = strdup("script result exceeds size limit");
    JS_FreeCString(ctx, text);
    goto done;

failed:
    *error = exception_message(ctx);
done:
    if (expired(ctx, &deadline)) {
        free(output);
        output = NULL;
        free(*error);
        *error = strdup("script execution timed out");
    }
    if (ctx) {
        JS_FreeValue(ctx, result);
        JS_FreeValue(ctx, args[1]);
        JS_FreeValue(ctx, args[0]);
        JS_FreeValue(ctx, entry);
        JS_FreeContext(ctx);
    }
    JS_FreeRuntime(rt);
    return output;
}
