<script setup lang="ts">
// The people's 推一推 on the platform's page of the 个人推广金
// (docs/LISTING_ADS_DESIGN.md TG96–TG99, §20.4, §20.6): every 推一推, to
// pause one with why (the person is told; it is never started again here,
// TG98); the clicks, to give one back that should not have been charged
// (a reversing entry, W81); the appeals of the people, yes (the click is
// given back) or no with an answer they read; and the people barred from
// 推一推 (all theirs stop; their credit stays theirs to take back).
// Chinese and English, as the back office.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ApiError, get, newKey, post } from '../../api'
import { extend, has, money, t } from '../../i18n'
import { numberIn, pager } from '../../pager'
import { type TgcAppealRow, type TgcBlockRow, type TgcBoostRow, type TgcClickRow, type TgcPersonRow, tgcQuery } from '../../tgcAdmin'
import { latest } from '../../retry'
import { clock, dayOf } from '../staff/time'

extend({
  'ad.tgcb.boosts_hint': ['平台只能暂停一个推一推（写原因，本人收到消息），不能替人开、改或者充钱；禁投一个人在“禁投”里。',
    'The platform may only pause a 推一推 (with why; the person is told), never start or change one or put money in; barring a person is under Barred.'],
  'ad.tgcb.st.on': ['推广中', 'On'], 'ad.tgcb.st.stopped': ['已停', 'Stopped'], 'ad.tgcb.st.ended': ['推完了', 'Ended'],
  'ad.tgcb.ch.homes': ['房屋', 'Homes'], 'ad.tgcb.ch.yp': ['黄页', 'Directory'], 'ad.tgcb.ch.market': ['二手', 'Second-hand'], 'ad.tgcb.ch.jobs': ['招聘', 'Jobs'],
  'ad.tgcb.c.who': ['顾客', 'Customer'], 'ad.tgcb.c.what': ['推的什么', 'Promoting'], 'ad.tgcb.c.plan': ['每天最多 · 天数 · 出价', 'A day · days · bid'],
  'ad.tgcb.c.got': ['今天 / 一共 · 点击 · 曝光', 'Today / in all · clicks · shown'], 'ad.tgcb.c.state': ['状态', 'State'],
  'ad.tgcb.stopped_by': ['{b}：{s}', '{b}: {s}'], 'ad.tgcb.by.self': ['本人停的', 'Stopped by them'], 'ad.tgcb.by.platform': ['平台停的', 'Stopped by the platform'],
  'ad.tgcb.by.refund': ['申请退回时停的', 'Stopped by a payback request'], 'ad.tgcb.by.gone': ['信息下线了', 'The post went off'],
  'ad.tgcb.pause': ['暂停', 'Pause'], 'ad.tgcb.pause_ask': ['暂停的原因（必填，本人看得到）', 'Why it is paused (needed; they see it)'],
  'ad.tgcb.its_clicks': ['点击', 'Clicks'], 'ad.tgcb.none': ['没有这样的推一推。', 'No such promotion.'],
  'ad.tgcb.customer_id': ['顾客号', 'Customer no.'], 'ad.tgcb.boost_id': ['推一推号', 'Promotion no.'], 'ad.tgcb.viewer': ['看的人（编号）', 'Viewer (code)'],
  'ad.tgcb.go': ['搜索', 'Search'], 'ad.tgcb.all': ['全部', 'All'], 'ad.tgcb.more': ['加载更多', 'More'],
  'ad.tgcb.k.time': ['时间', 'Time'], 'ad.tgcb.k.ad': ['广告', 'Ad'], 'ad.tgcb.k.how': ['第几位 · 出价 · 质量分 · 底价', 'Place · bid · quality · floor'],
  'ad.tgcb.k.paid': ['收了', 'Charged'], 'ad.tgcb.k.viewer': ['看的人 · 网络', 'Viewer · network'],
  'ad.tgcb.k.free': ['不收钱：{s}', 'Free: {s}'], 'ad.tgcb.k.unbooked': ['还没记账', 'Not booked yet'],
  'ad.tgcb.k.backed': ['已退回：{s}', 'Given back: {s}'], 'ad.tgcb.k.appeal': ['申诉：{s}', 'Appeal: {s}'],
  'ad.tgcb.k.back': ['退回', 'Give back'], 'ad.tgcb.k.back_ask': ['退回这次点击的原因（必填，本人看得到）', 'Why this click is given back (needed; they see it)'],
  'ad.tgcb.k.none': ['没有这样的点击。', 'No such click.'],
  'ad.tgcb.r.off': ['推一推已经停了', 'the promotion had stopped'], 'ad.tgcb.r.self': ['本人点的', 'their own'],
  'ad.tgcb.r.again': ['同一个人 24 小时内又点', 'the same viewer again within 24 hours'], 'ad.tgcb.r.fast': ['一分钟内点得太多', 'too many in a minute'],
  'ad.tgcb.r.net': ['同一个网络 10 分钟内点得太多', 'too many from one network in 10 minutes'], 'ad.tgcb.r.day_cap': ['这个人今天收费点击满了', 'this viewer’s charged clicks today are many enough'],
  'ad.tgcb.r.budget': ['超过每天最多', 'over the day’s most'], 'ad.tgcb.r.total': ['超过一共最多', 'over the total'], 'ad.tgcb.r.short': ['个人推广金不够', 'not enough credit'],
  'ad.tgcb.a.st.asked': ['等处理', 'Waiting'], 'ad.tgcb.a.st.backed': ['同意了', 'Accepted'], 'ad.tgcb.a.st.refused': ['没同意', 'Refused'],
  'ad.tgcb.a.c.when': ['申诉时间', 'Appealed'], 'ad.tgcb.a.c.click': ['那次点击', 'The click'], 'ad.tgcb.a.c.why': ['本人说', 'They say'], 'ad.tgcb.a.c.result': ['结果', 'Result'],
  'ad.tgcb.a.ok': ['同意（退回这次点击）', 'Accept (give the click back)'], 'ad.tgcb.a.no': ['不同意', 'Refuse'],
  'ad.tgcb.a.ok_ask': ['给本人的回复（可不填）', 'An answer for them (optional)'], 'ad.tgcb.a.no_ask': ['不同意的原因（必填，本人看得到）', 'Why not (needed; they see it)'],
  'ad.tgcb.a.none': ['没有这样的申诉。', 'No such appeal.'],
  'ad.tgcb.a.click_line': ['{d} · 收了 {v} · 第 {s} 位 · 质量分 {q}', '{d} · charged {v} · place {s} · quality {q}'],
  'ad.tgcb.b.hint': ['禁投一个人：他所有的推一推马上停，不能再开；个人推广金还是他的，照样能申请退回。到期或解除后也不会自动恢复推一推。',
    'Barring a person stops all their promotions at once and they cannot start one; their credit stays theirs to take back. Lifted or past its date, nothing starts again by itself.'],
  'ad.tgcb.b.note': ['原因（本人看得到）', 'Why (they see it)'], 'ad.tgcb.b.until': ['到哪天（可不填 = 一直）', 'Until (optional; none = for good)'],
  'ad.tgcb.b.add': ['禁投', 'Bar'], 'ad.tgcb.b.c.who': ['顾客', 'Customer'], 'ad.tgcb.b.c.why': ['原因', 'Why'], 'ad.tgcb.b.c.when': ['什么时候 · 谁', 'When · by'],
  'ad.tgcb.b.forever': ['一直', 'For good'], 'ad.tgcb.b.until_d': ['到 {d}', 'Until {d}'], 'ad.tgcb.b.lifted': ['已解除：{s}', 'Lifted: {s}'],
  'ad.tgcb.b.ran_out': ['已到期', 'Ran out'], 'ad.tgcb.b.standing': ['禁投中', 'Barred'],
  'ad.tgcb.b.ask': ['禁投 {w}（#{id} {p}）？在推的 {n} 个推一推马上停，解除以后也不会自己恢复。', 'Bar {w} (#{id} {p})? The {n} promotions on stop at once and do not start again by themselves.'],
  'ad.tgcb.b.lift': ['解除', 'Lift'], 'ad.tgcb.b.lift_ask': ['解除的原因（必填）', 'Why it is lifted (needed)'], 'ad.tgcb.b.none': ['没有人被禁投。', 'Nobody is barred.'],
  'ad.tgcb.e.note': ['写一下原因（至少 2 个字）', 'Say why (2 characters or more)'], 'ad.tgcb.e.who': ['填顾客号，像 12 或者 #12', 'Enter the customer number, like 12 or #12'],
  'ad.tgcb.e.nobody': ['没有 {n} 号顾客', 'There is no customer {n}'],
  'ad.tgcb.e.id': ['顾客号、推一推号是数字，像 12 或者 #12', 'A customer’s or promotion’s number is digits, like 12 or #12'],
  'ad.tgcb.e.TG_APPEAL_DECIDED': ['这条申诉已经处理过了，列表已刷新', 'This appeal was answered already: the list is fresh now'],
  'ad.tgcb.e.TG_NOT_PAID': ['这次点击没收钱或者已经退回了，列表已刷新', 'This click was not charged or was given back already: the list is fresh now'],
  'ad.tgcb.e.TG_BOOST_OFF': ['这个推一推已经停了，列表已刷新', 'This promotion has stopped already: the list is fresh now'],
  'ad.tgcb.e.TG_LIFTED': ['已经解除了，列表已刷新', 'Lifted already: the list is fresh now'],
  'ad.tgcb.e.TG_BLOCKED': ['这个人已经在禁投中，先解除那一条', 'This person is barred already: lift that first'],
  'ad.tgcb.done': ['已记下', 'Recorded'],
})

