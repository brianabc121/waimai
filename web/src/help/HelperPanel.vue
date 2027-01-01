<script setup lang="ts">
// The helper's panel (docs/HELPER_DESIGN.md §7): a search box that answers
// on every key, what is often asked on this page and what the person looked
// up lately; a result opens its card: where it is, the steps, 带我去 and
// 看看在哪, or why the person cannot use it (ZS19). A sheet from the bottom
// on a phone, a window at the corner on a computer that leaves the page usable.
import './helpStrings'
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { shown, t } from '../i18n'
import { type Entry, pathOf, quoted, stepWords, titleOf, txt } from './catalog'
import './catalogStrings'
import { closePanel, helper, loadCat, look, openPanel, said, visitor } from './helper'
import { forget, recent, remember, resting, setLook, setTips, shared, unquiet } from './acts'
import { reach, type Reach } from './reach'
import { isOwner } from '../session'
import { featureLink } from '../features'
import { featureName } from '../officeNav'
import { groupOf, onPage, search, sure, type Group } from './search'
import { showWhere, takeMe } from './walk'
import { newsNow, newsSeen, words } from './tips'
import { todo } from './todo'
import type { Tip } from './idle'
import { type Answer, ask, forgetTurns, from, going, keepTurn, told, toSupport, type Turn, turnsToday, type Wrong } from './ask'
import { asNow, flushPicks, foundNow, missedNow, picked } from './signals'

const emit = defineEmits<{ (e: 'close-ask'): void; (e: 'move', side: 'left' | 'right'): void }>()
const router = useRouter()
const box = ref<HTMLInputElement | null>(null)
const q = ref(helper.query)
// opened with a card whose menu item is not to be seen (看看在哪)
const unseen = ref(!!helper.card)
const open = ref<Entry | null>(helper.cat?.entries.find(e => e.id === helper.card) ?? null)
helper.card = ''
const menu = ref(false)
const sel = ref(0)
const copied = ref(false)
const cat = computed(() => helper.cat)
const side = computed(() => helper.side || 'customer')
const path = () => router.currentRoute.value.path
// the page as it is told to the server: its route, never the address (an
// order's link opens the order)
const route = () => router.currentRoute.value.matched.slice(-1)[0]?.path ?? ''

const reachOf = (e: Entry): Reach => reach(side.value, e)
const usable = (e: Entry) => !reachOf(e).why

// the results: those the person can use first, the others greyed with why (ZS11)
const raw = computed(() => cat.value && q.value.trim() ? search(cat.value, q.value, { lang: shown.value, path: path(), max: 8 }) : [])
const hits = computed(() => {
  const list = raw.value.map(h => h.e)
  return [...list.filter(usable), ...list.filter(e => !usable(e))]
})
const GROUPS: Group[] = ['page', 'howto', 'faq']
// what the model's answer shows on top is not listed again under it
const grouped = computed(() => GROUPS.map(g => ({ g, list: hits.value.filter(e => groupOf(e) === g && !ans.value?.es.includes(e)) })).filter(x => x.list.length))
const flat = computed(() => grouped.value.flatMap(x => x.list))
watch(q, () => { sel.value = 0 })
const here = computed(() => cat.value ? onPage(cat.value, path(), 3) : [])
const lately = computed(() => {
  if (!cat.value || shared()) return []
  void open.value // read again after something was opened
  return recent().map(id => cat.value!.entries.find(e => e.id === id)).filter((e): e is Entry => !!e && !here.value.includes(e)).slice(0, 3)
})

// askID: the question whose answer the card came from (its 带我去 is told);
// rank: its place among what the words found (from 1; 0 one of the model's
// answer), told as what was typed and pressed (docs/HELPER_GROW_DESIGN.md
// ZS51); -1 one not looked up (on this page, lately, related)
const pickedQ = ref('')
const came = ref<'ask' | 'pick' | 'other'>('other')
function pick(e: Entry, askID = 0, rank = -1) {
  open.value = e
  unseen.value = false
  copied.value = false
  from.id = askID
  from.going = false
  remember(e.id)
  const text = q.value.trim()
  came.value = rank === 0 && askID ? 'ask' : rank >= 0 && text ? 'pick' : 'other'
  if (rank >= 0 && text) {
    picked({ q: text, entry: e.id, rank, page: route(), lang: shown.value })
    pickedQ.value = text
    foundNow()
  }
}
// the arrows pick a result; Enter then opens it, otherwise Enter asks
const moved = ref(false)
function onKey(ev: KeyboardEvent) {
  if (ev.key === 'ArrowDown') { sel.value = Math.min(sel.value + 1, flat.value.length - 1); moved.value = true; ev.preventDefault() }
  else if (ev.key === 'ArrowUp') { sel.value = Math.max(sel.value - 1, 0); moved.value = true; ev.preventDefault() }
  else if (ev.key === 'Enter') {
    ev.preventDefault()
    if (moved.value && flat.value[sel.value]) pick(flat.value[sel.value], 0, sel.value + 1)
    else void askNow()
  }
}

