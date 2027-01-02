// 聊天和 Telegram 互通 in a real browser (docs/TELEGRAM_DESIGN.md), with Telegram
// played by telegram-fake.cjs. A customer finds 接 Telegram 机器人 under "+",
// pastes a bot's key and is connected; the key is nowhere on the page. Somebody
// who opens the link made for them is among the chats, somebody who found the
// bot is in 陌生消息; an answer arrives at Telegram and says so, a picture comes
// in, words sent are taken back, someone who blocked the bot is said so and the
// words stay. The platform's admin puts in the manager bot's key: a store then
// makes its bot with one tap. Who writes to it is in 客户消息, is answered with
// a name of the staff recorded, and is matched to their orders once they open
// the store's link and sign in. The admin sees the bots and the report and
// stops one, and its owner is told.
// Usage: BASE_URL=http://localhost:8080 node e2e/telegram.cjs
//   (needs seed data, OTP_DEV_ECHO=true and the API with TELEGRAM_API=http://127.0.0.1:8099)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')
const { fakeTelegram } = require('./telegram-fake.cjs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const tg = await fakeTelegram()
const browser = await chromium.launch()
const errors = []
async function open(viewport = { width: 390, height: 844 }, storageState) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: viewport.width > 1000 ? 1 : 2, storageState })
  const page = await ctx.newPage()
  page.setDefaultTimeout(Number(process.env.E2E_WAIT) || 30000)
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|EventSource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept(d.type() === 'prompt' ? '群发广告' : undefined)) // why a bot is stopped
  return page
}
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const tid = (id) => `[data-testid=${id}]`
const until = async (what, ok, ms = 20000) => { for (const end = Date.now() + ms; ;) { const v = await ok(); if (v) return v; if (Date.now() > end) throw new Error('not in time: ' + what); await new Promise(r => setTimeout(r, 200)) } }
const phone = () => '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
const stamp = String(Date.now()).slice(-6)
async function customer(next = '/messages', viewport) {
  const p = await open(viewport)
  await p.goto(BASE + '/account/login?next=' + encodeURIComponent(next))
  await p.fill(tid('login-phone'), phone())
  await p.check(tid('login-agree'))
  await p.click(tid('login-send'))
  await p.waitForURL(u => u.pathname === next)
  return p
}
async function staff(user, at = '/login') {
  const p = await open({ width: 1700, height: 960 })
  await p.goto(BASE + at)
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', 'demo1234')
  await p.click('button.primary')
  await p.waitForURL(u => !/\/login$/.test(u.pathname))
  return p
}
const row = (page, name) => page.locator(`${tid('inbox-list')} a:has-text("${name}"), ${tid('inbox-list')} button:has-text("${name}")`).first()
const msg = (page, text) => page.locator(`${tid('tele-msg')}:has-text("${text}")`)
async function say(page, text) { await page.fill(tid('tele-input'), text); await page.click(tid('tele-send')) }

