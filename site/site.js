const $ = (selector, root = document) => root.querySelector(selector)
const all = (selector, root = document) => [...root.querySelectorAll(selector)]
const cn = document.documentElement.lang.startsWith('zh')
const menu = $('#menu')
function setOpen(open) {
  menu.setAttribute('aria-expanded',String(open))
  $('#nav').classList.toggle('open',open)
}
menu.onclick = () => setOpen(menu.getAttribute('aria-expanded')!=='true')
document.addEventListener('click', e => {
  if(!menu.contains(e.target)) setOpen(false)
})
document.addEventListener('keydown', e => {
  if(e.key==='Escape' && menu.getAttribute('aria-expanded')==='true') {
    setOpen(false)
    menu.focus()
  }
})
function select(buttons,index,panels=[]) {
  buttons.forEach((b,i)=>b.setAttribute('aria-pressed',String(i===index)))
  panels.forEach((p,i)=>p.hidden=i!==index)
}

const steps=all('[data-step]')
const results=all('[data-state]')
let current=0,manual=false
function showStep(index,clicked=false){
  if(clicked) manual=true
  if(index===current) return
  select(steps,index,results)
  current=index
  $('#next').firstChild.textContent=index===steps.length-1 ? (cn?'重新看':'Replay') : (cn?'下一步':'Next')
}
steps.forEach((button,i)=>button.onclick=()=>showStep(i,true))
all('a[href="#demo"]').forEach(link=>link.onclick=()=>showStep(0,true))
$('#next').onclick=()=>showStep((current+1)%steps.length,true)

const header=$('header'), demo=$('.demo-layout')
const motion=matchMedia('(prefers-reduced-motion: no-preference)')
const desktop=matchMedia('(min-width: 741px)')
let ticking=false
function scrollScene(){
  ticking=false
  header.classList.toggle('lift',window.scrollY>8)
  if(manual||!motion.matches||!desktop.matches) return
  const box=demo.getBoundingClientRect()
  const progress=(innerHeight-box.top-box.height/2)/innerHeight
  if(progress>0 && progress<1) showStep(progress>.73?2:progress>.53?1:0)
}
scrollScene()
addEventListener('scroll',()=>{
  if(!ticking) {ticking=true;requestAnimationFrame(scrollScene)}
},{passive:true})

const features=all('[data-feature]')
features.forEach((b,i)=>b.onclick=()=>{
  select(features,i,all('.device-art .glass img'))
  all('.feature-caption p').forEach((p,j)=>p.hidden=j!==i)
})
const filters=all('[data-filter]')
filters.forEach((b,i)=>b.onclick=()=>{
  select(filters,i)
  $('.tiles').classList.toggle('filtered',i!==0)
  all('.tile').forEach(tile=>tile.hidden=i!==0&&tile.dataset.cat!==b.dataset.filter)
})

const sample=$('#sample')
all('[data-item]').forEach(button=>button.onclick=()=>{
  const template=$('#sample-'+button.dataset.item)
  $('.sample-body').replaceChildren(template.content.cloneNode(true))
  const variants=all('[data-variant]',sample)
  const images=all('.artwork img',sample)
  const copy=$('.copy',sample)
  const prompt=$('textarea',sample)
  const note=$('.notice',sample)
  let timer
  function resetCopy(){
    clearTimeout(timer)
    copy.classList.remove('success')
    $('span',copy).textContent=copy.dataset.ready
  }
  variants.forEach((button,i)=>button.onclick=()=>{
    select(variants,i,images)
    $('.brief',sample).textContent=button.dataset.brief
    $('.source',sample).href=button.dataset.source
    prompt.value=button.dataset.prompt
    prompt.hidden=true
    note.textContent=''
    resetCopy()
  })
  copy.onclick=async()=>{
    const text=prompt.value
    let copied=false
    try {
      await navigator.clipboard.writeText(text)
      copied=true
    } catch {
      if(text!==prompt.value||!prompt.isConnected)return
      prompt.hidden=false
      prompt.focus()
      prompt.select()
      try {copied=document.execCommand('copy')} catch {}
      if(copied)prompt.hidden=true
    }
    if(text!==prompt.value||!prompt.isConnected)return
    if(copied) {
      prompt.hidden=true
      copy.classList.add('success')
      $('span',copy).textContent=copy.dataset.done
      note.textContent=cn?'已复制预览指令，粘贴到 Agent 对话即可。':'Paste the preview prompt into your chat.'
      clearTimeout(timer)
      timer=setTimeout(resetCopy,2400)
    } else {
      note.textContent=cn?'请手动复制上方已选中的指令。':'Copy the selected prompt above.'
    }
  }
  sample.showModal()
  sample.scrollTop=0
})
$('.qr-trigger').onclick=()=>$('#qr').showModal()
all('dialog').forEach(dialog=>{
  $('.close',dialog).onclick=()=>dialog.close()
  dialog.onclick=e=>{
    if(e.target!==dialog)return
    const b=dialog.getBoundingClientRect()
    if(e.clientX<b.left||e.clientY<b.top||e.clientX>b.right||e.clientY>b.bottom)dialog.close()
  }
})
