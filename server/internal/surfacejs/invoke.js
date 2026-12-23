// Shared by QuickJS and the offline and isolated moejs hosts. Evaluate before loading the script.
(() => {
  "use strict"
  // Keep the same globals in the server, checker and extension. In particular
  // a hook must not be able to queue work and return an ordinary document.
  const globals = new Set([
    "globalThis", "undefined", "Infinity", "NaN", "Object", "Array", "Boolean",
    "Number", "BigInt", "String", "Symbol", "Date", "Math", "RegExp", "JSON",
    "Map", "Set", "WeakMap", "WeakSet", "Reflect", "Error", "TypeError",
    "RangeError", "ReferenceError", "SyntaxError", "URIError", "EvalError",
    "AggregateError", "isFinite", "isNaN", "parseFloat", "parseInt", "decodeURI",
    "decodeURIComponent", "encodeURI", "encodeURIComponent", "escape", "unescape"
  ])
  for (const key of Object.getOwnPropertyNames(globalThis)) {
    if (!globals.has(key)) delete globalThis[key]
  }
  const {freeze, keys, getPrototypeOf, defineProperty} = Object
  const prototype = Object.prototype, isArray = Array.isArray
  const stringify = JSON.stringify, finite = Number.isFinite
  function check(value, depth, limit) {
    if (depth > limit) throw Error("JSON nesting exceeds the limit")
    if (value === null || typeof value === "boolean" || typeof value === "string") return value
    if (typeof value === "number" && finite(value)) return value
    if (typeof value !== "object") throw Error("expected finite JSON values")
    const proto = getPrototypeOf(value)
    if (!isArray(value) && proto !== null && proto !== prototype) throw Error("expected plain JSON")
    if (typeof value.then === "function") throw Error("async results are not supported")
    const fields = keys(value)
    if (isArray(value) && fields.length !== value.length) throw Error("expected a dense JSON array")
    for (const key of fields) check(value[key], depth + 1, limit)
    return freeze(value)
  }
  function object(value, name) {
    if (!value || typeof value !== "object" || isArray(value)) throw Error(name + " must be an object")
  }
  function requireDisplayOnly(node) {
    if (!node) return
    if (node.actionId !== undefined || node.onTap?.actionId !== undefined) {
      throw Error("missing onAction(ctx) for interactive view")
    }
    if (isArray(node.children)) {
      for (const child of node.children) requireDisplayOnly(child)
    }
  }
  return (input, script) => {
    const {render, onAction} = script
    if (typeof render !== "function") throw Error("missing render(ctx)")
    const {data, now} = input
    check(data, 0, 24)
    let state = input.state
    if (input.action !== undefined) {
      if (typeof onAction !== "function") throw Error("missing onAction(ctx)")
      const ctx = {state, now, action:input.action, params:freeze(input.params)}
      defineProperty(ctx, "data", {value:data, enumerable:true})
      const result = onAction(ctx)
      if (result && typeof result.then === "function") throw Error("onAction must be synchronous")
      state = ctx.state
    }
    object(state, "ctx.state")
    check(state, 0, 24)
    const view = render(freeze({state, data, now}))
    object(view, "render result")
    check(view, 0, 40)
    if (typeof onAction !== "function") {
      requireDisplayOnly(view)
      requireDisplayOnly(view.root)
      for (const key of keys(view.variants ?? {})) requireDisplayOnly(view.variants[key])
    }
    return stringify({state,view})
  }
})()