const props = defineProps<{ part: 'boosts' | 'clicks' | 'appeals' | 'blocks' }>()
const router = useRouter()
const TZ = 'Asia/Manila'
const when = (iso?: string) => iso ? `${dayOf(iso, TZ)} ${clock(iso, TZ)}` : ''
const error = ref(''), notice = ref(''), busy = ref(false)
const who = (x: { name?: string; customer_id?: number }) => x.name || `#${x.customer_id ?? ''}`
const q2 = (c: number) => (c / 100).toFixed(2)
// a reason asked in one line; a short one is refused here
function ask(what: string, need = true): string | null {
  const s = prompt(what)
  if (s === null) return null
  const v = s.trim()
  if (need && v.length < 2) { error.value = t('ad.tgcb.e.note'); return null }
  return v
}
async function act(f: () => Promise<unknown>, again: () => Promise<unknown>) {
  if (busy.value) return
  busy.value = true; error.value = ''; notice.value = ''
  try { await f(); notice.value = t('ad.tgcb.done'); await again() } catch (e) {
    // done by somebody else meanwhile: said, over the list as it is now
    const why = e instanceof ApiError && e.code && has('ad.tgcb.e.' + e.code) ? t('ad.tgcb.e.' + e.code) : ''
    if (why) await again()
    error.value = why || (e as Error).message
  } finally { busy.value = false }
}