try {

// ---- a customer connects a bot of their own by its key ----
const ann = await customer()
const bot = tg.bot(`ann${stamp}_bot`, { name: '安安的小助手' })
await ann.click(tid('inbox-plus'))
await ann.click(tid('inbox-plus-telegram'))
await ann.waitForURL(u => u.pathname === '/me/telegram')
await ann.waitForSelector(tid('tele-bot-have'))
await shot(ann, 'tg-01-intro')
await ann.click(tid('tele-bot-have'))
await ann.fill(tid('tele-bot-key-in'), '12345:wrong')
await ann.click(tid('tele-bot-key-go'))
await ann.waitForSelector(tid('tele-bot-error'))
await ann.fill(tid('tele-bot-key-in'), bot.token)
await ann.click(tid('tele-bot-key-go'))
await ann.waitForSelector(tid('tele-bot-found'))
await shot(ann, 'tg-02-key')
await ann.click(tid('tele-bot-key-go'))
await ann.waitForSelector(`${tid('tele-bot')}[data-state=on]`)
expect(!(await ann.content()).includes(bot.token), 'the key does not come back to the page')
await shot(ann, 'tg-03-connected')
step('接 Telegram 机器人 under "+": a wrong key is refused, a good one connects the bot')

// ---- a link for one person, and somebody who found the bot ----
await ann.click(tid('tele-bot-invite'))
await ann.fill(tid('tele-link-remark'), '房东 Maria')
await ann.click(tid('tele-link-make'))
const link = await ann.locator(tid('tele-link-made')).getAttribute('data-url')
await shot(ann, 'tg-04-links')
expect(link.startsWith(`https://t.me/${bot.username}?start=`), 'the link opens the bot: ' + link)
const maria = tg.user('Maria Santos', 'maria_s'), bob = tg.user('Bob', 'bob_k')
maria.write(bot, '/start ' + new URL(link).searchParams.get('start'))
maria.write(bot, 'Hi! The aircon man comes tomorrow at 10')
bob.write(bot, '/start')
bob.write(bot, 'hello, want to earn money?')
const hello = await until('the greeting at Telegram', () => tg.sent(bot, maria)[0])
expect(/\/delete/.test(hello.text), 'the greeting says how to delete what they sent: ' + hello.text)
await ann.goto(BASE + '/messages')
await ann.waitForSelector(tid('inbox-strangers'))
await ann.locator('text=房东 Maria').first().waitFor()
expect(!(await ann.locator(tid('inbox-list')).innerText().catch(() => '')).includes('earn money'), 'who found the bot is not among the chats')
await shot(ann, 'tg-05-inbox')
step('who opens the link made for them is among the chats under the name given, who found the bot is in 陌生消息')

// ---- talking ----
await ann.locator('text=房东 Maria').first().click()
await ann.waitForURL(u => /^\/me\/telegram\/\d+$/.test(u.pathname))
await msg(ann, 'aircon man').waitFor()
await say(ann, '好的，我十点在家')
await until('the answer at Telegram', () => tg.sent(bot, maria).some(x => x.text === '好的，我十点在家'))
await msg(ann, '我十点在家').locator(tid('tele-sent')).waitFor()
const picture = await ann.screenshot({ clip: { x: 0, y: 0, width: 320, height: 240 } })
maria.photo(bot, picture, 'This is the unit')
await ann.locator(tid('tele-image')).waitFor()
await ann.setInputFiles(tid('tele-file-in'), { name: 'door.png', mimeType: 'image/png', buffer: picture })
await ann.click(tid('photo-go'))
await until('the picture at Telegram', () => tg.sent(bot, maria).some(x => x.method === 'sendPhoto'))
await ann.locator(tid('tele-image')).nth(1).waitFor()
await ann.waitForTimeout(500)
await shot(ann, 'tg-06-chat')
await ann.click(tid('tele-info'))
await ann.waitForSelector(tid('tele-about'))
await ann.waitForTimeout(300)
await shot(ann, 'tg-07-about')
await ann.goBack()
tg.bar(maria)
await say(ann, '明天见')
await ann.waitForSelector(tid('tele-failed'))
await shot(ann, 'tg-08-failed')
step('an answer arrives and says so, pictures come in and go out, and words that cannot arrive stay with the reason')

// ---- who found the bot: taken or not ----
await ann.goto(BASE + '/messages')
await ann.click(tid('inbox-strangers'))
await ann.locator(tid('stranger-tele')).first().waitFor()
await ann.waitForTimeout(300)
await shot(ann, 'tg-09-strangers')
await ann.locator(`${tid('stranger-tele')}:has-text("Bob")`).click()
await ann.waitForSelector(tid('tele-stranger'))
await shot(ann, 'tg-10-stranger')
await ann.click(tid('tele-take'))
await ann.waitForSelector(tid('tele-stranger'), { state: 'detached' })
await say(ann, '你是哪位')
await until('the answer to Bob', () => tg.sent(bot, bob).some(x => x.text === '你是哪位'))
const mine = msg(ann, '你是哪位')
await mine.locator(tid('tele-sent')).waitFor()
await mine.hover()
await mine.locator(tid('msg-more')).click({ force: true })
await shot(ann, 'tg-11-menu')
await ann.locator('text=撤回').first().click()
await ann.waitForSelector(tid('tele-recalled'))
await until('the deletion at Telegram', () => tg.sent(bot, bob).some(x => x.method === 'deleteMessage'))
await ann.goto(BASE + '/messages')
await ann.locator('text=Bob').first().waitFor()
step('who found the bot is asked about first; taken, they are among the chats; words taken back are deleted at Telegram')

// ---- the platform: the manager bot's key ----
const admin = await staff('admin', '/admin/login')
await admin.click(tid('nav-telegram')).catch(async () => { await admin.goto(BASE + '/admin/telegram') })
await admin.waitForSelector(tid('tele-adm-manager'))
await shot(admin, 'tg-20-admin')
const manager = tg.bot(`hippo${stamp}_bot`, { name: '河马助手', manager: true })
await admin.fill(tid('tele-adm-key'), manager.token)
await admin.click(tid('tele-adm-key-go'))
await admin.locator(`text=@${manager.username}`).first().waitFor()
await shot(admin, 'tg-21-admin-manager')
step('the platform puts in the key of its manager bot')

// ---- a store makes its bot with one tap ----
const desk = await staff('owner1')
await desk.goto(BASE + '/merchant/messages')
await desk.click(tid('chat-telegram'))
await desk.waitForURL(u => u.pathname === '/merchant/telegram')
await desk.locator(`${tid('tele-bot-make')}, ${tid('tele-bot-drop')}`).first().waitFor()
if (await desk.locator(tid('tele-bot-drop')).count()) await desk.click(tid('tele-bot-drop')) // left by a run that broke off
await desk.waitForSelector(tid('tele-bot-make'))
await desk.waitForTimeout(300)
await shot(desk, 'tg-30-store-intro')
await desk.click(tid('tele-bot-make'))
await desk.waitForSelector(tid('tele-bot-make-qr'))
await shot(desk, 'tg-31-store-making')
const go = await desk.locator(tid('tele-bot-open')).getAttribute('href')
const owner = tg.user('Owner', 'owner_one', 'zh-hans'), shop = tg.bot(`makati${stamp}_bot`, { name: 'Makati 店' })
owner.write(manager, '/start ' + (new URL(go).searchParams.get('start') || ''))
await until('the manager bot answers', () => tg.sent(manager, owner).length)
owner.makes(manager, shop)
await desk.waitForSelector(`${tid('tele-bot')}[data-state=on]`)
await desk.waitForTimeout(500)
await shot(desk, 'tg-32-store-connected')
step('a store makes its bot with one tap in the manager bot')

// ---- a customer of the store on Telegram ----
const leo = tg.user('Leo Cruz', `leo_${stamp}`)
leo.write(shop, '/start')
leo.write(shop, 'Do you deliver to Poblacion?')
await desk.goto(BASE + '/merchant/messages')
const leos = desk.locator(`${tid('desk-tele-row')}:has-text("@${leo.username}")`)
await leos.waitFor()
await leos.click()
await msg(desk, 'Poblacion').waitFor()
await desk.waitForTimeout(500)
await shot(desk, 'tg-33-desk')
await say(desk, 'Yes, 30 minutes')
await until('the store’s answer', () => tg.sent(shop, leo).some(x => x.text === 'Yes, 30 minutes'))
await desk.click(tid('tele-send-link'))
const offered = await until('the store’s link', () => tg.sent(shop, leo).map(x => /\/tg\/link\/\w+/.exec(JSON.stringify(x))?.[0]).find(Boolean))
await shot(desk, 'tg-34-desk-link')
const cus = await customer(offered)
await cus.waitForSelector(tid('tele-link-yes'))
await shot(cus, 'tg-35-link')
await cus.click(tid('tele-link-yes'))
await cus.waitForSelector(tid('tele-link-store'))
await desk.waitForSelector(tid('tele-linked'))
await desk.waitForTimeout(500)
await shot(desk, 'tg-36-desk-linked')
step('a customer on Telegram is in 客户消息, answered there, and matched once they open the store’s link')

// ---- on a computer: beside the list ----
const wide = await open({ width: 1700, height: 960 }, await ann.context().storageState())
await wide.goto(BASE + '/messages')
await wide.locator('text=房东 Maria').first().click()
await wide.waitForSelector(tid('tele-chat'))
await msg(wide, 'aircon man').waitFor()
await wide.waitForSelector(tid('tele-about')) // open by itself where there is room
await wide.waitForTimeout(500)
await shot(wide, 'tg-40-wide')
await wide.goto(BASE + '/me/telegram')
await wide.waitForSelector(`${tid('tele-bot')}[data-state=on]`)
await wide.waitForTimeout(500)
await shot(wide, 'tg-42-wide-bot')
await wide.goto(BASE + '/me/telegram/links')
await wide.waitForSelector(tid('tele-link-qr'))
await wide.waitForTimeout(500)
await shot(wide, 'tg-43-wide-links')
step('on a computer the chat and what is known of them open beside the list')

// ---- a report, and the platform stops a bot ----
await wide.goto(BASE + '/messages')
await wide.locator('text=Bob').first().click()
await wide.waitForSelector(tid('tele-chat'))
await wide.click(tid('tele-report'))
await wide.waitForSelector(tid('chat-report'))
await wide.waitForTimeout(300)
await shot(wide, 'tg-44-report')
await wide.check(tid('chat-report-spam'))
await wide.click(tid('chat-report-send'))
await wide.waitForSelector(tid('tele-about-note'))
await admin.goto(BASE + '/admin/telegram')
await admin.click(tid('tele-adm-tab-reports'))
await admin.locator(tid('tele-adm-report')).first().waitFor()
await admin.waitForTimeout(300)
await shot(admin, 'tg-50-admin-reports')
await admin.locator(`${tid('tele-adm-report')}:has-text("earn money") ${tid('tele-adm-ban')}`).first().click()
await admin.waitForSelector(tid('tele-adm-note'))
await admin.click(tid('tele-adm-tab-bots'))
await admin.fill(tid('tele-adm-q'), bot.username)
const theirs = admin.locator(`${tid('tele-adm-bot')}:has-text("${bot.username}")`)
await theirs.waitFor()
await shot(admin, 'tg-51-admin-bots')
await theirs.locator(tid('tele-adm-stop')).click()
await admin.locator(`${tid('tele-adm-bot')}[data-state=stopped]`).first().waitFor()
await ann.goto(BASE + '/messages')
await ann.waitForSelector(tid('inbox-telegram-bad'))
await shot(ann, 'tg-52-stopped')
await ann.click(tid('inbox-telegram-bad'))
await ann.waitForSelector(tid('tele-bot-stopped'))
await shot(ann, 'tg-53-stopped')
step('a report shows the platform what was written and bans the writer; a bot is stopped and its owner told')

// ---- everything put back ----
await admin.click(tid('tele-adm-tab-set'))
await admin.click(tid('tele-adm-manager-off'))
await admin.waitForSelector(`${tid('tele-adm-manager')}[data-on=false]`)
await desk.goto(BASE + '/merchant/telegram')
await desk.click(tid('tele-bot-drop'))
await desk.waitForSelector(`${tid('tele-bot')}[data-state=none]`)
await desk.goto(BASE + '/merchant/messages')
await leos.click()
await desk.waitForSelector(tid('tele-stop'))
await shot(desk, 'tg-54-desk-off')
step('a store takes its bot off: the chats stay and can be read')

} catch (e) { // what each page showed then
  for (const [i, p] of browser.contexts().flatMap(c => c.pages()).entries()) { console.error(p.url()); await shot(p, `tg-fail-${i}`).catch(() => {}) }
  throw e
} finally { await browser.close(); tg.end() }
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }

})().catch(e => { console.error(e); process.exit(1) })
