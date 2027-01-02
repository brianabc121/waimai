<script setup lang="ts">
// The platform's page of the bots on Telegram (docs/TELEGRAM_DESIGN.md
// HT27): where they may be used, the platform's own bot that makes them with
// a tap, how many there are and what goes wrong, and the reports. No key is
// shown, and of the conversations only the messages that were reported.
// Chinese and English, as the back office.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { ApiError, del, get, post, put } from '../../api'
import { extend, t } from '../../i18n'
import { regionName } from '../../rates'
import { teleLine, type TeleMsg } from '../../telegram'
import '../../chat' // its words: what a report is for
import { fmtDateTime } from './util'

interface Home {
  customers_on: boolean; stores_on: boolean; countries_off: string[]; manager: string; manager_bad?: boolean; hook: boolean
  customers: number; stores: number; bad: number; chats: number; in: number; out: number; failed: number; waiting: number; reports: number
}
interface Bot {
  id: number; username: string; store: boolean; owner: string; ref: string; state: string; note?: string; error?: string; error_at?: string; heard_at?: string; chats: number; since: string
}
interface Report {
  id: number; bot: string; bot_id: number; store: boolean; owner: string; tg_name: string; username?: string; banned: boolean
  reason: string; detail?: string; at: string; closed_at?: string; result?: string; messages: TeleMsg[]
}
interface Ban { id: string; name: string; at: string }

const AT = '/admin/telegram'
type Tab = 'set' | 'bots' | 'reports' | 'bans'
const tab = ref<Tab>('set'), TABS: Tab[] = ['set', 'bots', 'reports', 'bans']
const error = ref(''), note = ref(''), busy = ref(false)
const home = ref<Home | null>(null)
function told(e: unknown): string {
  if (e instanceof ApiError && ['TG_BAD_TOKEN', 'TG_UNREACHABLE', 'TG_BOT_TAKEN', 'TG_NO_MANAGE'].includes(e.code)) return t('ad.tele.e.' + e.code)
  return (e as Error).message
}
async function load() { try { home.value = await get<Home>(AT) } catch (e) { error.value = told(e) } }
async function run(fn: () => Promise<unknown>, done = ''): Promise<boolean> {
  if (busy.value) return false
  busy.value = true; error.value = note.value = ''
  let ok = false
  try { await fn(); ok = true; note.value = done } catch (e) { error.value = told(e) }
  busy.value = false
  await load()
  return ok
}
onMounted(load)

// ---- where it is on ----
const country = ref('')
const save = (p: Partial<Pick<Home, 'customers_on' | 'stores_on' | 'countries_off'>>) => run(() => put(AT, p), t('ad.tele.saved'))
async function flip(e: Event, key: 'customers_on' | 'stores_on') {
  const box = e.target as HTMLInputElement, on = box.checked
  if (!on && !confirm(t('ad.tele.off_q'))) { box.checked = true; return }
  if (!await save({ [key]: on })) box.checked = !on
}
async function addCountry() {
  const cc = country.value.trim().toUpperCase()
  if (!/^[A-Z]{2}$/.test(cc) || !home.value) { error.value = t('ad.tele.cc_bad'); return }
  if (await save({ countries_off: [...new Set([...home.value.countries_off, cc])] })) country.value = ''
}
const dropCountry = (cc: string) => save({ countries_off: home.value!.countries_off.filter(x => x !== cc) })

// ---- the platform's own bot: its key goes in and never comes back ----
const key = ref('')
async function setManager() { if (await run(() => put(AT + '/manager', { token: key.value }), t('ad.tele.m_done'))) key.value = '' }
async function dropManager() { if (confirm(t('ad.tele.m_off_q'))) await run(() => put(AT + '/manager', { token: '' }), t('ad.tele.saved')) }