// ---- the 推一推 ----
const bStatus = ref('on'), bWho = ref('')
const failed = (e: unknown) => { error.value = (e as Error).message }
// numbers as typed; one that is none is said, not read as "everybody's" (review bea0966 F25a-28)
function ids(...typed: string[]): number[] | null {
  const ns = typed.map(numberIn)
  if (ns.includes(null)) { error.value = t('ad.tgcb.e.id'); return null }
  return ns as number[]
}
type Asked = Record<string, string | number>
const { list: boostList, busy: bBusy, load: readBoosts } = pager<Asked, { boosts: TgcBoostRow[]; more: boolean }>({
  ask: () => { const n = ids(bWho.value); return n && { status: bStatus.value, customer_id: n[0] } },
  read: (q, before) => get(tgcQuery('/admin/tgc/boosts', { ...q, before })),
  last: l => l.boosts.slice(-1)[0]?.id, join: (a, b) => ({ ...b, boosts: [...a.boosts, ...b.boosts] }), failed })
const boosts = computed(() => boostList.value?.boosts ?? null), bMore = computed(() => !!boostList.value?.more)
function loadBoosts(more = false) { error.value = ''; return readBoosts(more) }
function pause(b: TgcBoostRow) {
  const note = ask(t('ad.tgcb.pause_ask'))
  if (note) void act(() => post(`/admin/tgc/boosts/${b.id}/pause`, { note }), () => loadBoosts())
}
const toClicks = (b: TgcBoostRow) => router.replace({ query: { tab: 'clicks', boost: String(b.id) } })