// 问 (§7.3): sure of the first hit, its card; otherwise the model is asked,
// the search's results showing meanwhile, its answer on top
const answer = ref<Answer | null>(null)
const asked = ref('')
const asking = ref(false)
const voted = ref<'' | 'up' | 'down'>('')
let before = 0 // the question before, in this panel: the next goes on from it (§7.7)
// the last question of this panel, sure ones too: 问人工客服 takes it along (ZS31)
const last = { id: 0, q: '' }
watch(q, v => { moved.value = false; if (v.trim() !== asked.value) answer.value = null })
// Enter pressed while the catalog is still on its way: asked once it is here
let early = ''
watch(cat, c => { if (c && early && early === q.value.trim()) void askNow(); early = '' })
async function askNow() {
  const text = q.value.trim()
  if (!cat.value) early = text
  if (!text || !cat.value || asking.value) return
  const hs = raw.value
  const o = { q: text, page: route(), lang: shown.value, hits: hs, follows: before }
  asked.value = text
  voted.value = ''
  noted.value = false
  last.id = 0
  last.q = text
  if (sure(hs, text)) {
    pick(hs[0].e, 0, 1)
    const e = hs[0].e
    void ask({ ...o, sure: true }).then(a => { if (last.q === text) last.id = a.ask_id; if (open.value === e) from.id = a.ask_id }).catch(() => {})
    return
  }
  asking.value = true
  answer.value = null
  try {
    const a = await ask({ ...o, sure: false })
    before = a.ask_id
    if (last.q === text) last.id = a.ask_id
    keepTurn({ q: text, a })
    turns.value = turnsToday()
    if (q.value.trim() === text) answer.value = a
    if (a.kind === 'none') missedNow({ ask: a.ask_id, q: text, page: o.page, lang: o.lang })
  } catch {
    if (q.value.trim() === text) answer.value = { ask_id: 0, via: 'local', why: 'failed', entries: [] }
  }
  asking.value = false
}
const ans = computed(() => {
  const a = answer.value
  if (!a || !cat.value || !a.kind) return null
  const es = a.entries.map(id => cat.value!.entries.find(e => e.id === id)).filter((e): e is Entry => !!e)
  const say = (a.say ?? '').replace(/\{(\d)\}/g, (_, k: string) => es[+k - 1] ? quoted(titleOf(cat.value, es[+k - 1])) : '')
  return { a, es, say: say || (a.kind === 'none' ? t('fh.none') : '') }
})
function vote(v: 'up' | 'down') {
  const a = answer.value
  const id = a?.ask_id ?? 0
  const again = voted.value === v
  voted.value = again ? '' : v
  noted.value = false
  other.value = false
  note.value = ''
  told(id, { feedback: again ? 'none' : v })
  // 👎 taken back, or 👍 after it: it was the answer (review 1184f67 F31-16)
  if (v === 'down' && !again && asked.value) missedNow({ ask: id, q: asked.value, page: route(), lang: shown.value })
  else if (again === (v === 'down') && a?.kind !== 'none') foundNow()
  if (a) { keepTurn({ q: asked.value, a, vote: voted.value }); turns.value = turnsToday() }
}
// 👎: 哪里不对 at a tap (docs/HELPER_GROW_DESIGN.md ZS54), 别的 in a few
// words (ZS18)
const WRONGS: Wrong[] = ['not_this', 'no_button', 'unclear', 'other']
const note = ref('')
const noted = ref(false)
const other = ref(false)
function wrongIs(w: Wrong) {
  const id = answer.value?.ask_id ?? 0
  if (!id) return
  if (w === 'other') { other.value = true; return }
  told(id, { feedback: 'down', wrong: w })
  noted.value = true
}
function sendNote() {
  const id = answer.value?.ask_id ?? 0
  if (!id || !note.value.trim()) return
  told(id, { feedback: 'down', wrong: 'other', note: note.value.trim() })
  noted.value = true
}
// 当天的问答 (§7.7): today's questions, opened again without asking
const turns = ref<Turn[]>(turnsToday())
const todayList = computed(() => turns.value.slice(0, 5))
function reopen(tn: Turn) {
  asked.value = tn.q
  q.value = tn.q
  answer.value = tn.a
  voted.value = tn.vote ?? ''
  noted.value = false
  before = tn.a.ask_id
  last.id = tn.a.ask_id
  last.q = tn.q
}

