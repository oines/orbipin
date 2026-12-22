export function content(lang) {
  const t = (zh,en) => lang === 'zh' ? zh : en
  const gallery = [
    ['garden','dev',t('GitHub 绿墙','GitHub contributions'),
      t('给我做一个 GitHub 贡献日历。用绿色深浅表示最近 14 周的贡献次数，显示年度贡献、当前和最长连续天数，加一个刷新按钮。','Build a GitHub widget with a 14-week green contribution graph, contributions this year, current and longest streaks, and a refresh button.')],
    ['schedule','daily',t('下一节课','Next class'),
      t('把下一节课放到主屏幕。突出课程名称和教室，再列出上课和下课时间。','Put my next class on the Home Screen. Highlight the subject and room, with start and finish times.')],
    ['uptime','dev',t('网站监控','Site monitor'),
      t('做一个深色小组件，显示我的博客是否在线，用一排短柱表示过去 24 小时每小时的状态，并标出可用率。','Make a dark widget showing whether my blog is online. Add a bar for each of the past 24 hours and show overall uptime.')],
    ['rain','daily',t('未来六小时降雨','Rain forecast'),
      t('做一个降雨小组件。用大字显示现在的降雨概率，用紫色柱状图画出未来六小时的变化。','Create a rain widget with the current probability in large type and a purple bar chart for the next six hours.')],
    ['ci-running','dev',t('CI 构建进度','GitHub Actions'),
      t('用灵动岛和锁屏实时活动跟踪 GitHub Actions。显示项目、当前步骤、任务进度和查看日志的入口。','Show my GitHub Actions run in the Dynamic Island and on the Lock Screen. Include the project, current step, job count and a link to logs.')],
    ['run','personal',t('每周跑量','Weekly mileage'),
      t('做一个本周跑量小组件，用公里显示累计里程，配一张从周一到周日的柱状图。','Build a running widget showing total kilometers this week and a daily bar chart from Monday to Sunday.')],
    ['network','dev',t('网络延迟','Network latency'),
      t('帮我做一张深色网络监测卡片，用毫秒显示东京节点的当前延迟，下面画一条最近的趋势线。','Create a dark network monitor showing latency to Tokyo in milliseconds with a small trend line.')],
    ['rail','daily',t('地铁到站','Next train'),
      t('帮我做一个通勤小组件。显示地铁线路、始发站、目的地、下一班还有几分钟，以及预计乘车时间。','Make a commute widget with the metro line, departure and arrival stations, minutes until the next train, and travel time.')],
    ['reading','personal',t('阅读进度','Reading goal'),
      t('我的年度阅读目标是 24 本书。做个小组件，显示已读数量、进度条和完成百分比。','My reading goal is 24 books this year. Make a widget showing books read, a progress bar and percentage complete.')],
    ['coffee','personal',t('咖啡计数器','Coffee counter'),
      t('记录每天喝了几杯咖啡。给我一个带咖啡图标的小组件和一个「再来一杯」按钮，能一键加一。','Count my daily coffees with a cup icon, a large count and an Add a cup button.')],
  ].map(([id,category,title,prompt])=>({id,category,title,prompt}))
  return {
    t, gallery,
    nav:[['demo',t('互动演示','Demo')],['gallery',t('作品库','Gallery')],['iphone',t('iPhone 联动','On iPhone')],['start',t('使用指南','Get started')]],
    steps:[
      t('把我的 GitHub 贡献放到桌面上。','Put my GitHub contributions on my Home Screen.'),
      t('换成大号绿墙，加上连续天数和刷新按钮。','Make it larger. Add my streaks and a refresh button.'),
      t('再帮我盯着 CI，失败时提醒我。','Watch my CI runs, too. Let me know if a build fails.')
    ],
    categories:[['all',t('全部','All')],['dev',t('开发','Developer')],['daily',t('日常','Everyday')],['personal',t('习惯','Habits')]],
    features:[
      ['calendar','calendar-days',t('日历','Calendar'),t('帮我整理周二的会议，午餐就不用了。','Summarize my Tuesday meetings. Leave out lunch.')],
      ['reminder','list-checks',t('提醒事项','Reminders'),t('下午三点半，提醒我核对发布清单。','Remind me to check the build at 3:30 PM.')],
      ['alarm','alarm-clock',t('闹钟','Alarms'),t('明天早上七点半，叫我起床赶车。','Wake me at 7:30 tomorrow so I can catch my train.')],
      ['timer','timer',t('计时器','Timers'),t('我要专心写作，帮我计时 25 分钟。','Start a 25-minute timer while I write.')],
      ['location-plus','map-pin',t('精准位置','Location'),t('找一家从这里步行就能到的咖啡馆。','Find me a coffee shop within walking distance.')]
    ],
    setup:[
      [t('通过 TestFlight 安装','Install with TestFlight'),t('在 iPhone 上加入公测，安装 OrbiPin，使用 Apple 账号登录。','Join the beta on your iPhone, install OrbiPin and sign in with Apple.')],
      [t('接入常用的 Agent','Connect your agent'),t('在「程序」页点 ＋ → 接入 Agent。核对权限后，把生成的私密指令发给你信任的 Agent。','In Programs, tap + → Connect an Agent. Review access and give the private prompt to an agent you trust.')],
      [t('告诉它你想做什么','Describe what you want'),t('复制一条作品指令，也可以说出自己的想法。确认预览后，让 Agent 将程序添加到你的 OrbiPin。','Start with a gallery prompt or your own idea. Check the preview, then ask your agent to add the program to OrbiPin.')]
    ],
    questions:[
      [t('哪些 Agent 可以接入？','Which agents work?'),t('选择能打开链接、读取指令并调用 HTTP 接口的 Agent，例如 Codex 或 Claude Code。只想先看图时，能运行本地命令的 Agent 就可以用示例数据生成预览。','Use an agent that can read a link and make HTTP requests, such as Codex or Claude Code. An agent that can run local commands can also preview a design with sample data before you connect.')],
      [t('需要一直开着聊天窗口吗？','Do I need to keep the chat open?'),t('程序添加后会在 OrbiPin 云端运行。定时任务和 Webhook 可以在对话结束后继续更新卡片。小组件刷新与通知送达时间会受网络和 iOS 调度影响。','Once added, programs run in the OrbiPin cloud. Schedules and webhooks can update your cards after the chat ends. Timing depends on connectivity and iOS scheduling.')],
      [t('没有 Agent，也能先试试吗？','Can I try it without an agent?'),t('可以。在登录页点「体验示例」预览布局。登录后，在「程序」页点 ＋ → 示例程序，即可添加专注计时、计数器或出门清单。','Yes. Tap Explore Examples on the welcome screen to preview layouts. Once signed in, choose Programs → + → Example Programs to try Focus timer, Counter or Before you go.')],
      [t('怎样管理 Agent 的访问权限？','How do I manage access?'),t('接入的 Agent 可以读取和修改程序与卡片。日历、提醒事项、闹钟、计时器和位置请求由你在 iPhone 上逐次确认。你可以在「设置 → Agent」撤销访问，已部署的程序可单独停用。','Connected agents can read and edit programs and cards. You review each calendar, reminder, alarm, timer or location request on your iPhone. Revoke access in Settings → Agents. Already deployed programs can be paused separately.')]
    ]
  }
}