// ---- the clicks ----
const k = reactive({ who: '', boost: String(router.currentRoute.value.query.boost ?? ''), viewer: '' })
const { list: clickList, busy: kBusy, load: readClicks } = pager<Asked, { clicks: TgcClickRow[]; more: boolean }>({
  ask: () => { const n = ids(k.who, k.boost); return n && { customer_id: n[0], boost_id: n[1], viewer: k.viewer.trim() } },
  read: (q, before) => get(tgcQuery('/admin/tgc/clicks', { ...q, before })),
  last: l => l.clicks.slice(-1)[0]?.id, join: (a, b) => ({ ...b, clicks: [...a.clicks, ...b.clicks] }), failed })
const clicks = computed(() => clickList.value?.clicks ?? null), kMore = computed(() => !!clickList.value?.more)
function loadClicks(more = false) { error.value = ''; return readClicks(more) }
function back(c: TgcClickRow) {
  const note = ask(t('ad.tgcb.k.back_ask'))
  if (note) void act(() => post(`/admin/tgc/clicks/${c.id}/back`, { note }, { 'Idempotency-Key': newKey() }), () => loadClicks())
}

// ---- the appeals ----
const aStatus = ref('asked')
const appeals = ref<TgcAppealRow[] | null>(null)
const asks = latest()
async function loadAppeals() {
  const fresh = asks.next()
  error.value = ''
  try {
    const r = await get<{ appeals: TgcAppealRow[] }>(tgcQuery('/admin/tgc/appeals', { status: aStatus.value }))
    if (fresh()) appeals.value = r.appeals
  } catch (e) { if (fresh()) failed(e) }
}
function decide(a: TgcAppealRow, ok: boolean) {
  const answer = ask(t(ok ? 'ad.tgcb.a.ok_ask' : 'ad.tgcb.a.no_ask'), !ok)
  if (answer === null) return
  void act(() => post(`/admin/tgc/appeals/${a.id}/decide`, { ok, answer }, { 'Idempotency-Key': newKey() }), loadAppeals)
}