// the card
const card = computed(() => {
  const e = open.value
  if (!e) return null
  const r = reachOf(e)
  const steps = (e.steps ?? []).map(s => stepWords(cat.value, s))
  // an answer the helper wrote names its entries {1} {2} (docs/HELPER_GROW_DESIGN.md ZS59)
  const say = txt(e.say, cat.value).replace(/\{(\d)\}/g, (_, k: string) => {
    const x = cat.value?.entries.find(y => y.id === e.related?.[+k - 1])
    return x ? quoted(titleOf(cat.value, x)) : ''
  })
  return { e, r, title: titleOf(cat.value, e), where: pathOf(cat.value, e), steps, say, note: txt(e.note, cat.value) }
})
// a permission as the page that gives it calls it: the head office's (hq.ts),
// or the store's; a post ("kitchen") is none, the owner cannot tick it there
const POSTS = ['kitchen', 'warehouse', 'pickup_point']
const atHQ = computed(() => side.value === 'hq')
const permNames = (r: Reach) => r.perms.filter(p => !POSTS.includes(p)).map(p => t((atHQ.value ? 'ls.perm.' : 'rp.p.') + p)).join(' / ')
// a 进阶功能 not on yet (docs/MERCHANT_FEATURES_DESIGN.md GJ13): the owner turns it on there
const why = (r: Reach) => r.why === 'off' ? t('gj.page_off', { name: featureName(r.feature ?? '') }) + (isOwner() ? '' : ' ' + t('gj.page_ask'))
  : r.why === 'login' ? t('fh.why.login') : r.why === 'kind' ? t('fh.why.kind')
  : r.perms[0] === 'owner' ? t('fh.why.owner') : r.perms[0] === 'platform' ? t('fh.why.platform')
  : permNames(r) ? t(atHQ.value ? 'fh.why.perm_hq' : 'fh.why.perm', { perm: permNames(r) }) : t('fh.why.perm_any')
const canGo = computed(() => !!card.value && !card.value.r.why && !!card.value.e.page)
const canShow = computed(() => !!card.value && !card.value.r.why && !!card.value.e.page && (side.value === 'merchant' || side.value === 'hq' || side.value === 'admin') && !!card.value.e.nav?.length)

function openFeature(key: string) {
  closePanel()
  void router.push(featureLink(key))
}
async function go() {
  const e = card.value?.e
  if (!e) return
  going(e.id)
  closePanel()
  await takeMe(e, router, came.value, from.id)
}
async function where() {
  const e = card.value?.e
  if (!e) return
  closePanel()
  // nowhere to see in the menu: its card again, which says where (review bea0966 F31-15)
  if (!await showWhere(e)) openPanel('', e.id)
}
function login() {
  closePanel()
  void router.push({ path: '/account/login', query: { next: router.currentRoute.value.fullPath } })
}
async function copyForOwner() {
  const c = card.value
  if (!c) return
  const text = t(atHQ.value ? 'fh.copy_text_hq' : 'fh.copy_text', { perm: permNames(c.r), what: c.title })
  try { await navigator.clipboard.writeText(text); copied.value = true } catch { copied.value = false }
}
const related = computed(() => (open.value?.related ?? []).map(id => cat.value?.entries.find(e => e.id === id)).filter((e): e is Entry => !!e).slice(0, 3))

// 找不到？问人工客服: the platform's support for a customer, 平台消息 for a store,
// with the question asked (or what is in the box) as a card (ZS31)
const human = computed(() => side.value === 'customer' ? (shared() ? '' : '/me/support') : side.value === 'merchant' ? '/merchant/support' : '')
async function toHuman() {
  const way = human.value
  if (!way) return
  const text = q.value.trim()
  const askID = text ? (last.q === text ? last.id : 0) : last.id
  closePanel()
  // a visitor logs in on the support page first: nothing to take along yet
  if (side.value === 'customer' && visitor()) { void router.push(way); return }
  let to = way
  if (askID || text) {
    try { to = await toSupport({ askID, q: text, page: route(), lang: shown.value, hits: raw.value }) || way } catch { to = way }
  }
  void router.push(to)
}

