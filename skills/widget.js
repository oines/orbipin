// JSON-only bridge. The host separately enforces the manifest, input size,
// execution mode, request count, consent and resource limits.
(function (g) {
  let message, pending
  function request(type, params={}) {
    if (pending) throw Error("await each widget operation before the next")
    return new Promise((resolve,reject)=>{
      message={type,params}
      pending={resolve,reject}
    })
  }
  g.orbiRender = function(input) {
    return JSON.stringify(orbiView(render(input),input.family))
  }
  g.orbiAction = function(input) {
    const ctx = Object.assign(input,{
      system:request, fetch:(url,options={})=>request("http.fetch",{url,...options})
    })
    Promise.resolve().then(()=>onAction(ctx)).then(()=>{
      if (pending) throw Error("await unfinished operations")
      message={state:ctx.state}
    }).catch(err=>{message={error:String(err)}})
  }
  g.orbiStep = function(reply) {
    if (reply!==undefined) {
      if (!pending) throw Error("unexpected reply")
      const p=pending
      message=pending=undefined
      if (reply.error) p.reject(Error(reply.error))
      else p.resolve(reply.result)
    }
  }
  g.orbiRead = function(){ return JSON.stringify(message) }
})(globalThis);