// ---- the bars ----
const blocks = ref<TgcBlockRow[] | null>(null)
const nb = reactive({ who: '', note: '', until: '' })
async function loadBlocks() {
  error.value = ''
  try { blocks.value = (await get<{ blocks: TgcBlockRow[] }>('/admin/tgc/blocks')).blocks } catch (e) { error.value = (e as Error).message }
}
// a number typed wrong bars somebody else and stops all of theirs for good, so
// who it is is read back first (review bea0966 F25a-27)
async function addBlock() {
  const id = numberIn(nb.who)
  if (!id) { error.value = t('ad.tgcb.e.who'); return }
  if (nb.note.trim().length < 2) { error.value = t('ad.tgcb.e.note'); return }
  if (busy.value) return
  busy.value = true; error.value = ''
  let p: TgcPersonRow
  try { p = (await get<{ person: TgcPersonRow }>(`/admin/tgc/people/${id}`)).person } catch (e) {
    error.value = e instanceof ApiError && e.status === 404 ? t('ad.tgcb.e.nobody', { n: id }) : (e as Error).message
    return
  } finally { busy.value = false }
  if (p.barred) { error.value = t('ad.tgcb.e.TG_BLOCKED'); return }
  if (!confirm(t('ad.tgcb.b.ask', { w: p.name || '—', id: p.id, p: p.phone, n: p.on }))) return
  // to the end of the day chosen, in Manila
  const until = nb.until ? new Date(`${nb.until}T23:59:59+08:00`).toISOString() : null
  void act(async () => {
    await post('/admin/tgc/blocks', { customer_id: id, note: nb.note.trim(), until })
    Object.assign(nb, { who: '', note: '', until: '' })
  }, loadBlocks)
}
function lift(b: TgcBlockRow) {
  const note = ask(t('ad.tgcb.b.lift_ask'))
  if (note) void act(() => post(`/admin/tgc/blocks/${b.id}/lift`, { note }), loadBlocks)
}

function load() {
  notice.value = ''
  if (props.part === 'boosts') return loadBoosts()
  if (props.part === 'clicks') {
    // come here for one promotion's clicks: whoever was searched for before is not asked for too (review bea0966 F25a-10)
    const boost = String(router.currentRoute.value.query.boost ?? '')
    if (boost) Object.assign(k, { who: '', viewer: '', boost })
    return loadClicks()
  }
  if (props.part === 'appeals') return loadAppeals()
  return loadBlocks()
}
onMounted(load)
watch(() => props.part, load)
watch(bStatus, () => void loadBoosts())
watch(aStatus, () => void loadAppeals())
const byName = (b: TgcBoostRow) => b.stopped_by ? t('ad.tgcb.by.' + b.stopped_by) : ''
// a bar past its day bars nobody, lifted or not (a new one written over it says "ran out")
const barState = (b: TgcBlockRow) => b.standing ? t('ad.tgcb.b.standing') : !b.lifted_at || b.lift_note === 'ran out' ? t('ad.tgcb.b.ran_out')
  : t('ad.tgcb.b.lifted', { s: b.lift_note }) + ' · ' + when(b.lifted_at)
</script>