function clearAll() { forget(); forgetTurns(); turns.value = []; menu.value = false; open.value = null }
const rtl = () => document.documentElement.dir === 'rtl'
const onLeft = computed(() => (helper.prefs.side || (rtl() ? 'left' : 'right')) === 'left')

onMounted(() => { void nextTick(() => box.value?.focus()) })
// what the hippo said, on top when its bubble opened the panel (ZS48)
const saidEntry = computed(() => said.go ? cat.value?.entries.find(e => e.id === said.go) ?? null : null)
onBeforeUnmount(() => { said.text = ''; said.go = '' })
// closed with words in the box and nothing of them pressed: a look-up that
// found nothing (ZS51), the question asked if it was; ten minutes to find it
// on one's own (ZS53). As of the side and the page it was typed on: the panel
// goes away after they did (F31-11)
let typed = { as: asNow(), page: route() }
watch(q, () => { typed = { as: asNow(), page: route() } })
onBeforeUnmount(() => {
  const text = q.value.trim()
  if (text && !open.value && pickedQ.value !== text && !asking.value) {
    const ask = last.q === text ? last.id : 0
    if (!ask) picked({ q: text, entry: '', rank: 0, page: typed.page, lang: shown.value }, typed.as)
    missedNow({ ask, q: text, page: typed.page, lang: shown.value }, typed.as)
  }
  flushPicks()
})
// 提示：偶尔 / 多一点 / 安静 (ZS50)
const TIPS = [['', 'fh.m.tips_some'], ['more', 'fh.m.tips_more'], ['quiet', 'fh.m.tips_quiet']] as const
const tipsOn = computed(() => !!cat.value?.tip_limits?.on && !!cat.value?.tips?.length)
watch(() => helper.query, v => { if (v) { q.value = v; open.value = null } })
// 新功能 (ZS30): what is new for this person, seen once the panel shows it
const fresh = computed(() => cat.value?.tips?.length ? newsNow() : [])
// they may come after the panel (the catalog on its way), and are not to be
// seen under a card or a search (review bea0966 F31-27)
watch(() => open.value || q.value.trim() ? [] : fresh.value.map(x => x.id), ids => { if (ids.length) newsSeen(ids) }, { immediate: true })
function newsPick(tp: Tip) {
  const e = tp.go ? cat.value?.entries.find(x => x.id === tp.go) : null
  if (e) pick(e)
}
// a new store's opening guide, on top (§12.10)
const guideLeft = computed(() => side.value === 'merchant' ? todo.guide : 0)
function toGuide() {
  closePanel()
  void router.push('/merchant/start')
}
</script>

