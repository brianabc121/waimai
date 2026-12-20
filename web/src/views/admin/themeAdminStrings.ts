// Texts of the platform's 店铺模板 pages, [zh, en] (docs/STORE_THEME_DESIGN.md
// §8.5, §8.6, §10, §17.11): the templates of the build, one template's
// review (its checks' report, the screenshot wall, the six things a person
// looks at), its trial stores, listing and blocking.
import { extend } from '../../i18n'

extend({
  'ad.th.g': ['店铺模板', 'Store templates'],
  'ad.th.nav': ['模板审核', 'Template review'],
  'ad.th.lead': ['模板的代码合并进来以后，要在这里审核、挑几家店试用、上架，店才用得上。停用的模板，用它的店马上退回经典外卖。',
    'Once a template’s code is merged it is reviewed here, tried at a few stores and listed before stores can use it. Blocking one sends the stores using it back to Classic at once.'],
  'ad.th.col.theme': ['模板', 'Template'], 'ad.th.col.version': ['版本', 'Version'], 'ad.th.col.state': ['状态', 'State'],
  'ad.th.col.review': ['这一版的审核', 'This version’s review'], 'ad.th.col.stores': ['在用的店', 'Stores using it'],
  'ad.th.listed_v': ['上架的是 {v}', '{v} listed'],
  'ad.th.st.new': ['待审核', 'Waiting'], 'ad.th.st.trial': ['试用中 · {n} 家', 'On trial · {n}'], 'ad.th.st.listed': ['已上架', 'Listed'],
  'ad.th.st.blocked': ['已停用', 'Blocked'], 'ad.th.st.dev': ['开发中', 'Being made'],
  'ad.th.rv.waiting': ['没审', 'Not reviewed'], 'ad.th.rv.passed': ['已通过', 'Passed'], 'ad.th.rv.returned': ['已退回', 'Returned'],
  'ad.th.rv.recheck': ['新版本待复核', 'New version to look over'],
  'ad.th.rep.none': ['没传报告', 'No report'], 'ad.th.rep.ok': ['检查全过', 'Checks passed'], 'ad.th.rep.bad': ['检查没过', 'Checks failed'],
  'ad.th.dev_hint': ['只在开了 THEME_DEV 的测试服务器上给店用，写好登记到平台模板以后才来这里审核', 'Offered on THEME_DEV test servers only; reviewed here once it is registered as one of the platform’s'],
  'ad.th.open': ['查看', 'Open'], 'ad.th.none': ['没有模板', 'No templates'],

  // one template
  'ad.th.back': ['← 全部模板', '← All templates'],
  'ad.th.by': ['{a} · 适合 {f}', '{a} · for {f}'],
  'ad.th.list': ['上架', 'List'], 'ad.th.list_q': ['上架以后所有店的模板市场都能看到“{n}”。确定上架？', 'Every store’s market will show “{n}”. List it?'],
  'ad.th.list_need': ['这一版审核通过以后才能上架', 'List it once this version has passed review'],
  'ad.th.block': ['停用', 'Block'], 'ad.th.block_q': ['停用的原因（店主看不到，记在操作日志里）', 'Why block it (kept in the audit log, owners do not see it)'],
  'ad.th.block_hint': ['停用以后，用它的 {n} 家店马上退回经典外卖，店主的设置留着，解除停用就回来。', 'The {n} stores using it go back to Classic at once; their settings are kept for when it is unblocked.'],
  'ad.th.unblock': ['解除停用', 'Unblock'], 'ad.th.blocked': ['已停用：{r}', 'Blocked: {r}'],
  'ad.th.classic': ['经典外卖是所有模板退回的地方，不能停用', 'Classic is what every template falls back on and cannot be blocked'],
  'ad.th.done.list': ['已上架', 'Listed'], 'ad.th.done.block': ['已停用', 'Blocked'], 'ad.th.done.unblock': ['已解除停用', 'Unblocked'],
  'ad.th.done.report': ['报告已保存：{n} 张截图', 'Report kept: {n} screenshots'], 'ad.th.done.pass': ['这一版已通过', 'This version passed'],
  'ad.th.done.return': ['这一版已退回', 'This version was returned'], 'ad.th.done.trial': ['已加入试用', 'Added to the trial'],
  'ad.th.done.trial_end': ['已移出试用', 'Taken off the trial'],

  // step 1: the report
  'ad.th.s1': ['① 自动检查报告', '① The automatic checks'],
  'ad.th.s1_hint': ['上传这一版完整跑过的报告：GitHub 上这次 CI 的附件 theme-report（zip），或者本机 make theme-check 的 web/theme-report 文件夹打包。', 'Upload this version’s full run: the theme-report artifact of its CI run (a zip), or web/theme-report from make theme-check, zipped.'],
  'ad.th.upload': ['上传报告（zip）', 'Upload the report (zip)'], 'ad.th.upload_again': ['重新上传', 'Upload again'],
  'ad.th.rep_at': ['{at} 跑的 · {n} 个页面', 'run {at} · {n} pages'],
  'ad.th.rep_pass': ['全部必须项都过了', 'Every rule that must pass passed'], 'ad.th.rep_fail': ['有 {n} 条必须项没过：不能通过审核', '{n} rules that must pass did not: it cannot pass review'],
  'ad.th.findings': ['没过的', 'What failed'], 'ad.th.notes': ['建议改的（不挡上架）', 'Suggestions (do not stop listing)'],
  'ad.th.where.file': ['文件', 'files'],
  'ad.th.q.title': ['质量分（MB9，模拟 4G 手机和电脑）', 'Quality (MB9, a 4G phone and a desktop)'],
  'ad.th.q.device': ['设备', 'Device'], 'ad.th.q.mobile': ['手机', 'Phone'], 'ad.th.q.desktop': ['电脑', 'Desktop'],
  'ad.th.q.perf': ['性能', 'Performance'], 'ad.th.q.a11y': ['无障碍', 'Accessibility'], 'ad.th.q.bp': ['最佳做法', 'Best practices'],
  'ad.th.q.lcp': ['最大内容', 'LCP'], 'ad.th.q.cls': ['布局跳动', 'CLS'], 'ad.th.q.classic': ['经典', 'Classic'],
  'ad.th.q.none': ['这份报告没量质量分（跑的时候加了 --no-lighthouse）', 'This report has no quality scores (run with --no-lighthouse)'],

  // step 2: the wall
  'ad.th.s2': ['② 截图墙', '② The screenshot wall'],
  'ad.th.w.all': ['全部', 'All'], 'ad.th.w.device': ['设备', 'Device'], 'ad.th.w.store': ['测试店', 'Test store'], 'ad.th.w.preset': ['配色', 'Scheme'],
  'ad.th.w.bad': ['只看有问题的', 'Only with problems'], 'ad.th.w.diff': ['显示和上一版的差异', 'Show the changes from before'],
  'ad.th.w.diff_n': ['变了 {p}%', '{p}% changed'], 'ad.th.w.none': ['没有截图', 'No screenshots'],
  'ad.th.w.phone': ['手机', 'Phone'], 'ad.th.w.tablet': ['平板', 'Tablet'], 'ad.th.w.desktop': ['电脑', 'Desktop'], 'ad.th.w.blocks': ['区块全开', 'all blocks on'],

  // step 3: a person's look
  'ad.th.s3': ['③ 人工检查', '③ A person’s look'],
  'ad.th.s3_hint': ['机器查不了的六项，每项看过点“没问题”，有问题写清楚哪里不对。三条以上问题直接退回。', 'Six things a machine cannot judge: mark each fine, or write what is wrong. Three problems or more: return it.'],
  'ad.th.c.MB10': ['键盘和读屏：Tab 能走到分类、商品、加号，焦点看得见', 'Keyboard and screen readers: Tab reaches categories, goods and add buttons, focus is visible'],
  'ad.th.c.MB13': ['不碰隐私：不收集、不上报任何东西', 'Privacy: nothing collected or sent'],
  'ad.th.c.MB21': ['原创：不照搬别的平台或别家餐厅的样子、名字、图片', 'Original: not copied from another platform or restaurant'],
  'ad.th.c.MB22': ['不误导：没有盖住平台的价格、营业状态、试单提示、机器翻译提示', 'Not misleading: the platform’s prices, state, test-order and machine-translation notes are not covered'],
  'ad.th.c.MB23': ['文案得体，没有错别字，几种主要语言看过', 'The words read well, no typos, the main languages looked at'],
  'ad.th.c.MB24': ['名字 2–4 个字，不带“官方”“河马”“平台”；截图是真实效果', 'Name of 2–4 characters without 官方, 河马 or 平台; the screenshot is real'],
  'ad.th.c.ok': ['没问题', 'Fine'], 'ad.th.c.problem': ['有问题', 'Problem'], 'ad.th.c.what': ['哪里不对', 'What is wrong'],
  'ad.th.note': ['审核意见（退回时写清楚改什么）', 'Note (say what to change when returning it)'],
  'ad.th.pass': ['通过', 'Pass'], 'ad.th.return': ['退回', 'Return'],
  'ad.th.three': ['已经有 {n} 条问题：直接退回，改完再来', '{n} problems already: return it to be fixed'],
  'ad.th.pass_need': ['通过要：报告全过、六项都没问题', 'To pass: the report passed and all six are fine'],
  'ad.th.reviewed': ['{who} {at} {r}', '{r} by {who}, {at}'],
  'ad.th.old': ['只能审部署包里的这一版（{v}）', 'Only the version in this build ({v}) can be reviewed'],

  // trial
  'ad.th.tr': ['试用', 'Trial'],
  'ad.th.tr_hint': ['审核通过、还没上架的模板，先给几家店用 {d} 天看数据：建议 10 家、至少 3 个行业。满 {d} 天店还能接着用，直到上架或移出试用。', 'A template that passed review is tried at a few stores for {d} days: 10 stores of 3 trades or more is a good mix. After {d} days they keep it until it is listed or they are taken off.'],
  'ad.th.tr_need': ['这一版审核通过以后才能试用', 'Try it once this version has passed review'],
  'ad.th.tr_listed': ['已经上架，所有店都能用，不用试用了', 'Listed: every store has it, no trial needed'],
  'ad.th.tr_none': ['还没有试用的店', 'No store is trying it'],
  'ad.th.tr_store': ['店', 'Store'], 'ad.th.tr_trade': ['行业', 'Trade'], 'ad.th.tr_from': ['开始', 'From'], 'ad.th.tr_until': ['满 {d} 天', '{d} days on'],
  'ad.th.tr_uses': ['用上了', 'Using it'], 'ad.th.tr_not_yet': ['还没换', 'Not yet'],
  'ad.th.tr_end': ['移出', 'Take off'], 'ad.th.tr_end_q': ['把“{n}”移出试用？它要是在用，马上退回经典外卖。', 'Take “{n}” off the trial? If it uses the template it goes back to Classic at once.'],
  'ad.th.tr_find': ['找店（店名、商户名或网址）', 'Find stores (name, merchant or address)'],
  'ad.th.tr_add': ['加入试用（{n} 家）', 'Add to the trial ({n})'],
  'ad.th.tr_unfit': ['卖的东西不合适', 'Sells what it is not for'], 'ad.th.tr_on': ['在试用', 'On trial'],
  'ad.th.tr_mix': ['已选 {n} 家、{t} 个行业', '{n} stores of {t} trades picked'],

  // versions
  'ad.th.versions': ['版本记录', 'Versions'], 'ad.th.v.seen': ['{at} 进的部署包', 'in the build since {at}'],
  'ad.th.v.live': ['部署包里的', 'In this build'],

  // since it went live (§9, §17.13)
  'ad.th.col.week': ['近 7 天', 'Last 7 days'],
  'ad.th.wk.opens': ['打开 {n} 次', '{n} opens'], 'ad.th.wk.bad': ['出错 {p}', '{p} broke'],
  'ad.th.wk.conv': ['加购后去结算 {p}', '{p} cart to checkout'], 'ad.th.wk.p75': ['首屏 {s}', 'first screen {s}'],
  'ad.th.wk.none': ['还没有人打开', 'Not opened yet'],
  'ad.th.auto': ['自动停用', 'Blocked by the watch'],
  'ad.th.al.title': ['提醒', 'Alerts'],
  'ad.th.al.blocked': ['{n} {v} 自动停用：{o} 次打开里 {b} 次出错换成了经典（{p}），{s} 家店退回经典，店主都通知了',
    '{n} {v} blocked by the watch: {b} of {o} opens broke and showed Classic ({p}); {s} stores back on Classic, their owners told'],
  'ad.th.al.conversion': ['{n} 加购后去结算 {p}，上周同一小时 {w}，低了 {d}%（只提醒，没有停用）',
    '{n}: {p} went from the cart to checkout, {w} the same hour a week before, {d}% less (told, not blocked)'],
  'ad.th.al.read': ['知道了', 'Got it'], 'ad.th.al.hour': ['{h} 那个小时', 'the hour of {h}'],
  'ad.th.live': ['上线以后', 'Since it went live'],
  'ad.th.live_hint': ['店铺页按模板统计每次打开：出错换成了经典、加购、去结算、首屏多久出来（不记顾客是谁）。打开满 200 次、出错超过 1% 自动停用并通知店主；加购后去结算比上周同一小时低 30% 以上只提醒。',
    'Each opening of a store page counts for its template: broken and shown as Classic, something added, gone to checkout, how long the first screen took (nothing on the guest). 200 opens with more than 1% broken block it and tell the owners; 30% fewer going from the cart to checkout than the same hour a week before is told only.'],
  'ad.th.d.day': ['日期（UTC）', 'Day (UTC)'], 'ad.th.d.opens': ['打开', 'Opens'], 'ad.th.d.bad': ['出错', 'Broke'],
  'ad.th.d.conv': ['加购 → 去结算', 'Cart → checkout'], 'ad.th.d.p75': ['首屏 p75', 'First screen p75'],
  'ad.th.d.none': ['近 7 天还没有人打开', 'Not opened in the last 7 days'],
})
