// Telegram played on this machine, for the browser tests (docs/TELEGRAM_DESIGN.md): the part of its Bot API the
// server uses. The server under test runs with TELEGRAM_API=http://127.0.0.1:8099 (scripts/check/e2e.sh, ci.yml), so
// one script uses it at a time. Not a test by itself.
//   const tg = await fakeTelegram()
//   const bot = tg.bot('ann_bot', { name: '安安' })     a new bot: bot.token, as BotFather would give it
//   const maria = tg.user('Maria', 'maria_m')
//   maria.write(bot, '你好')                            she writes to it; also { photo: buffer }, '/start code'
//   tg.sent(bot)                                        what the bot sent, oldest first: { method, to, text, caption, … }
//   tg.bar(maria)                                       she blocks every bot
const http = require('node:http')

async function fakeTelegram(port = 8099) {
  let next = 1000
  const bots = new Map(), files = new Map(), barred = new Set(), said = []
  const waiting = new Set() // requests for messages that stay open
  const wake = () => { for (const w of [...waiting]) w() }
  const put = (bot, u) => { bot.updates.push({ update_id: ++next, ...u }); wake() }

  function form(type, body) {
    const edge = /boundary=(?:"([^"]+)"|([^;]+))/.exec(type), out = {}
    for (const part of body.toString('latin1').split('--' + (edge[1] || edge[2]))) {
      const name = /name="([^"]*)"/.exec(part), at = part.indexOf('\r\n\r\n')
      if (!name || at < 0) continue
      const v = part.slice(at + 4).replace(/\r\n$/, '')
      out[name[1]] = /filename="/.test(part.slice(0, at)) ? { size: v.length } : Buffer.from(v, 'latin1').toString('utf8')
    }
    return out
  }
  function answer(bot, method, p, res) {
    const say = (code, v) => { res.writeHead(code, { 'Content-Type': 'application/json' }); res.end(JSON.stringify(v)) }
    const ok = result => say(200, { ok: true, result }), refuse = (code, description) => say(code, { ok: false, error_code: code, description })
    if (!bot || bot.gone) return refuse(401, 'Unauthorized')
    if (/^(getMe)$/.test(method)) return ok({ id: bot.id, is_bot: true, first_name: bot.name, username: bot.username, can_manage_bots: !!bot.manager })
    if (method === 'getWebhookInfo') return ok({ url: '' })
    if (method === 'getUpdates') {
      const give = () => { bot.updates = bot.updates.filter(u => u.update_id >= (p.offset || 0)); return bot.updates }
      if (give().length || !p.timeout) return ok(give())
      const end = () => { waiting.delete(look); clearTimeout(late); ok(give()) }
      const look = () => { if (give().length) end() }, late = setTimeout(end, Math.min(p.timeout, 25) * 1000)
      waiting.add(look)
      res.on('close', () => { waiting.delete(look); clearTimeout(late) })
      return
    }
    if (method === 'getFile') return files.has(p.file_id) ? ok({ file_id: p.file_id, file_size: files.get(p.file_id).length, file_path: p.file_id }) : refuse(400, 'Bad Request: wrong file_id')
    if (method === 'getManagedBotToken') { const b = [...bots.values()].find(x => x.id === p.user_id); return b ? ok(b.token) : refuse(400, 'Bad Request: bot not found') }
    if (/^send|^copy/.test(method) && method !== 'sendChatAction') {
      if (barred.has(String(p.chat_id))) return refuse(403, 'Forbidden: bot was blocked by the user')
      const message_id = ++next
      said.push({ bot: bot.username, method, to: Number(p.chat_id), id: message_id, ...p })
      return ok({ message_id })
    }
    if (method !== 'sendChatAction') said.push({ bot: bot.username, method, to: Number(p.chat_id) || 0, ...p })
    ok(true)
  }
  const server = http.createServer((req, res) => {
    const file = /^\/file\/bot[^/]+\/(.+)$/.exec(req.url)
    if (file) { const b = files.get(file[1]); res.writeHead(b ? 200 : 404); return res.end(b) }
    const m = /^\/bot([^/]+)\/(\w+)/.exec(req.url), parts = []
    req.on('data', c => parts.push(c))
    req.on('end', () => {
      if (!m) { res.writeHead(404); return res.end() }
      const body = Buffer.concat(parts), type = req.headers['content-type'] || ''
      answer(bots.get(decodeURIComponent(m[1])), m[2], !body.length ? {} : type.startsWith('multipart/') ? form(type, body) : JSON.parse(body), res)
    })
  })
  await new Promise((done, fail) => { server.once('error', fail); server.listen(port, '127.0.0.1', done) })

  return {
    bot(username, { name = username, manager = false } = {}) {
      const id = Date.now() * 10 + ++next % 10
      const b = { id, username, name, manager, token: `${id}:${'Ab3_-'.repeat(7)}`, updates: [], gone: false }
      bots.set(b.token, b)
      return b
    },
    user(first_name, username, language_code = 'en') {
      const id = 7e9 + Date.now() % 1e8 * 10 + ++next % 10
      const from = { id, is_bot: false, first_name, username, language_code }, chat = { id, type: 'private', first_name, username }
      const message = (bot, m) => { const message_id = ++next; put(bot, { message: { message_id, from, chat, date: Math.floor(Date.now() / 1000), ...m } }); return message_id }
      return {
        id, name: first_name, username,
        write: (bot, text, more = {}) => message(bot, { text, ...more }),
        photo(bot, data, caption) {
          const file_id = `photo${++next}`
          files.set(file_id, data)
          return message(bot, { photo: [{ file_id, file_size: data.length, width: 320, height: 240 }], caption })
        },
        edit: (bot, message_id, text) => put(bot, { edited_message: { message_id, from, chat, date: Math.floor(Date.now() / 1000), edit_date: Math.floor(Date.now() / 1000) + 1, text } }),
        // made a bot with the manager bot's link (one tap)
        makes: (manager, bot) => put(manager, { managed_bot: { user: from, bot: { id: bot.id, is_bot: true, first_name: bot.name, username: bot.username } } }),
      }
    },
    sent: (bot, to) => said.filter(x => x.bot === bot.username && (!to || x.to === to.id)),
    bar: who => barred.add(String(who.id)),
    end: () => { server.closeAllConnections?.(); server.close() },
  }
}
module.exports = { fakeTelegram }