// ---- the bots ----
const bots = ref<Bot[]>([]), more = ref(false), f = reactive({ what: '', q: '' })
let seq = 0, typing = 0
async function loadBots(next = false) {
  const mine = ++seq, before = next ? bots.value[bots.value.length - 1]?.id ?? 0 : 0
  try {
    const r = await get<{ bots: Bot[] }>(`${AT}/bots?what=${f.what}&q=${encodeURIComponent(f.q)}&before=${before}`)
    if (mine !== seq) return
    bots.value = before ? [...bots.value, ...r.bots] : r.bots
    more.value = r.bots.length === 50
  } catch (e) { if (mine === seq) error.value = told(e) }
}
watch(() => f.q, () => { clearTimeout(typing); typing = window.setTimeout(() => void loadBots(), 250) })
async function stop(b: Bot) {
  const going = b.state !== 'stopped' && !b.note
  let why = ''
  if (going) {
    why = (window.prompt(t('ad.tele.stop_why', { bot: '@' + b.username })) ?? '').trim()
    if (!why) return
  } else if (!confirm(t('ad.tele.go_q', { bot: '@' + b.username }))) return
  if (await run(() => post(`${AT}/bots/${b.id}/stop`, { stop: going, note: why }), t('ad.tele.saved'))) await loadBots()
}
const tone = (b: Bot) => b.state === 'on' ? (b.error ? 'warn' : 'ok') : b.state === 'paused' ? '' : 'bad'

// ---- the reports, and who is kept out ----
const reports = ref<Report[] | null>(null), closed = ref(false), bans = ref<Ban[] | null>(null)
async function loadReports() { try { reports.value = (await get<{ reports: Report[] }>(`${AT}/reports${closed.value ? '?closed=1' : ''}`)).reports } catch (e) { error.value = told(e) } }
async function loadBans() { try { bans.value = (await get<{ bans: Ban[] }>(AT + '/bans')).bans } catch (e) { error.value = told(e) } }
async function decide(r: Report, result: 'none' | 'ban') {
  if (result === 'ban' && !confirm(t('ad.tele.ban_q', { name: r.tg_name }))) return
  if (await run(() => post(`${AT}/reports/${r.id}/close`, { result }), t('ad.tele.saved'))) await loadReports()
}
async function unban(b: Ban) { if (confirm(t('ad.tele.unban_q', { name: b.name })) && await run(() => del(`${AT}/bans/${b.id}`), t('ad.tele.saved'))) await loadBans() }
watch([tab, closed, () => f.what], () => { if (tab.value === 'bots') void loadBots(); else if (tab.value === 'reports') void loadReports(); else if (tab.value === 'bans') void loadBans() })
const nums = computed(() => {
  const h = home.value
  return !h ? [] : ([['customers', h.customers], ['stores', h.stores], ['chats', h.chats], ['in', h.in], ['out', h.out], ['failed', h.failed], ['waiting', h.waiting], ['bad', h.bad]] as [string, number][])
})

