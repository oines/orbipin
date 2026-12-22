import {readFileSync,writeFileSync,cpSync,mkdirSync,existsSync} from 'node:fs'
import {createHash} from 'node:crypto'
import {fileURLToPath} from 'node:url'
import {content} from './copy.mjs'
process.chdir(fileURLToPath(new URL('.',import.meta.url)))
const base='https://orbipin.oines.dev', join='https://testflight.apple.com/join/VmBJXUQQ'
const icons=JSON.parse(readFileSync('icons.json'))
function icon(name){
  if (!icons[name]) throw Error(name)
  const solid=name==='apple'
  return `<svg class="icon i-${name}" width="24" height="24" viewBox="0 0 24 24" aria-hidden="true" fill="${solid?'currentColor':'none'}" stroke="${solid?'none':'currentColor'}" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">${icons[name]}</svg>`
}
const esc=s=>s.replaceAll('&','&amp;').replaceAll('"','&quot;').replaceAll('<','&lt;')
const hash=name=>createHash('sha256').update(readFileSync(name)).digest('hex').slice(0,10)
const asset=name=>`/landing/${name}?v=${hash(name)}`
function page(lang){
  const {t,gallery,nav,steps,categories,features,setup,questions}=content(lang)
  const pageURL=t('/','/en/'), swap=t('/en/','/')
  const title=t('OrbiPin · 让你的 AI 走出聊天窗口','OrbiPin · Your AI, beyond the chat')
  const description=t('用你常用的 AI Agent 定制 iPhone 小组件、实时活动和通知。聊天结束后，自动化程序继续在云端运行。','Create iPhone widgets, Live Activities and notifications with your AI agent. Programs keep running in the cloud after the chat ends.')
  const src=id=>`/landing/${lang}/${id}.webp`
  const im=(id,alt='',hi=false)=>`<img src="${src(id)}" alt="${esc(alt)}" ${hi?'fetchpriority="high"':'loading="lazy"'} draggable="false">`
  const frame=body=>`<div class="device"><div class="glass">${body}</div></div>`
  const brand=`<a class="brand" href="#home" aria-label="OrbiPin"><img src="/landing/mark.png" width="40" height="40" alt="">OrbiPin</a>`
  const joinCTA=`<a class="action main-action" href="${join}">${icon('apple')}${t('加入 TestFlight 公测','Join TestFlight')}</a>`
  function previewPrompt({brief,target,appearance,path}) {
    return brief+'\n'+t(
      `请使用 OrbiPin View v2 模板和示例数据，在本地生成 ${target} 预览（--appearance ${appearance}），并把对应的 PNG 发给我。参考 ${base}/landing/preview.md 和模板 ${base}${path}.json 。无需账号或密钥，不要发布或访问真实数据。如果无法在本地渲染，请展示原始示例图 ${base}${path}.png 并注明这是示例。`,
      `Send me a PNG preview of ${target} (--appearance ${appearance}) using sample data. Follow ${base}/landing/preview.md with the OrbiPin View v2 template ${base}${path}.json . No account or credentials are required. Do not publish or access live data. If local rendering is unavailable, show the original example ${base}${path}.png and label it as a sample.`)
  }
  const clone=`<button type="button" class="action copy" data-ready="${t('复制给 Agent','Copy for agent')}" data-done="${t('已复制','Copied')}">${icon('copy')}${icon('check')}<span>${t('复制给 Agent','Copy for agent')}</span></button>`
  const joinQR=`<button class="qr-trigger" aria-label="${t('扫码加入公测','Scan to join')}" aria-haspopup="dialog">${icon('qr-code')}</button>`
  const featText=t('在 iPhone 上逐次确认请求。查看日程、设置提醒，或选择是否分享你的位置。','Review each request on your iPhone before sharing events, setting reminders or sending your location.')
  const heroCards=[['gardenWide','garden'],['ci-running','ci-running'],['rain','rain']]
  const variants={
    garden:[
      ['garden',t('大号','Large'),'widgetLarge'],
      ['gardenWide',t('中号','Medium'),'widgetMedium',t('做一个中号 GitHub 贡献日历。左边显示近一年贡献总数，右边画出 14 周绿墙，顶部标出当前连续天数。','Make a medium GitHub widget. Show my total for the past year on the left, a 14-week contribution graph on the right, and my current streak at the top.')],
      ['gardenMini',t('小号','Small'),'widgetSmall',t('做一个小号 GitHub 绿墙。用 14 周的格子展示贡献记录，上方标出连续天数，底部显示近一年贡献总数。','Make a small GitHub widget with a 14-week contribution graph, my current streak above it, and my total contributions over the past year below.')]
    ],
    'ci-running':[
      ['ci-running',t('灵动岛','Island'),'islandExpandedBottom',t('在展开的灵动岛上显示进行中的 GitHub Actions 构建、当前步骤、任务进度和查看日志的入口。','Show a running GitHub Actions build in the expanded Dynamic Island, with the current step, job count, progress bar and a link to logs.')],
      ['ci-running-activity-dark',t('锁屏','Lock Screen'),'lockScreen',t('在深色锁屏实时活动中显示 GitHub Actions 的构建进度，包括项目、当前步骤、任务数和日志入口。','Show the running GitHub Actions build in a dark Lock Screen Live Activity, including the project, current step, job count, progress and a link to logs.')],
      ['ci-failed',t('失败','Failure'),'islandExpandedBottom',t('在展开的灵动岛上展示 GitHub Actions 构建失败时的界面。标出失败步骤、任务进度，提供重试失败任务和查看日志的按钮。','Show a failed GitHub Actions build in the expanded Dynamic Island. Include the failed step, job count, progress and controls to retry failed jobs and view logs.')]
    ]
  }
  const galleryImage=id=>({garden:'gardenWide',network:'network-dark',uptime:'uptime-dark'}[id]||id)
  function sampleDialog(item){
    const {id,title}=item
    const options=variants[id]||[[id,'',id==='rail'?'widgetMedium':'widgetSmall']]
    const appearance=['ci-running','uptime','network'].includes(id)?'dark':'light'
    const previews=options.map(([name,label,target,brief=item.prompt])=>{
      const path=`/landing/examples/${lang}/${name}`
      const image=variants[id]?name:galleryImage(id)
      return {image,label,brief,path,prompt:previewPrompt({brief,target,appearance,path})}
    })
    const first=previews[0]
    return `<template id="sample-${id}">
     <div class="artwork art-${id}">${previews.map(({image,label},i)=>`<img src="${src(image)}" alt="${esc([title,label].filter(Boolean).join(' · '))}" ${i?'hidden':''}>`).join('')}
     ${previews.length>1?`<div class="segments" role="group" aria-label="${t('预览样式','Preview style')}">${previews.map(({label,brief,path,prompt},i)=>`<button data-variant="${i}" aria-pressed="${!i}" data-brief="${esc(brief)}" data-source="${path}.png" data-prompt="${esc(prompt)}">${label}</button>`).join('')}</div>`:''}
     </div>
     <div class="detail">
       <h3 id="sample-title">${esc(title)}</h3>
       <p class="brief">${esc(first.brief)}</p>
       <p class="note">${t('把指令发给能运行命令的 Agent，先用示例数据生成 PNG。无需登录，不会发布。','Paste into an agent with local command access to generate a PNG with sample data. No sign-in or publishing.')}</p>
       <textarea readonly hidden aria-label="${t('预览指令','Preview prompt')}">${esc(first.prompt)}</textarea>
       <div class="actions">${clone}<a class="source" href="${first.path}.png" download>${t('下载示例图','Example PNG')}${icon('arrow-down-to-line')}</a></div>
       <div role="status" class="notice"></div>
     </div></template>`
  }
  return `<!doctype html>
<html lang="${t('zh-Hans','en')}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1,viewport-fit=cover">
<title>${title}</title>
<meta name="description" content="${description}">
<meta name="color-scheme" content="light">
<meta name="theme-color" content="#fbfcfb">
<link rel="canonical" href="${base}${pageURL}">
<link rel="alternate" hreflang="zh-Hans" href="${base}/">
<link rel="alternate" hreflang="en" href="${base}/en/">
<meta property="og:type" content="website">
<meta property="og:title" content="${title}">
<meta property="og:description" content="${description}">
<meta property="og:url" content="${base}${pageURL}">
<meta property="og:image" content="${base}/landing/${lang}/share.jpg">
<meta name="twitter:card" content="summary_large_image">
<link rel="icon" type="image/png" href="/landing/mark.png">
<link rel="apple-touch-icon" href="/landing/mark.png">
<link rel="preload" href="/landing/mountain.webp" as="image">
<link rel="stylesheet" href="${asset('site.css')}">
<script defer src="${asset('site.js')}"></script>
</head>
<body id="home">
<a href="#main" class="skip">${t('跳至正文','Skip to content')}</a>
<header><div class="wrap header-inner">
  ${brand}
  <nav id="nav" aria-label="${t('网站导航','Main')}">${nav.map(([a,b])=>`<a href="#${a}">${b}</a>`).join('')}</nav>
  <div class="tools">
    <a class="lang" href="${swap}" lang="${t('en','zh')}" aria-label="${t('English','简体中文')}">${icon('globe')}${t('EN','中文')}</a>
    <a class="action top-action" href="${join}">${t('加入公测','Join beta')}${icon('arrow-up-right')}</a>
    <button id="menu" aria-label="${t('导航菜单','Navigation')}" aria-expanded="false" aria-controls="nav">${icon('menu')}${icon('x')}</button>
  </div>
</div></header>
<main id="main">
<section class="hero">
 <div class="wrap hero-layout">
  <div class="hero-copy">
    <h1>${t('让你的 AI<br>走出聊天窗口','Your AI,<br>beyond the chat')}<span class="stop">.</span></h1>
    <p>${t('让 AI Agent 定制小组件和实时活动。<br>关掉聊天窗口，程序依然在云端运行。','Ask your AI agent to build iPhone widgets and Live Activities that keep working after the chat ends.')}</p>
    <div class="actions">${joinCTA}<a class="watch" href="#demo">${icon('circle-play')}${t('互动演示','Try the demo')}</a></div>
    <div class="compat">${t('适用于 iPhone 和 iPad','For iPhone and iPad')}<span>·</span>${t('iOS 17 及以上','iOS 17 or later')}</div>
  </div>
  <div class="hero-art" role="group" aria-label="${t('点击组件预览作品','Select a widget to explore')}">
    <div class="orbits"><i></i><i></i><i></i><b class="pearl p1"></b><b class="pearl p2"></b><b class="pearl p3"></b></div>
    <div class="hero-phone" aria-hidden="true">${frame(`<div class="lock">
      <div class="status">${icon('signal')}${icon('wifi')}${icon('battery-full')}</div><i class="lens"></i>
      <div class="lock-day">${t('9月16日 星期三','Wednesday, September 16')}</div>
      <div class="clock">9:41</div>
      <div class="lock-tools">${icon('flashlight')}${icon('camera')}</div><i class="home-bar"></i>
      </div>`)}</div>
    ${heroCards.map(([id,key])=>`<button class="float float-${key}" data-item="${key}" aria-haspopup="dialog" aria-label="${gallery.find(x=>x.id===key).title}">${im(id,'',true)}</button>`).join('')}
  </div>
 </div>
</section>
<section id="demo" class="demo">
 <div class="wrap demo-layout">
   <div class="demo-copy">
    <h2>${t('说出想法，<br>看它变成小组件。','From a few words<br>to a widget.')}</h2>
    <p class="lead">${t('试试这三句指令，看看你的 iPhone 会有什么变化。','Try these three prompts and see how the design changes.')}</p>
    <div class="steps">${steps.map((copy,i)=>`<button data-step="${i}" aria-pressed="${!i}"><span>${copy}</span>${icon('arrow-right')}</button>`).join('')}</div>
   </div>
   <div class="demo-screen">
     <div class="demo-stage" aria-live="polite">
       <div class="step-result" data-state="0">${im('gardenWide',gallery[0].title)}</div>
       <div class="step-result" data-state="1" hidden>${im('garden',gallery[0].title)}</div>
       <div class="step-result" data-state="2" hidden>${im('ci-running',t('运行测试','Running tests'))}${im('ci-failed-activity-dark',t('失败后可重试','Retry a failed build'))}</div>
     </div>
     <div class="demo-meta"><span>${t('模拟预览','Sample preview')}</span><button id="next">${t('下一步','Next')}${icon('arrow-right')}</button></div>
   </div>
 </div>
</section>
<section id="gallery" class="wrap gallery">
  <div class="section-heading"><div><h2>${t('小组件作品库','Widget gallery')}</h2><p class="lead">${t('选个喜欢的作品，复制给 Agent。用示例数据就能先出预览图。','Choose a design and copy the prompt to your agent. Preview it with sample data, no account needed.')}</p></div>
  <div class="segments" role="group" aria-label="${t('作品类别','Category')}">${categories.map(([id,s],i)=>`<button data-filter="${id}" aria-pressed="${!i}">${s}</button>`).join('')}</div></div>
  <div class="tiles">${gallery.map(({id,category,title})=>`<button class="tile art-${id}" data-item="${id}" data-cat="${category}" aria-haspopup="dialog">
    <span class="artwork">${im(galleryImage(id))}</span>
    <span class="caption">${title}${icon('arrow-up-right')}</span></button>`).join('')}</div>
  ${gallery.map(sampleDialog).join('')}
</section>
<section id="iphone" class="requests"><div class="wrap request-layout">
  <div class="device-art">${frame(features.map(([name,,title],i)=>`<img src="${src(name)}" loading="lazy" alt="${title}" ${i?'hidden':''}>`).join(''))}</div>
  <div class="request-copy">
    <h2>${t('让 Agent<br>在 iPhone 上办事。','Let your agent<br>help on iPhone.')}</h2>
    <p class="lead">${featText}</p>
    <div class="feature-buttons" role="group" aria-label="${t('设备功能','Device actions')}">${features.map(([id,symbol,label],i)=>`<button data-feature="${i}" aria-pressed="${!i}">${icon(symbol)}${label}</button>`).join('')}</div>
    <div class="feature-caption" aria-live="polite">${features.map(([id,,,prompt],i)=>`<p ${i?'hidden':''}>${prompt}</p>`).join('')}</div>
    <p class="note">${t('OrbiPin 闹钟和计时器需要 iOS 26 或更高版本。','OrbiPin alarms and timers require iOS 26 or later.')}</p>
  </div>
</div></section>
<section class="cloud-section"><div class="wrap">
  <h2>${t('聊天结束，程序继续。','Close the chat. Keep it running.')}</h2>
  <p class="lead">${t('把定时任务或 Webhook 交给 OrbiPin。即使关掉聊天窗口，云端程序也能继续获取数据、更新小组件，在需要时发来通知。','Set a schedule or use a webhook. OrbiPin runs your program in the cloud to fetch data, update widgets and send notifications after you close the chat.')}</p>
  <div class="diagram" aria-hidden="true">
    <div class="signals">${icon('clock-3')}${icon('code-xml')}${icon('git-branch')}</div>
    <i></i><img loading="lazy" src="/landing/mark.png" width="104" height="104" alt=""><i></i>
    <div class="signals">${icon('layers')}${icon('smartphone')}${icon('bell')}</div>
  </div>
</div></section>
<section id="start" class="wrap setup">
  <div class="setup-copy">
    <h2>${t('用你喜欢的 Agent','Bring your own agent')}</h2>
    <ol>${setup.map(([title,p])=>`<li><h3>${title}</h3><p>${p}</p></li>`).join('')}</ol>
    <div class="actions">${joinCTA}${joinQR}</div>
  </div>
  <div class="questions"><h3>${t('常见问题','Questions')}</h3>${questions.map(([q,a])=>`<details><summary>${q}${icon('chevron-down')}</summary><p>${a}</p></details>`).join('')}</div>
</section>
</main>
<footer><div class="wrap footer-inner">${brand}<div>
  <a href="/support?lang=${lang}">${t('使用帮助','Support')}</a>
  <a href="/privacy?lang=${lang}">${t('隐私政策','Privacy')}</a>
  <a href="/skill.md" lang="en">Agent Skill</a>
  <a href="https://github.com/oines/orbipin">GitHub ${icon('arrow-up-right')}</a>
</div></div></footer>
<dialog id="sample" aria-labelledby="sample-title"><div class="sample-body"></div><button class="close" aria-label="${t('关闭','Close')}">${icon('x')}</button></dialog>
<dialog id="qr" aria-labelledby="beta-title"><h3 id="beta-title">${t('用 iPhone 扫码加入公测','Scan with your iPhone')}</h3><img src="/landing/beta.svg" loading="lazy" width="244" height="244" alt="TestFlight"><a href="${join}">${t('打开 TestFlight','Open TestFlight')} ${icon('arrow-up-right')}</a><button class="close" aria-label="${t('关闭','Close')}">${icon('x')}</button></dialog>
</body></html>`
}
mkdirSync('dist/en',{recursive:true})
mkdirSync('dist/landing',{recursive:true})
for(const [lang,path] of [['zh','dist/index.html'],['en','dist/en/index.html']]){
  const html=page(lang)
  // Validate the public links embedded in clipboard instructions as well as visible media.
  for(const [,file] of html.matchAll(/\/landing\/([\w./-]+\.(?:webp|jpg|png|svg|json))/g)){
    const source=file.startsWith('examples/')?file:'assets/'+file
    if(!existsSync(source)) throw Error(`Missing landing page file: ${source}`)
  }
  writeFileSync(path,html)
}
cpSync('assets','dist/landing',{recursive:true})
cpSync('examples','dist/landing/examples',{recursive:true})
for(const name of ['site.css','site.js','preview.md'])cpSync(name,'dist/landing/'+name)
writeFileSync('dist/robots.txt',`User-agent: *\nDisallow: /api/\nDisallow: /s/\nSitemap: ${base}/sitemap.xml\n`)
writeFileSync('dist/sitemap.xml',`<?xml version="1.0" encoding="UTF-8"?><urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9"><url><loc>${base}/</loc></url><url><loc>${base}/en/</loc></url></urlset>`)