<template>
  <div class="fh-panel" role="dialog" :aria-label="t('fh.name')" data-testid="helper-panel" @keydown.esc.stop="closePanel()">
    <header class="fh-head">
      <button v-if="open" type="button" class="fh-ic" :aria-label="t('fh.back')" data-testid="helper-back" @click="open = null"><span class="rtl-flip">‹</span></button>
      <b class="fh-title">{{ t('fh.name') }}</b>
      <div class="fh-menuwrap">
        <button type="button" class="fh-ic" :aria-label="t('fh.more')" :aria-expanded="menu" data-testid="helper-menu" @click="menu = !menu">⋯</button>
        <div v-if="menu" class="fh-menu" role="menu">
          <button v-if="!onLeft" type="button" role="menuitem" @click="emit('move', 'left'); menu = false">{{ t('fh.m.left') }}</button>
          <button v-else type="button" role="menuitem" @click="emit('move', 'right'); menu = false">{{ t('fh.m.right') }}</button>
          <button v-if="!shared()" type="button" role="menuitem" @click="clearAll">{{ t('fh.m.clear') }}</button>
          <button type="button" role="menuitem" data-testid="helper-look" @click="setLook(look() === 'pet' ? 'plain' : 'pet'); menu = false">{{ t(look() === 'pet' ? 'fh.m.plain' : 'fh.m.pet') }}</button>
          <div v-if="tipsOn" class="fh-tipsrow" role="group" :aria-label="t('fh.m.tips')">
            <span class="muted">{{ t('fh.m.tips') }}</span>
            <button v-for="[v, k] in TIPS" :key="v" type="button" role="menuitemradio" :aria-checked="helper.prefs.tips === v" :class="{ on: helper.prefs.tips === v }"
              :data-testid="'helper-tips-' + (v || 'some')" @click="setTips(v)">{{ t(k) }}</button>
          </div>
          <button type="button" role="menuitem" class="bad" data-testid="helper-off" @click="menu = false; emit('close-ask')">{{ t('fh.m.off') }}</button>
        </div>
      </div>
      <button type="button" class="fh-ic" :aria-label="t('fh.close')" data-testid="helper-x" @click="closePanel()">×</button>
    </header>

    <div v-if="!open" class="fh-search">
      <input ref="box" v-model="q" type="search" enterkeyhint="search" autocomplete="off" :placeholder="t('fh.ph.' + side)"
        :aria-label="t('fh.search')" data-testid="helper-q" @keydown="onKey">
      <button v-if="q.trim()" type="button" class="fh-askbtn" :disabled="asking" data-testid="helper-ask" @click="askNow">{{ t('fh.ask') }}</button>
    </div>

    <div class="fh-body">
      <!-- a card -->
      <div v-if="card" class="fh-card" data-testid="helper-card" :data-id="card.e.id">
        <h3>{{ card.title }}</h3>
        <p v-if="card.say" class="fh-say">{{ card.say }}</p>
        <p v-if="card.where.length" class="fh-where"><span class="muted">{{ t('fh.where') }}</span>{{ card.where.join(' › ') }}</p>
        <ol v-if="card.steps.length" class="fh-steps"><li v-for="(s, i) in card.steps" :key="i">{{ s }}</li></ol>
        <p v-if="unseen" class="fh-note" data-testid="helper-unseen">{{ t('fh.unseen') }}</p>
        <p v-if="card.r.why" class="fh-why" data-testid="helper-why">{{ why(card.r) }}</p>
        <p v-if="card.e.hq" class="fh-note">{{ t('fh.why.hq') }}</p>
        <p v-if="card.e.member" class="fh-note">{{ t('fh.why.member') }}</p>
        <p v-if="card.note" class="fh-note">{{ card.note }}</p>
        <div class="fh-acts">
          <button v-if="canGo" type="button" class="btn primary small" data-testid="helper-go" @click="go">{{ t('fh.go') }}</button>
          <button v-if="canShow" type="button" class="btn small" data-testid="helper-show" @click="where">{{ t('fh.show') }}</button>
          <button v-if="card.r.why === 'login'" type="button" class="btn primary small" data-testid="helper-login" @click="login">{{ t('fh.login') }}</button>
          <button v-if="card.r.why === 'off' && isOwner()" type="button" class="btn primary small" data-testid="helper-feature" @click="openFeature(card.r.feature ?? '')">{{ t('gj.page_open') }}</button>
          <button v-if="card.r.why === 'perm' && card.r.perms[0] !== 'owner' && card.r.perms[0] !== 'platform'" type="button" class="btn small" data-testid="helper-copy" @click="copyForOwner">{{ t((copied ? 'fh.copied' : 'fh.copy') + (atHQ ? '_hq' : '')) }}</button>
        </div>
        <div v-if="related.length" class="fh-rel">
          <button v-for="e in related" :key="e.id" type="button" class="fh-chip" @click="pick(e)">{{ titleOf(cat, e) }}</button>
        </div>
      </div>

      <!-- nothing to look in yet (F31-10) -->
      <p v-else-if="!cat && !helper.noCat" class="fh-think" role="status" data-testid="helper-loading">{{ t('loading') }}</p>
      <div v-else-if="!cat" class="fh-none" data-testid="helper-nocat">
        <p>{{ t('fh.no_cat') }}</p>
        <button type="button" class="btn small" data-testid="helper-cat-again" @click="loadCat()">{{ t('retry') }}</button>
      </div>

      <!-- what it found -->
      <template v-else-if="q.trim()">
        <p v-if="asking" class="fh-think" role="status" data-testid="helper-thinking">{{ t('fh.thinking') }}</p>
        <div v-else-if="ans" class="fh-ans" data-testid="helper-answer" :data-kind="ans.a.kind" :data-via="ans.a.via">
          <p class="fh-ans-say">{{ ans.say }}</p>
          <button v-for="e in ans.es" :key="e.id" type="button" class="fh-hit" :class="{ off: !usable(e) }" data-testid="helper-ans-hit" :data-id="e.id"
            @click="pick(e, ans.a.ask_id, 0)">
            <span class="fh-t">{{ titleOf(cat, e) }}</span>
            <small v-if="!usable(e)" class="fh-w">{{ why(reachOf(e)) }}</small>
            <small v-else-if="pathOf(cat, e).length > 1" class="fh-w">{{ pathOf(cat, e).join(' › ') }}</small>
          </button>
          <p v-if="ans.a.kind === 'none' && ans.a.noted" class="fh-near muted" data-testid="helper-wish-noted">{{ t('fh.wish_noted') }}</p>
          <p v-if="ans.a.kind === 'none' && hits.length" class="fh-near muted">{{ t('fh.nearest') }}</p>
          <div v-if="ans.a.via !== 'local'" class="fh-vote">
            <span class="muted">{{ t(voted ? 'fh.voted' : 'fh.vote') }}</span>
            <button type="button" :class="{ on: voted === 'up' }" :aria-label="t('fh.up')" :aria-pressed="voted === 'up'" data-testid="helper-up" @click="vote('up')">👍</button>
            <button type="button" :class="{ on: voted === 'down' }" :aria-label="t('fh.down')" :aria-pressed="voted === 'down'" data-testid="helper-down" @click="vote('down')">👎</button>
          </div>
          <div v-if="voted === 'down' && !noted && !other" class="fh-wrongs" role="group" :aria-label="t('fh.w.q')" data-testid="helper-wrongs">
            <span class="muted">{{ t('fh.w.q') }}</span>
            <button v-for="w in WRONGS" :key="w" type="button" class="fh-chip" :data-testid="'helper-wrong-' + w" @click="wrongIs(w)">{{ t('fh.w.' + w) }}</button>
          </div>
          <form v-else-if="voted === 'down' && !noted" class="fh-note-box" data-testid="helper-note" @submit.prevent="sendNote">
            <input v-model="note" type="text" maxlength="200" :placeholder="t('fh.wrong')" :aria-label="t('fh.wrong')" data-testid="helper-note-text">
            <button type="submit" class="btn small" :disabled="!note.trim()" data-testid="helper-note-send">{{ t('fh.send') }}</button>
          </form>
          <p v-else-if="voted === 'down'" class="fh-near muted" data-testid="helper-noted">{{ t('fh.thanks') }}</p>
        </div>
        <p v-else-if="answer && answer.why && answer.why !== 'sure'" class="fh-only muted" data-testid="helper-local" :data-why="answer.why">
          {{ t(answer.why === 'limit' || answer.why === 'budget' ? 'fh.only_today' : 'fh.only_words') }}</p>
        <section v-for="g in grouped" :key="g.g" class="fh-group">
          <h4>{{ t('fh.g.' + g.g) }}</h4>
          <button v-for="e in g.list" :key="e.id" type="button" class="fh-hit" :class="{ off: !usable(e), sel: flat[sel] === e }"
            :data-testid="'helper-hit'" :data-id="e.id" @click="pick(e, 0, flat.indexOf(e) + 1)" @mouseenter="sel = flat.indexOf(e)">
            <span class="fh-t">{{ titleOf(cat, e) }}</span>
            <small v-if="!usable(e)" class="fh-w">{{ why(reachOf(e)) }}</small>
            <small v-else-if="pathOf(cat, e).length > 1" class="fh-w">{{ pathOf(cat, e).join(' › ') }}</small>
          </button>
        </section>
        <div v-if="!hits.length && !asking && ans?.a.kind !== 'none'" class="fh-none" data-testid="helper-none">
          <p><b>{{ t('fh.none') }}</b></p>
          <p v-if="answer?.noted" class="muted" data-testid="helper-wish-noted">{{ t('fh.wish_noted') }}</p>
          <p v-else class="muted">{{ t('fh.none_try') }}</p>
        </div>
      </template>

      <!-- before typing -->
      <template v-else>
        <button v-if="guideLeft" type="button" class="fh-guide" data-testid="helper-guide" @click="toGuide">
          <span>{{ t('fh.guide_left', { n: guideLeft }) }}</span><b>{{ t('fh.guide_go') }} ›</b>
        </button>
        <div v-if="said.text" class="fh-said" data-testid="helper-said">
          <p><b>{{ t('fh.b.said') }}</b>{{ said.text }}</p>
          <button v-if="saidEntry" type="button" class="fh-hit" @click="pick(saidEntry)"><span class="fh-t">{{ titleOf(cat, saidEntry) }}</span></button>
        </div>
        <button v-if="tipsOn && resting()" type="button" class="fh-quietline" data-testid="helper-unquiet" @click="unquiet()">{{ t('fh.quiet_line') }}</button>
        <section v-if="fresh.length" class="fh-group" data-testid="helper-news">
          <h4>{{ t('fh.news') }}</h4>
          <button v-for="tp in fresh" :key="tp.id" type="button" class="fh-hit fh-news" :data-tip="tp.id" @click="newsPick(tp)"><span class="fh-t">{{ words(tp) }}</span></button>
        </section>
        <section v-if="here.length" class="fh-group">
          <h4>{{ t('fh.on_page') }}</h4>
          <button v-for="e in here" :key="e.id" type="button" class="fh-hit" :class="{ off: !usable(e) }" @click="pick(e)"><span class="fh-t">{{ titleOf(cat, e) }}</span></button>
        </section>
        <section v-if="todayList.length" class="fh-group" data-testid="helper-today">
          <h4>{{ t('fh.today') }}</h4>
          <button v-for="tn in todayList" :key="tn.a.ask_id" type="button" class="fh-hit" data-testid="helper-today-q" :data-id="tn.a.ask_id" @click="reopen(tn)">
            <span class="fh-t">{{ tn.q }}</span>
            <small v-if="tn.a.entries.length && cat" class="fh-w">{{ tn.a.entries.map(id => cat!.entries.find(e => e.id === id)).filter(e => !!e).map(e => titleOf(cat, e!)).join(' · ') }}</small>
          </button>
        </section>
        <section v-if="lately.length" class="fh-group">
          <h4>{{ t('fh.recent') }}</h4>
          <button v-for="e in lately" :key="e.id" type="button" class="fh-hit" :class="{ off: !usable(e) }" @click="pick(e)"><span class="fh-t">{{ titleOf(cat, e) }}</span></button>
        </section>
        <p v-if="!here.length && !lately.length && !todayList.length" class="muted fh-hint">{{ t('fh.hint') }}</p>
      </template>
    </div>

    <footer class="fh-foot">
      <button v-if="human" type="button" class="btn link small" data-testid="helper-human" @click="toHuman">{{ t('fh.human') }}</button>
      <span v-else-if="side === 'customer'" class="small muted">{{ t('fh.human_desk') }}</span>
    </footer>
  </div>