<template>
  <div class="stack" :data-testid="'atgcb-' + part">
    <div v-if="error" class="banner bad" data-testid="atgcb-error">{{ error }}</div>
    <div v-if="notice" class="banner ok" data-testid="atgcb-notice" @click="notice = ''">{{ notice }}</div>

    <template v-if="part === 'boosts'">
      <p class="small muted" style="margin:0">{{ t('ad.tgcb.boosts_hint') }}</p>
      <form class="row wrap" style="gap:8px;align-items:flex-end" @submit.prevent="loadBoosts()">
        <label class="field">{{ t('ad.tgcb.c.state') }}
          <select v-model="bStatus" data-testid="atgcb-b-status"><option value="">{{ t('ad.tgcb.all') }}</option>
            <option v-for="s in ['on', 'stopped', 'ended']" :key="s" :value="s">{{ t('ad.tgcb.st.' + s) }}</option></select></label>
        <label class="field">{{ t('ad.tgcb.customer_id') }}<input v-model="bWho" inputmode="numeric" style="width:150px" data-testid="atgcb-b-who" /></label>
        <button class="btn small primary">{{ t('ad.tgcb.go') }}</button>
      </form>
      <div class="card" style="padding:0;overflow:auto">
        <table class="data" data-testid="atgcb-boosts">
          <thead><tr><th>{{ t('ad.tgcb.c.who') }}</th><th>{{ t('ad.tgcb.c.what') }}</th><th class="r">{{ t('ad.tgcb.c.plan') }}</th><th class="r">{{ t('ad.tgcb.c.got') }}</th>
            <th>{{ t('ad.tgcb.c.state') }}</th><th></th></tr></thead>
          <tbody>
            <tr v-for="b in boosts ?? []" :key="b.id" data-testid="atgcb-boost" :data-id="b.id" :data-status="b.status" :data-customer="b.customer_id">
              <td><b>{{ who(b) }}</b> <span class="muted small">#{{ b.customer_id }}</span><div v-if="b.phone" class="small muted">{{ b.phone }}</div></td>
              <td><b>{{ b.title }}</b><div class="small muted">{{ t('ad.tgcb.ch.' + b.channel) }} · {{ b.ref }} · {{ b.country }} · {{ when(b.starts_at) }} – {{ when(b.ends_at) }}</div></td>
              <td class="r">{{ money(b.daily, b.currency) }} · {{ b.days }} · {{ money(b.bid, b.currency) }}</td>
              <td class="r">{{ money(b.today, b.currency) }} / {{ money(b.spent, b.currency) }}<div class="small muted">{{ b.clicks }} · {{ b.shows }}</div></td>
              <td><span class="tag" :class="{ ok: b.status === 'on', bad: b.status === 'stopped' }">{{ t('ad.tgcb.st.' + b.status) }}</span>
                <div v-if="b.status === 'stopped'" class="small muted">{{ t('ad.tgcb.stopped_by', { b: byName(b), s: b.stop_note || '—' }) }}<template v-if="b.stopped_at"> · {{ when(b.stopped_at) }}</template></div></td>
              <td class="r acts">
                <button class="btn small" data-testid="atgcb-b-clicks" @click="toClicks(b)">{{ t('ad.tgcb.its_clicks') }}</button>
                <button v-if="b.status === 'on'" class="btn small" :disabled="busy" data-testid="atgcb-b-pause" @click="pause(b)">{{ t('ad.tgcb.pause') }}</button>
              </td>
            </tr>
            <tr v-if="boosts && !boosts.length"><td colspan="6" class="muted" style="text-align:center;padding:24px">{{ t('ad.tgcb.none') }}</td></tr>
          </tbody>
        </table>
      </div>
      <div v-if="bMore" class="row" style="justify-content:center"><button class="btn" :disabled="bBusy" data-testid="atgcb-b-more" @click="loadBoosts(true)">{{ t('ad.tgcb.more') }}</button></div>
    </template>

    <template v-else-if="part === 'clicks'">
      <form class="row wrap" style="gap:8px;align-items:flex-end" @submit.prevent="loadClicks()">
        <label class="field">{{ t('ad.tgcb.customer_id') }}<input v-model="k.who" inputmode="numeric" style="width:130px" data-testid="atgcb-k-who" /></label>
        <label class="field">{{ t('ad.tgcb.boost_id') }}<input v-model="k.boost" inputmode="numeric" style="width:130px" data-testid="atgcb-k-boost" /></label>
        <label class="field">{{ t('ad.tgcb.viewer') }}<input v-model="k.viewer" maxlength="40" style="width:180px" data-testid="atgcb-k-viewer" /></label>
        <button class="btn small primary">{{ t('ad.tgcb.go') }}</button>
      </form>
      <div class="card" style="padding:0;overflow:auto">
        <table class="data" data-testid="atgcb-clicks">
          <thead><tr><th>{{ t('ad.tgcb.k.time') }}</th><th>{{ t('ad.tgcb.k.ad') }}</th><th class="r">{{ t('ad.tgcb.k.how') }}</th><th class="r">{{ t('ad.tgcb.k.paid') }}</th>
            <th>{{ t('ad.tgcb.k.viewer') }}</th><th></th></tr></thead>
          <tbody>
            <tr v-for="c in clicks ?? []" :key="c.id" data-testid="atgcb-click" :data-id="c.id" :data-charged="c.charged ? '1' : '0'" :data-backed="c.backed_at ? '1' : '0'">
              <td class="nowrap">{{ when(c.at) }}</td>
              <td><b>{{ c.title }}</b><div class="small muted">{{ t('ad.tgcb.ch.' + c.channel) }} · #{{ c.boost_id }} · {{ t('ad.tgcb.customer_id') }} {{ c.customer_id }}</div></td>
              <td class="r">{{ c.slot }} · {{ money(c.bid, c.currency) }} · {{ q2(c.quality) }} · {{ money(c.floor, c.currency) }}</td>
              <td class="r"><b>{{ money(c.charged ? c.price : 0, c.currency) }}</b>
                <div v-if="!c.charged" class="small muted">{{ t('ad.tgcb.k.free', { s: t('ad.tgcb.r.' + c.reason) }) }}</div>
                <div v-else-if="!c.booked" class="small muted">{{ t('ad.tgcb.k.unbooked') }}</div>
                <div v-if="c.backed_at" class="small ok">{{ t('ad.tgcb.k.backed', { s: c.back_note }) }}</div>
                <div v-if="c.appeal" class="small muted">{{ t('ad.tgcb.k.appeal', { s: t('ad.tgcb.a.st.' + c.appeal.status) }) }}</div></td>
              <td class="small muted mono">{{ c.viewer }}<template v-if="c.net"> · {{ c.net }}</template></td>
              <td class="r acts"><button v-if="c.charged && !c.backed_at" class="btn small" :disabled="busy" data-testid="atgcb-k-back" @click="back(c)">{{ t('ad.tgcb.k.back') }}</button></td>
            </tr>
            <tr v-if="clicks && !clicks.length"><td colspan="6" class="muted" style="text-align:center;padding:24px">{{ t('ad.tgcb.k.none') }}</td></tr>
          </tbody>
        </table>
      </div>
      <div v-if="kMore" class="row" style="justify-content:center"><button class="btn" :disabled="kBusy" data-testid="atgcb-k-more" @click="loadClicks(true)">{{ t('ad.tgcb.more') }}</button></div>
    </template>

    <template v-else-if="part === 'appeals'">
      <div class="row" style="gap:6px">
        <button v-for="s in ['asked', 'backed', 'refused']" :key="s" type="button" class="btn small" :class="{ primary: aStatus === s }" :data-testid="'atgcb-a-st-' + s" @click="aStatus = s">{{ t('ad.tgcb.a.st.' + s) }}</button>
      </div>
      <div class="card" style="padding:0;overflow:auto">
        <table class="data" data-testid="atgcb-appeals">
          <thead><tr><th>{{ t('ad.tgcb.a.c.when') }}</th><th>{{ t('ad.tgcb.c.who') }}</th><th>{{ t('ad.tgcb.a.c.click') }}</th><th>{{ t('ad.tgcb.a.c.why') }}</th><th>{{ t('ad.tgcb.a.c.result') }}</th></tr></thead>
          <tbody>
            <tr v-for="a in appeals ?? []" :key="a.id" data-testid="atgcb-appeal" :data-id="a.id" :data-status="a.status">
              <td class="nowrap">{{ when(a.at) }}</td>
              <td><b>{{ who(a) }}</b> <span class="muted small">#{{ a.customer_id }}</span></td>
              <td><b>{{ a.click.title }}</b><div class="small muted">{{ t('ad.tgcb.a.click_line', { d: when(a.click.at), v: money(a.click.price, a.click.currency), s: a.click.slot, q: q2(a.click.quality) }) }}</div>
                <div class="small muted mono">{{ a.click.viewer }}<template v-if="a.click.net"> · {{ a.click.net }}</template></div></td>
              <td>{{ a.note }}</td>
              <td>
                <template v-if="a.status === 'asked'">
                  <button class="btn small primary" :disabled="busy" data-testid="atgcb-a-ok" @click="decide(a, true)">{{ t('ad.tgcb.a.ok') }}</button>
                  <button class="btn small" :disabled="busy" data-testid="atgcb-a-no" @click="decide(a, false)">{{ t('ad.tgcb.a.no') }}</button>
                </template>
                <template v-else>
                  <span class="tag" :class="a.status === 'backed' ? 'ok' : 'bad'">{{ t('ad.tgcb.a.st.' + a.status) }}</span>
                  <div v-if="a.answer" class="small muted">{{ a.answer }}</div>
                </template>
              </td>
            </tr>
            <tr v-if="appeals && !appeals.length"><td colspan="5" class="muted" style="text-align:center;padding:24px">{{ t('ad.tgcb.a.none') }}</td></tr>
          </tbody>
        </table>
      </div>
    </template>

    <template v-else>
      <p class="small muted" style="margin:0">{{ t('ad.tgcb.b.hint') }}</p>
      <form class="row wrap" style="gap:8px;align-items:flex-end" data-testid="atgcb-b-form" @submit.prevent="addBlock">
        <label class="field">{{ t('ad.tgcb.customer_id') }}<input v-model="nb.who" inputmode="numeric" style="width:130px" data-testid="atgcb-bl-who" /></label>
        <label class="field grow">{{ t('ad.tgcb.b.note') }}<input v-model="nb.note" maxlength="200" style="min-width:240px" data-testid="atgcb-bl-note" /></label>
        <label class="field">{{ t('ad.tgcb.b.until') }}<input v-model="nb.until" type="date" data-testid="atgcb-bl-until" /></label>
        <button class="btn small primary" :disabled="busy" data-testid="atgcb-bl-add">{{ t('ad.tgcb.b.add') }}</button>
      </form>
      <div class="card" style="padding:0;overflow:auto">
        <table class="data" data-testid="atgcb-blocks">
          <thead><tr><th>{{ t('ad.tgcb.b.c.who') }}</th><th>{{ t('ad.tgcb.b.c.why') }}</th><th>{{ t('ad.tgcb.b.c.when') }}</th><th></th></tr></thead>
          <tbody>
            <tr v-for="b in blocks ?? []" :key="b.id" data-testid="atgcb-block" :data-id="b.id" :data-customer="b.customer_id" :data-on="b.standing ? '1' : '0'">
              <td><b>{{ who(b) }}</b> <span class="muted small">#{{ b.customer_id }}</span><div v-if="b.phone" class="small muted">{{ b.phone }}</div></td>
              <td>{{ b.note }}<div class="small muted">{{ b.until ? t('ad.tgcb.b.until_d', { d: dayOf(b.until, TZ) }) : t('ad.tgcb.b.forever') }}</div>
                <div class="small" :class="b.standing ? 'bad' : 'muted'" data-testid="atgcb-bl-state">{{ barState(b) }}</div></td>
              <td class="small muted nowrap">{{ when(b.at) }} · {{ b.by }}</td>
              <td class="r"><button v-if="b.standing" class="btn small" :disabled="busy" data-testid="atgcb-bl-lift" @click="lift(b)">{{ t('ad.tgcb.b.lift') }}</button></td>
            </tr>
            <tr v-if="blocks && !blocks.length"><td colspan="4" class="muted" style="text-align:center;padding:24px">{{ t('ad.tgcb.b.none') }}</td></tr>
          </tbody>
        </table>
      </div>
    </template>
  </div>
</template>

<style scoped>
.r { text-align: end; white-space: nowrap; font-variant-numeric: tabular-nums; }
.nowrap { white-space: nowrap; }
.field { display: grid; gap: 4px; font-size: 13px; color: var(--muted); }
td { vertical-align: top; }
.acts .btn { margin-inline-start: 6px; margin-bottom: 4px; }
.mono { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 11px; }
.ok { color: #23784b; }
.bad { color: #b3261e; }
td .btn + .btn { margin-inline-start: 6px; }
</style>