extend({
  'ad.tele.tab.set': ['开关和管家机器人', 'Switches and manager bot'], 'ad.tele.tab.bots': ['机器人', 'Bots'], 'ad.tele.tab.reports': ['举报', 'Reports'], 'ad.tele.tab.bans': ['禁止的 TG 用户', 'Telegram users kept out'],
  'ad.tele.saved': ['已保存', 'Saved'],
  'ad.tele.n.customers': ['顾客的机器人', 'Customers’ bots'], 'ad.tele.n.stores': ['店铺的机器人', 'Stores’ bots'], 'ad.tele.n.chats': ['30 天内有聊的', 'Chats active in 30 days'],
  'ad.tele.n.in': ['24 小时收到', 'Received in 24 h'], 'ad.tele.n.out': ['24 小时送到', 'Delivered in 24 h'], 'ad.tele.n.failed': ['24 小时没送到', 'Not delivered in 24 h'],
  'ad.tele.n.waiting': ['正在排队发', 'Waiting to go'], 'ad.tele.n.bad': ['有问题的机器人', 'Bots with trouble'],
  'ad.tele.where': ['在哪里开放', 'Where it is on'],
  'ad.tele.where_hint': ['关掉以后，那边收发都停，已有的聊天记录还能看；对方发来的消息在 Telegram 那边最多等 24 小时。', 'Where it is off, nothing is sent or received and the chats so far stay to read. What people write meanwhile waits at Telegram for up to 24 hours.'],
  'ad.tele.customers_on': ['顾客可以接机器人', 'Customers may connect a bot'], 'ad.tele.stores_on': ['店铺可以接机器人', 'Stores may connect a bot'],
  'ad.tele.off_q': ['关掉后，已经接好的机器人马上停止收发。确定关掉？', 'Bots already connected stop sending and receiving at once. Turn it off?'],
  'ad.tele.cc': ['不开放的国家或地区', 'Countries where it is off'], 'ad.tele.cc_hint': ['当地限制 Telegram 时用。顾客看手机号的国家，店铺看店铺所在的国家。', 'For where Telegram is restricted. A customer’s country is that of the phone number, a store’s its own.'],
  'ad.tele.cc_ph': ['两位国家代码，如 VN', 'Two letters, such as VN'], 'ad.tele.cc_add': ['加上', 'Add'], 'ad.tele.cc_none': ['没有，都开放', 'None: on everywhere'],
  'ad.tele.cc_bad': ['国家代码是两个字母，如 VN', 'A country is two letters, such as VN'], 'ad.tele.cc_drop': ['重新开放 {name}', 'Turn on again in {name}'],
  'ad.tele.m': ['管家机器人', 'The manager bot'],
  'ad.tele.m_hint': ['有了它，顾客和店铺点一下就能建好自己的机器人，不用去 Telegram 里复制钥匙。没有它时，只能粘贴已有机器人的钥匙。', 'With it a customer or a store makes a bot of their own with a tap, without copying a key in Telegram. Without it they can only paste the key of a bot they have.'],
  'ad.tele.m_s1': ['在 Telegram 里打开 @BotFather，发 /newbot，起名“河马助手”，用户名要以 bot 结尾。', 'Open @BotFather on Telegram, send /newbot, name it, and give it a username that ends in bot.'],
  'ad.tele.m_s2': ['打开 BotFather 的小程序，选这个机器人，在设置里打开“Bot Management Mode”。', 'Open BotFather’s mini app, choose the bot and turn on “Bot Management Mode” in its settings.'],
  'ad.tele.m_s3': ['把 BotFather 给的钥匙粘贴到下面。钥匙加密保存，以后谁也看不到；不要发在聊天里。', 'Paste the key BotFather gave below. It is kept sealed and never shown again; do not send it in a chat.'],
  'ad.tele.m_ph': ['粘贴钥匙，如 123456789:AAE…', 'Paste the key, such as 123456789:AAE…'], 'ad.tele.m_go': ['检查并保存', 'Check and save'],
  'ad.tele.m_done': ['管家机器人已接好，一键创建可以用了', 'The manager bot is connected: bots can be made with a tap'],
  'ad.tele.m_on': ['已接好', 'Connected'], 'ad.tele.m_bad': ['钥匙失效了，请重新粘贴', 'Its key no longer works: paste it again'], 'ad.tele.m_none': ['还没有', 'None yet'],
  'ad.tele.m_change': ['换钥匙', 'Another key'], 'ad.tele.m_off': ['移除', 'Remove'], 'ad.tele.m_off_q': ['移除后不能再一键创建，已经建好的机器人不受影响。确定移除？', 'Bots can no longer be made with a tap; those already made go on. Remove it?'],
  'ad.tele.hook': ['消息由 Telegram 送到我们的网址', 'Telegram sends the messages to our address'], 'ad.tele.poll': ['没有公开网址，消息由我们去 Telegram 取（本机就是这样）', 'There is no public address: the messages are asked for (so on a local machine)'],
  'ad.tele.f.': ['全部', 'All'], 'ad.tele.f.bad': ['有问题', 'With trouble'], 'ad.tele.f.stopped': ['已停用', 'Stopped'],
  'ad.tele.q': ['机器人用户名、店铺或顾客', 'Bot username, store or customer'],
  'ad.tele.c.bot': ['机器人', 'Bot'], 'ad.tele.c.who': ['谁的', 'Whose'], 'ad.tele.c.chats': ['聊天', 'Chats'], 'ad.tele.c.heard': ['最近收到', 'Last heard'], 'ad.tele.c.state': ['状态', 'State'],
  'ad.tele.who_store': ['店铺', 'Store'], 'ad.tele.who_cust': ['顾客', 'Customer'], 'ad.tele.none': ['没有', 'None'], 'ad.tele.more': ['再看一些', 'More'],
  'ad.tele.st.on': ['正常', 'On'], 'ad.tele.st.paused': ['自己暂停了', 'Paused by its owner'], 'ad.tele.st.bad_token': ['钥匙失效', 'Key no longer works'], 'ad.tele.st.stopped': ['平台停用', 'Stopped'], 'ad.tele.st.off': ['已断开', 'Disconnected'],
  'ad.tele.stop': ['停用', 'Stop'], 'ad.tele.go': ['恢复', 'Let it go on'], 'ad.tele.stop_why': ['为什么停用 {bot}？停用后不收不发，主人也不能另接一个。', 'Why stop {bot}? Nothing comes in or goes out, and its owner cannot connect another.'],
  'ad.tele.go_q': ['恢复 {bot}？', 'Let {bot} go on?'],
  'ad.tele.rp_open': ['没处理的', 'Open'], 'ad.tele.rp_done': ['处理过的', 'Closed'], 'ad.tele.rp_by': ['{who}举报 {name}', '{name}, reported by {who}'],
  'ad.tele.rp_none': ['没有举报', 'No reports'], 'ad.tele.rp_hint': ['这里只看得到被举报的那几条消息，看不到整段聊天。', 'Only the messages that were reported are seen here, not the whole chat.'],
  'ad.tele.rp_no': ['不处理', 'Nothing to do'], 'ad.tele.rp_ban': ['禁止这个 TG 用户', 'Keep this Telegram user out'], 'ad.tele.r.none': ['没有处理', 'Nothing done'], 'ad.tele.r.ban': ['已禁止', 'Kept out'],
  'ad.tele.ban_q': ['禁止 {name}？TA 给平台上任何一个机器人发消息都不再收。', 'Keep {name} out? What they write to any bot here is no longer taken in.'],
  'ad.tele.unban': ['解除', 'Let in again'], 'ad.tele.unban_q': ['解除对 {name} 的禁止？', 'Let {name} in again?'], 'ad.tele.ban_none': ['没有禁止的人', 'Nobody is kept out'],
  'ad.tele.gone': ['（已撤回或过期）', '(recalled or expired)'],
  'ad.tele.e.TG_BAD_TOKEN': ['Telegram 不认这把钥匙，请整段复制再试', 'Telegram does not take this key. Copy all of it and try again'],
  'ad.tele.e.TG_UNREACHABLE': ['现在连不上 Telegram，过一会儿再试', 'Telegram cannot be reached now. Try again in a while'],
  'ad.tele.e.TG_BOT_TAKEN': ['这个机器人已经有人接着用，请另建一个做管家', 'Somebody here uses this bot already: make another for this'],
  'ad.tele.e.TG_NO_MANAGE': ['还没打开“Bot Management Mode”，请先按第 2 步打开', '“Bot Management Mode” is not on yet: see step 2'],
})
</script>