</template>

<style scoped>
.fh-panel { position: fixed; z-index: 95; background: #fffdf9; color: #2f1810; display: flex; flex-direction: column; box-shadow: 0 16px 48px rgba(40, 14, 8, .28);
  left: 0; right: 0; bottom: 0; height: 80vh; height: 80dvh; border-radius: 16px 16px 0 0; padding-bottom: env(safe-area-inset-bottom); }
@media (min-width: 720px) {
  .fh-panel { left: auto; right: 16px; bottom: 16px; width: 400px; height: min(640px, calc(100vh - 32px)); border-radius: 14px; }
  .fh-panel.left { right: auto; left: 16px; }
}
.fh-head { display: flex; align-items: center; gap: 6px; padding: 10px 10px 6px 14px; border-bottom: 1px solid #f1e4d4; }
.fh-title { flex: 1; font-size: 16px; }
.fh-ic { background: none; border: 0; font-size: 20px; line-height: 1; width: 34px; height: 34px; border-radius: 8px; color: #6b4a3a; cursor: pointer; }
.fh-ic:hover, .fh-ic:focus-visible { background: #f6ead9; }
.fh-menuwrap { position: relative; }
.fh-menu { position: absolute; inset-inline-end: 0; top: 36px; background: #fff; border-radius: 10px; box-shadow: 0 8px 24px rgba(0, 0, 0, .18); min-width: 170px; padding: 6px; z-index: 2; display: flex; flex-direction: column; }
.fh-menu button { text-align: start; background: none; border: 0; padding: 9px 10px; border-radius: 8px; font-size: 14px; cursor: pointer; color: inherit; }
.fh-menu button:hover { background: #f6ead9; }
.fh-menu .bad { color: #b3261e; }
.fh-tipsrow { display: flex; align-items: center; gap: 4px; padding: 6px 10px; flex-wrap: wrap; font-size: 13px; }
.fh-tipsrow button { padding: 4px 8px; border: 1px solid #ecd9bf; border-radius: 12px; font-size: 13px; }
.fh-tipsrow button.on { background: #a02c20; border-color: #a02c20; color: #fff; }
.fh-guide { display: flex; width: 100%; justify-content: space-between; align-items: center; gap: 8px; background: #fdf0ee; border: 1px solid #f1c6bd; color: #8a2412;
  border-radius: 12px; padding: 10px 12px; margin-bottom: 10px; font: inherit; font-size: 14px; cursor: pointer; text-align: start; }
.fh-news .fh-t { font-weight: 400; white-space: normal; }
.fh-said { background: #fff6e3; border: 1px solid #f0d9a8; border-radius: 12px; padding: 10px 12px; margin-bottom: 10px; }
.fh-said p { margin: 0 0 6px; font-size: 14px; }
.fh-quietline { display: block; width: 100%; text-align: start; background: #f8f1e7; border: 1px dashed #e0c9a6; border-radius: 10px; padding: 8px 12px;
  color: #6b4a3a; font-size: 13px; margin-bottom: 10px; cursor: pointer; }
.fh-search { padding: 10px 14px 4px; position: relative; }
.fh-search input { width: 100%; box-sizing: border-box; border: 1.5px solid #e2c9a6; border-radius: 10px; padding: 10px 12px; padding-inline-end: 64px; font-size: 15px; background: #fff; }
.fh-askbtn { position: absolute; inset-inline-end: 20px; top: 15px; border: 0; background: #a02c20; color: #fff; border-radius: 8px; padding: 6px 12px; font-size: 14px; cursor: pointer; }
.fh-askbtn:disabled { opacity: .6; }
.fh-think { margin: 10px 4px; font-size: 14px; color: #8b6f5f; }
.fh-ans { background: #fff6e3; border: 1px solid #f0d9a8; border-radius: 12px; padding: 10px 8px 6px; margin: 8px 0 4px; }
.fh-ans-say { margin: 0 4px 6px; font-size: 14.5px; line-height: 1.6; }
.fh-near { margin: 6px 4px 0; font-size: 12.5px; }
.fh-vote { display: flex; align-items: center; justify-content: flex-end; gap: 4px; font-size: 12.5px; margin-top: 2px; }
.fh-vote button { background: none; border: 1px solid transparent; border-radius: 8px; padding: 2px 6px; font-size: 15px; cursor: pointer; filter: grayscale(.6); }
.fh-vote button.on { border-color: #e0c9a6; background: #fff; filter: none; }
.fh-note-box { display: flex; gap: 6px; margin-top: 6px; }
.fh-wrongs { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; margin-top: 6px; font-size: 12.5px; }
.fh-wrongs .fh-chip { background: #fff; border: 1px solid #e6d3b8; }
.fh-note-box input { flex: 1; min-width: 0; padding: 6px 10px; border: 1px solid #e6d3b8; border-radius: 8px; font-size: 13.5px; background: #fff; }
.fh-only { margin: 8px 4px; font-size: 13px; }
.fh-search input:focus { outline: none; border-color: #a02c20; }
.fh-body { flex: 1; overflow-y: auto; padding: 6px 14px 10px; }
.fh-group h4 { font-size: 12px; color: #9a6b4f; margin: 12px 0 4px; font-weight: 600; }
.fh-hit { display: flex; flex-direction: column; gap: 2px; width: 100%; text-align: start; background: none; border: 0; border-radius: 10px; padding: 9px 10px; cursor: pointer; color: inherit; }
.fh-hit:hover, .fh-hit.sel { background: #f8eddf; }
.fh-hit .fh-t { font-size: 14.5px; }
.fh-hit .fh-w { font-size: 12px; color: #8b6f5f; }
.fh-hit.off .fh-t { color: #9b8b80; }
.fh-none { padding: 18px 4px; }
.fh-hint { padding: 16px 4px; font-size: 13.5px; }
.fh-card h3 { font-size: 17px; margin: 8px 0 6px; }
.fh-say { line-height: 1.65; margin: 0 0 8px; font-size: 14.5px; }
.fh-where { font-size: 13.5px; margin: 0 0 8px; }
.fh-steps { margin: 0 0 8px; padding-inline-start: 20px; line-height: 1.7; font-size: 14px; }
.fh-why { background: #fff4e5; border-radius: 8px; padding: 8px 10px; font-size: 13.5px; color: #8a4b0f; margin: 4px 0 8px; }
.fh-note { font-size: 12.5px; color: #8b6f5f; margin: 0 0 6px; }
.fh-acts { display: flex; gap: 8px; flex-wrap: wrap; margin: 10px 0; }
.fh-rel { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 6px; }
.fh-chip { background: #f6ead9; border: 0; border-radius: 999px; padding: 5px 12px; font-size: 13px; cursor: pointer; color: inherit; }
.fh-foot { border-top: 1px solid #f1e4d4; padding: 8px 14px; text-align: center; }
</style>
