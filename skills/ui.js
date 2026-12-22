/**
 * OrbiPin View v3. These builders are global. Pass plain JSON anywhere a
 * builder is accepted. Builder methods return the same builder. Call toJSON()
 * for a mutable object, or just return the builder from render(ctx).
 *
 * @typedef {{family:string, data:object, state:object, action?:string,
 *  params?:Object<string,string>, system:(operation:string,params?:object)=>Promise<any>,
 *  fetch:(url:string,options?:object)=>Promise<{status:number,body:string}>}} WidgetContext
 * @example
 * function render(ctx) {
 *   return VStack([Text(ctx.state.count ?? 0).font(32).bold().contentTransition("numeric"),
 *     Button("+1").action("increment")]).gap(8).padding(12)
 * }
 */
(function (g) {
  "use strict"
  const ui = {}
  const names = "HStack VStack ZStack Grid Wrap Group ScrollView List Section Form".split(" ")
  const types = []
  const kind = name => name.toLowerCase()
  const children = xs => xs.filter(x => x != null && x !== false)
  function define(name, create) {
    types.push(kind(name))
    ui[name] = (...args) => new Builder({type:kind(name), ...create(...args)})
  }
  class Builder {
    constructor(value) { this.node = value }
    toJSON() { return this.node }
    /** Merge raw node properties. */
    set(props) { Object.assign(this.node, props); return this }
    /** Named action with a dictionary of string parameters. */
    action(id, params = {}) { return this.set({actionId:id, params}) }
    /** Explicit cloud event, delivered to a matching action trigger on the linked automation. */
    cloudAction(id, params = {}) { return this.action("cloud:" + id, params) }
    onTap(id, params) { return this.action(id, params) }
    bold(enabled=true) { return this.set({weight:enabled ? "bold" : "regular"}) }
    skeleton(enabled=true, options={}) { return this.set({skeleton:enabled, effect:options.effect}) }
    offset(x, y) { return this.set({offset:{x,y}}) }
    shadow(color, radius=3, x=0, y=1) { return this.set({shadow:{color,radius,x,y}}) }
    border(color, width=1, dash=[]) { return this.set({border:{color,width,dash}}) }
    frame(width,height) { return this.set(typeof width === "object" ? width : {width,height}) }
    font(size, weight, design) { return this.set({font:size,weight,design}) }
  }
  // padding accepts a number or {top,leading,bottom,trailing}. A color is a
  // semantic name, #RRGGBB, #RRGGBBAA or {light,dark}. A gradient background
  // uses {colors:[...]} from top leading to bottom trailing.
  for (const field of ("id color weight design lineLimit lineSpacing tracking truncation alignment gap padding width height "+
      "minWidth minHeight maxWidth maxHeight fill aspectRatio layoutPriority background cornerRadius clip mask "+
      "opacity scale rotation disabled loading animation transition contentTransition accessibilityLabel accessibilityValue "+
      "columns style symbol title placeholder min max step options value swipe").split(" ")) {
    Builder.prototype[field] = function(value=true) { this.node[field]=value; return this }
  }
  for (const name of names) define(name, (items=[],options={})=>({children:children(items),...options}))
  for (const name of ["Text","RichText","Markdown","Badge","Toast","Alert"]) define(name,text=>({text:String(text)}))
  for (const name of ["Symbol","Shape"]) define(name, name=>({name}))
  for (const name of ["Progress","Gauge","Timer","DateText","Ring"]) define(name,value=>({value}))
  for (const name of ["Image"]) define(name,url=>({url}))
  define("Button", label=>typeof label==="string" ? {label} : {children:Array.isArray(label)?children(label):[label]})
  define("Link", (label,url)=>({label,url}))
  define("Menu", (label,items)=>({label,children:children(items)}))
  for (const name of ["Toggle","Stepper","TextField","TextEditor","SecureField","NumberField",
      "Picker","DatePicker","Slider","ColorPicker","SegmentedControl","Calendar","ImagePicker"]) {
    define(name, (label,value,options)=>({label,value,options}))
  }
  for (const name of ["Line","Bar","Area","Pie","Heatmap"]) define(name,values=>({values}))
  for (const name of ["Spacer","Divider","Skeleton","Loading","Map"]) define(name,(options={})=>options)
  for (const name of ["Canvas","Path"]) define(name,commands=>({commands}))
  // Leave the JS built-ins Date, Map and Symbol intact.
  for (const name of Object.keys(ui)) if (!["Map","Symbol"].includes(name)) g[name]=ui[name]
  g.SFSymbol=ui.Symbol
  g.MapView=ui.Map
  g.UI=ui
  /** Normalize a render result. IDs are sibling-scoped and optional. */
  g.orbiView = function(value, family) {
    const tree = JSON.parse(JSON.stringify(value))
    const root = tree && tree.version===3 ? tree.root : tree
    const detail = family==="detail"
    const max = detail ? 1536 : 768
    let count=0, points=0
    function visit(node,depth) {
      if (!node || !types.includes(node.type)) throw Error("unknown node type: "+(node && node.type))
      if (++count>max || depth>20) throw Error("view exceeds depth or node budget")
      if (node.actionId!==undefined && (typeof node.actionId!=="string" || !node.actionId || node.actionId.length>100))
        throw Error("invalid actionId")
      if (node.params && (Object.keys(node.params).some(k=>typeof node.params[k]!=="string") ||
          JSON.stringify(node.params).length>2048)) throw Error("params must be a small string dictionary")
      if ((node.type==="button" || node.type==="toggle") && !node.actionId) throw Error("missing actionId")
      if (node.children!==undefined) {
        if (!Array.isArray(node.children)) throw Error("expected children array")
        const seen=[]
        for (const child of node.children) {
          if (child && child.id!=null) {
            if (seen.includes(String(child.id))) throw Error("duplicate sibling id")
            seen.push(String(child.id))
          }
          visit(child,depth+1)
        }
      }
      if (node.values!==undefined || node.commands!==undefined) {
        const list = node.values || node.commands
        if (!Array.isArray(list) || (points+=list.length)>2048) throw Error("invalid chart or path budget")
        if (node.values && list.some(x=>!Number.isFinite(x))) throw Error("expected numeric chart values")
      }
    }
    visit(root,0)
    return root
  }
})(globalThis);