<template>
  <div class="adm-page adt" data-testid="admin-telegram">
    <div v-if="error" class="banner bad" data-testid="tele-adm-error">{{ error }}</div>
    <div v-if="note" class="banner ok" data-testid="tele-adm-note">{{ note }}</div>
    <div class="adt-kpis">
      <div v-for="n in nums" :key="n[0]" class="card" :class="{ hot: (n[0] === 'bad' || n[0] === 'failed') && n[1] > 0 }"><small>{{ t('ad.tele.n.' + n[0]) }}</small><b>{{ n[1] }}</b></div>
    </div>
    <div class="tabs"><button v-for="x in TABS" :key="x" :class="{ on: tab === x }" :data-testid="'tele-adm-tab-' + x" @click="tab = x">{{ t('ad.tele.tab.' + x) }}<template v-if="x === 'reports' && home?.reports">{{ ' ' + home.reports }}</template></button></div>

    <div v-if="tab === 'set' && home" class="adt-cols">
      <div class="card" data-help="tele-adm-on">
        <div class="head"><h2>{{ t('ad.tele.where') }}</h2></div>
        <label class="adt-sw"><input type="checkbox" :checked="home.customers_on" :disabled="busy" data-testid="tele-adm-customers" @change="flip($event, 'customers_on')" /> {{ t('ad.tele.customers_on') }}</label>
        <label class="adt-sw"><input type="checkbox" :checked="home.stores_on" :disabled="busy" data-testid="tele-adm-stores" @change="flip($event, 'stores_on')" /> {{ t('ad.tele.stores_on') }}</label>
        <p class="small muted">{{ t('ad.tele.where_hint') }}</p>
        <b>{{ t('ad.tele.cc') }}</b>
        <div class="row wrap">
          <span v-for="cc in home.countries_off" :key="cc" class="tag" :data-cc="cc">{{ regionName(cc) }} <button type="button" class="btn link small" :disabled="busy" :aria-label="t('ad.tele.cc_drop', { name: regionName(cc) })" @click="dropCountry(cc)">×</button></span>
          <span v-if="!home.countries_off.length" class="muted small">{{ t('ad.tele.cc_none') }}</span></div>
        <form class="row" @submit.prevent="addCountry"><input v-model="country" maxlength="2" :placeholder="t('ad.tele.cc_ph')" data-testid="tele-adm-cc" /><button class="btn small" :disabled="busy || !country.trim()" data-testid="tele-adm-cc-add">{{ t('ad.tele.cc_add') }}</button></form>
        <p class="small muted">{{ t('ad.tele.cc_hint') }}</p>
        <p class="small muted">{{ t(home.hook ? 'ad.tele.hook' : 'ad.tele.poll') }}</p>
      </div>
      <div class="card" data-help="tele-adm-manager">
        <div class="head"><h2>{{ t('ad.tele.m') }}</h2>
          <span class="tag" :class="home.manager ? (home.manager_bad ? 'bad' : 'ok') : ''" data-testid="tele-adm-manager" :data-on="!!home.manager">{{ home.manager ? `@${home.manager} · ${t(home.manager_bad ? 'ad.tele.m_bad' : 'ad.tele.m_on')}` : t('ad.tele.m_none') }}</span></div>
        <p class="small muted">{{ t('ad.tele.m_hint') }}</p>
        <ol class="adt-steps"><li>{{ t('ad.tele.m_s1') }}</li><li>{{ t('ad.tele.m_s2') }}</li><li>{{ t('ad.tele.m_s3') }}</li></ol>
        <form class="row" @submit.prevent="setManager"><input v-model="key" class="grow" type="password" autocomplete="off" spellcheck="false" maxlength="200" :placeholder="t('ad.tele.m_ph')" :aria-label="t('ad.tele.m')" data-testid="tele-adm-key" />
          <button class="btn primary" :disabled="busy || !key.trim()" data-testid="tele-adm-key-go">{{ t(home.manager ? 'ad.tele.m_change' : 'ad.tele.m_go') }}</button></form>
        <button v-if="home.manager" type="button" class="btn link small bad" :disabled="busy" data-testid="tele-adm-manager-off" @click="dropManager">{{ t('ad.tele.m_off') }}</button>
      </div>
    </div>

    <div v-else-if="tab === 'bots'" class="card flush">
      <div class="head"><div class="tabs"><button v-for="w in ['', 'bad', 'stopped']" :key="w" :class="{ on: f.what === w }" :data-testid="'tele-adm-f-' + (w || 'all')" @click="f.what = w">{{ t('ad.tele.f.' + w) }}</button></div>
        <span class="grow"></span><input v-model="f.q" type="search" :placeholder="t('ad.tele.q')" data-testid="tele-adm-q" /></div>
      <div class="scroll-x"><table class="data">
        <thead><tr><th>{{ t('ad.tele.c.bot') }}</th><th>{{ t('ad.tele.c.who') }}</th><th class="right">{{ t('ad.tele.c.chats') }}</th><th>{{ t('ad.tele.c.heard') }}</th><th>{{ t('ad.tele.c.state') }}</th><th></th></tr></thead>
        <tbody>
          <tr v-for="b in bots" :key="b.id" data-testid="tele-adm-bot" :data-id="b.id" :data-state="b.state">
            <td><a :href="`https://t.me/${b.username}`" target="_blank" rel="noopener noreferrer">@{{ b.username }}</a><div class="small muted">{{ fmtDateTime(b.since) }}</div></td>
            <td>{{ b.owner || '—' }}<div class="small muted">{{ t(b.store ? 'ad.tele.who_store' : 'ad.tele.who_cust') }}</div></td>
            <td class="right">{{ b.chats }}</td><td class="small">{{ b.heard_at ? fmtDateTime(b.heard_at) : '—' }}</td>
            <td><span class="tag" :class="tone(b)">{{ t('ad.tele.st.' + b.state) }}</span><div v-if="b.note" class="small">{{ b.note }}</div><div v-if="b.error" class="small muted">{{ b.error }}</div></td>
            <td class="right"><button type="button" class="btn small" :disabled="busy" data-testid="tele-adm-stop" @click="stop(b)">{{ t(b.state === 'stopped' || b.note ? 'ad.tele.go' : 'ad.tele.stop') }}</button></td>
          </tr>
          <tr v-if="!bots.length"><td colspan="6" class="muted">{{ t('ad.tele.none') }}</td></tr>
        </tbody></table></div>
      <button v-if="more" type="button" class="btn link" @click="loadBots(true)">{{ t('ad.tele.more') }}</button>
    </div>

    <template v-else-if="tab === 'reports'">
      <div class="row"><div class="tabs"><button :class="{ on: !closed }" @click="closed = false">{{ t('ad.tele.rp_open') }}</button><button :class="{ on: closed }" data-testid="tele-adm-closed" @click="closed = true">{{ t('ad.tele.rp_done') }}</button></div><span class="small muted">{{ t('ad.tele.rp_hint') }}</span></div>
      <p v-if="reports && !reports.length" class="card muted">{{ t('ad.tele.rp_none') }}</p>
      <div v-for="r in reports ?? []" :key="r.id" class="card adt-rp" data-testid="tele-adm-report" :data-id="r.id">
        <div class="head"><b>{{ t('ad.tele.rp_by', { who: t(r.store ? 'ad.tele.who_store' : 'ad.tele.who_cust') + (r.owner ? `“${r.owner}”` : ''), name: r.tg_name + (r.username ? ` @${r.username}` : '') }) }}</b>
          <span class="tag warn">{{ t('ch.rp_' + r.reason) }}</span><span v-if="r.result" class="tag">{{ t('ad.tele.r.' + r.result) }}</span><span class="grow"></span><small class="muted">{{ fmtDateTime(r.at) }}</small></div>
        <p v-if="r.detail">{{ r.detail }}</p>
        <ul class="adt-msgs"><li v-for="m in r.messages" :key="m.id" :class="{ me: m.sender === 'me' }"><small class="muted">{{ m.sender === 'me' ? '@' + r.bot : r.tg_name }} · {{ fmtDateTime(m.at) }}</small>
          <img v-if="m.kind === 'image' && m.src" :src="m.small || m.src" alt="" /><audio v-else-if="m.kind === 'voice' && m.src" :src="m.src" controls preload="none"></audio>
          <video v-else-if="m.kind === 'video' && m.src" :src="m.src" controls preload="none"></video><span v-else-if="m.kind !== 'text'">{{ teleLine(m.kind, '') }}</span>
          <span v-if="m.recalled">{{ t('ad.tele.gone') }}</span><span v-else-if="m.body">{{ m.body }}</span></li></ul>
        <div v-if="!r.closed_at" class="row"><button type="button" class="btn small" :disabled="busy" data-testid="tele-adm-none" @click="decide(r, 'none')">{{ t('ad.tele.rp_no') }}</button>
          <button type="button" class="btn small bad" :disabled="busy" data-testid="tele-adm-ban" @click="decide(r, 'ban')">{{ t('ad.tele.rp_ban') }}</button></div>
      </div>
    </template>

    <div v-else-if="tab === 'bans'" class="card flush"><table class="data"><tbody>
      <tr v-for="b in bans ?? []" :key="b.id" data-testid="tele-adm-banned"><td><b>{{ b.name }}</b></td><td class="small muted">{{ fmtDateTime(b.at) }}</td><td class="right"><button type="button" class="btn small" :disabled="busy" @click="unban(b)">{{ t('ad.tele.unban') }}</button></td></tr>
      <tr v-if="bans && !bans.length"><td class="muted">{{ t('ad.tele.ban_none') }}</td></tr></tbody></table></div>
  </div>
</template>

<style scoped>
.adt { display: grid; gap: 14px; align-content: start; }
.adt-kpis { display: grid; grid-template-columns: repeat(auto-fit, minmax(140px, 1fr)); gap: 10px; } .adt-kpis .card { display: grid; gap: 2px; margin: 0; } .adt-kpis small { color: var(--muted); } .adt-kpis b { font-size: 22px; } .adt-kpis .hot b { color: #b42318; }
.adt-cols { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 420px), 1fr)); gap: 14px; align-items: start; }
.adt-cols .card { display: grid; gap: 10px; margin: 0; } .adt-cols p { margin: 0; line-height: 1.6; }
.adt-sw { display: flex; gap: 8px; align-items: center; } .adt-sw input { width: auto; }
.adt-steps { margin: 0; padding-inline-start: 20px; display: grid; gap: 6px; line-height: 1.6; }
.adt-rp { display: grid; gap: 10px; margin: 0; } .adt-rp p { margin: 0; }
.adt-msgs { list-style: none; margin: 0; padding: 10px 12px; background: #f6f7f9; border-radius: 10px; display: grid; gap: 8px; } .adt-msgs li { display: grid; gap: 2px; justify-items: start; overflow-wrap: anywhere; } .adt-msgs li.me { justify-items: end; }
.adt-msgs img, .adt-msgs video { max-width: 220px; max-height: 220px; border-radius: 8px; }
</style>
