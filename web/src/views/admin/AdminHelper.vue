<script setup lang="ts">
// The platform's page of the helper, "系统 → 功能助手" (docs/HELPER_DESIGN.md
// §13, 第四批上): six tabs. 概况 counts the questions; 没找到的问题 puts the
// alike ones the helper did not find together, to make a word, an answer or
// a "没有" of; 最难找的地方 is what people had to ask for most; 同义词和答案
// is what the platform added (ZS28); 设置 and 提示 are the HELPER_* keys of
// /admin/settings, and how each tip does (ZS47); 提示 also has the
// platform's own tips and its holiday calendar (§12.9, 第四批下: HelperOwnTip,
// HelperHolidays). Nothing here is money.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { del, get, post, put } from '../../api'
import { t } from '../../i18n'
import { usd } from './aiUsage'
import { fmtDateTime } from './util'
import HelperHolidays from './HelperHolidays.vue'
import HelperOwnTip from './HelperOwnTip.vue'
import HelperEval from './HelperEval.vue'
import HelperGrow from './HelperGrow.vue'
import {
  ASK_KEYS, LEARN_KEYS, LEARN_KINDS, SIDES, TIP_KEYS, TIP_SIDES, askLimits, askLimitsText, langName, learnKinds, learnKindsText, learnLimits, learnLimitsText, learnWhy,
  pct, tipLimits, tipLimitsText, wordsOf,
  type Added, type AskLimits, type Card, type Hard, type LearnLimits, type Miss, type MissLearn, type OwnTip, type OwnTipForm, type Overview, type Pick, type Side,
  type TipLimits, type TipRow,
} from './helperAdmin'

// 成长 (docs/HELPER_GROW_DESIGN.md §12): what the helper keeps to learn from
type Tab = 'overview' | 'grow' | 'misses' | 'hard' | 'added' | 'settings' | 'tips' | 'eval'
const TABS: Tab[] = ['overview', 'grow', 'misses', 'hard', 'added', 'settings', 'tips', 'eval']
const tab = ref<Tab>('overview')
const days = ref<1 | 7 | 30>(7)
const side = ref<Side | ''>('')
const error = ref(''), note = ref(''), going = ref(0)
const busy = computed(() => going.value > 0)

// run does a change and says ok when it is done; undefined when it did not
// go through: what is on the page stays as it was typed, under why
// (review bea0966 F31-2)
async function run<T>(fn: () => Promise<T>, ok = ''): Promise<{ r: T } | undefined> {
  going.value++; error.value = ''; note.value = ''
  try { const r = await fn(); note.value = ok; return { r } } catch (e) { error.value = (e as Error).message } finally { going.value-- }
}
// change is run, then the list anew
async function change(fn: () => Promise<unknown>, ok: string, after: () => Promise<unknown>) { if (await run(fn, ok)) await after() }
// read asks for what a part of the page shows; an answer that a later
// question overtook is dropped (review bea0966 F31-30)
const turn: Record<string, number> = {}
async function read<T>(part: string, path: string, put: (v: T) => void) {
  const n = turn[part] = (turn[part] ?? 0) + 1
  going.value++
  try {
    const v = await get<T>(path)
    if (turn[part] === n) { error.value = ''; put(v) }
  } catch (e) { if (turn[part] === n) error.value = (e as Error).message } finally { going.value-- }
}

// ---- 概况 ----
const ov = ref<Overview | null>(null)
const loadOverview = () => read<Overview>('overview', `/admin/helper/overview?days=${days.value}`, v => { ov.value = v })
const whyKeys = computed(() => Object.keys(ov.value?.why ?? {}).sort())

// ---- 没找到的问题 ----
const misses = ref<Miss[]>([])
const loadMisses = () => read<{ items: Miss[] }>('misses', `/admin/helper/misses?days=${days.value}&side=${side.value}`, v => { misses.value = v.items })
const wordFor = ref<{ miss: Miss; entry: string; lang: string; word: string; q: string } | null>(null)
function makeWord(m: Miss) { wordFor.value = { miss: m, entry: m.gave[0]?.id ?? '', lang: m.lang || 'zh', word: m.text, q: '' }; void pickOf(m.side) }
async function saveWord() {
  const w = wordFor.value
  if (!w) return
  await change(() => post('/admin/helper/words', { side: w.miss.side, entry: w.entry, lang: w.lang, word: w.word, asks: w.miss.asks }), t('ad.fh.a.saved'),
    () => { wordFor.value = null; return loadMisses() })
}
function makeCard(m: Miss, kind: 'answer' | 'none') {
  // the side first: another side's page has no form open (review bea0966 F31-1)
  showAdded(m.side)
  editCard({ side: m.side, kind, title: { [m.lang || 'zh']: m.text }, say: {}, words: { [m.lang || 'zh']: [m.text] }, related: m.related.map(g => g.id), kinds: [], asks: m.asks })
  tab.value = 'added'
}
async function ignore(m: Miss) {
  const done = await run(() => post<{ ignored: number }>('/admin/helper/misses/ignore', { asks: m.asks }))
  if (done) { note.value = t('ad.fh.m.ignored', { n: done.r.ignored }); misses.value = misses.value.filter(x => x !== m) }
}

// ---- 最难找的地方 ----
const hard = ref<Hard[]>([])
const openHard = ref(''), asked = ref<string[]>([])
const loadHard = () => read<{ items: Hard[] }>('hard', `/admin/helper/hardest?days=${days.value}&side=${side.value}`, v => { hard.value = v.items })
async function toggleHard(h: Hard) {
  const k = h.side + ' ' + h.entry
  if (openHard.value === k) { openHard.value = ''; return }
  openHard.value = k; asked.value = []
  await read<{ items: string[] }>('asked', `/admin/helper/hardest/asked?days=${days.value}&side=${h.side}&entry=${encodeURIComponent(h.entry)}`, v => { asked.value = v.items })
}

// ---- 同义词和答案 ----
const sideAdded = ref<Side>('merchant')
const added = ref<Added | null>(null)
const picks = reactive<Partial<Record<Side, Pick[]>>>({})
async function pickOf(s: Side) {
  if (!picks[s]) await read<Added>('picks', `/admin/helper/added?side=${s}`, v => { picks[s] = v.entries })
}
function loadAdded() {
  const s = sideAdded.value
  return read<Added>('added', `/admin/helper/added?side=${s}`, v => { added.value = v; picks[s] = v.entries })
}
// showAdded turns to another side: nothing half written of the side before stays
function showAdded(s: Side) {
  if (s === sideAdded.value) return
  form.value = null; newWord.entry = ''; newWord.q = ''
  sideAdded.value = s
}
interface CardForm { id?: number; side: Side; kind: 'answer' | 'none'; title: Record<string, string>; say: Record<string, string>; words: Record<string, string[]>; related: string[]; kinds: string[]; asks: number[] }
const form = ref<CardForm | null>(null)
const wordBox = reactive<Record<string, string>>({ zh: '', en: '' })
const find = ref('')
function editCard(c: CardForm) {
  form.value = { ...c, title: { ...c.title }, say: { ...c.say }, related: [...c.related], kinds: [...c.kinds] }
  wordBox.zh = (c.words.zh ?? []).join('\n'); wordBox.en = (c.words.en ?? []).join('\n')
  find.value = ''
}
function editSaved(c: Card) {
  editCard({ id: c.id, side: c.side, kind: c.kind, title: c.title, say: c.say, words: c.words, related: c.related.map(r => r.id), kinds: c.kinds, asks: [] })
}
const others = computed(() => (added.value?.langs ?? []).filter(l => l !== 'zh' && l !== 'en'))
const found = computed(() => {
  const q = find.value.trim().toLowerCase(), all = picks[form.value?.side ?? sideAdded.value] ?? []
  if (!q) return []
  return all.filter(p => !form.value?.related.includes(p.id) && (p.title.toLowerCase().includes(q) || p.where.toLowerCase().includes(q) || p.id.includes(q))).slice(0, 8)
})
const titleOf = (id: string) => (picks[form.value?.side ?? sideAdded.value] ?? []).find(p => p.id === id)?.title ?? id
async function saveCard() {
  const f = form.value
  if (!f) return
  const words: Record<string, string[]> = { ...f.words, zh: wordsOf(wordBox.zh), en: wordsOf(wordBox.en) }
  const body = { side: f.side, kind: f.kind, title: f.title, say: f.say, words, related: f.related, kinds: f.kinds, asks: f.asks }
  await change(() => (f.id ? put(`/admin/helper/cards/${f.id}`, body) : post('/admin/helper/cards', body)), t('ad.fh.a.saved'),
    () => { form.value = null; return loadAdded() })
}
async function dropCard(c: Card) {
  if (confirm(t('ad.fh.a.delete_q'))) await change(() => del(`/admin/helper/cards/${c.id}`), '', loadAdded)
}
const newWord = reactive({ entry: '', lang: 'zh', word: '', q: '' })
const wordPicks = computed(() => {
  const q = newWord.q.trim().toLowerCase()
  return q ? (picks[sideAdded.value] ?? []).filter(p => p.title.toLowerCase().includes(q) || p.where.toLowerCase().includes(q)).slice(0, 8) : []
})
async function addWord() {
  await change(() => post('/admin/helper/words', { side: sideAdded.value, entry: newWord.entry, lang: newWord.lang, word: newWord.word }), t('ad.fh.a.saved'),
    () => { newWord.word = ''; newWord.entry = ''; newWord.q = ''; return loadAdded() })
}
async function dropWord(id: number) {
  if (confirm(t('ad.fh.a.delete_q'))) await change(() => del(`/admin/helper/words/${id}`), '', loadAdded)
}

// ---- 设置 and the tips' switch: keys of /admin/settings ----
interface Setting { key: string; group: string; value: string }
const keys = reactive<Record<string, string>>({})
const limits = ref<AskLimits>(askLimits(''))
const tipNums = ref<TipLimits>(tipLimits(''))
// 自动学 (docs/HELPER_GROW_DESIGN.md §12 4., 第二批): its numbers and kinds
const learnNums = ref<LearnLimits>(learnLimits(''))
const learnOn = ref<string[]>(learnKinds(''))
// have: they have come. Until then there is nothing to change or save: all
// of them went out empty, and a side that was off was on (review bea0966 F31-3).
const have = ref(false)
const loadSettings = () => read<{ items: Setting[] }>('settings', '/admin/settings', v => {
  for (const s of v.items) if (s.group === 'helper') keys[s.key] = s.value
  limits.value = askLimits(keys.HELPER_LIMITS ?? '')
  tipNums.value = tipLimits(keys.HELPER_TIP_LIMITS ?? '')
  learnNums.value = learnLimits(keys.HELPER_LEARN_LIMITS ?? '')
  learnOn.value = learnKinds(keys.HELPER_LEARN_KINDS ?? '')
  have.value = true
})
const onOf = (k: string) => keys[k] !== 'false'
function flip(k: string, on: boolean) { keys[k] = on ? 'true' : 'false' }
async function saveSettings(which: string[]) {
  if (!have.value) return
  const values: Record<string, string> = {}
  for (const k of which) values[k] = keys[k] ?? ''
  if (which.includes('HELPER_LIMITS')) values.HELPER_LIMITS = askLimitsText(limits.value)
  if (which.includes('HELPER_TIP_LIMITS')) values.HELPER_TIP_LIMITS = tipLimitsText(tipNums.value)
  if (which.includes('HELPER_LEARN_LIMITS')) values.HELPER_LEARN_LIMITS = learnLimitsText(learnNums.value)
  if (which.includes('HELPER_LEARN_KINDS')) values.HELPER_LEARN_KINDS = learnKindsText(learnOn.value)
  await change(() => put('/admin/settings', { values }), t('ad.fh.s.saved'), loadSettings)
}
const SETTING_KEYS = ['HELPER_CUSTOMER_ON', 'HELPER_MERCHANT_ON', 'HELPER_WORK_ON', 'HELPER_ADMIN_ON', 'HELPER_MODEL_ON', 'HELPER_ASK_TEACH', 'HELPER_LOOK', 'HELPER_LIMITS', 'HELPER_DAY_BUDGET',
  'HELPER_LEARN_ON', 'HELPER_LEARN_KINDS', 'HELPER_LEARN_LIMITS', 'HELPER_LEARN_AT', 'HELPER_LEARN_REVIEW']
// an answer the hippo wrote names its places {1} {2} (docs/HELPER_GROW_DESIGN.md ZS59)
const cardSay = (c: Card) => (c.say.zh ?? '').replace(/\{(\d)\}/g, (_, k: string) => '「' + (c.related[+k - 1]?.title ?? '') + '」')
const SIDE_KEYS: [string, string][] = [['HELPER_CUSTOMER_ON', 'customer'], ['HELPER_MERCHANT_ON', 'merchant'], ['HELPER_WORK_ON', 'work'], ['HELPER_ADMIN_ON', 'admin']]

// ---- 提示 ----
const tips = ref<TipRow[]>([])
const rules = ref({ shown: 200, ignored: 0.8 })
const loadTips = () => read<{ items: TipRow[]; rules: { shown: number; ignored: number } }>('tips', `/admin/helper/tips?days=${days.value}&side=${side.value}`,
  r => { tips.value = r.items; rules.value = r.rules })
const pauseTip = (x: TipRow, paused: boolean) => change(() => post(`/admin/helper/tips/${encodeURIComponent(x.id)}/${paused ? 'pause' : 'resume'}`), '', loadTips)
// the platform's own tips (§12.9): the form, a change of one, gone
const ownForm = ref<{ edit: OwnTip | null } | null>(null)
const holOpen = ref(false)
function newOwn() { ownForm.value = { edit: null }; window.scrollTo({ top: 0 }) }
async function editOwn(x: TipRow) {
  await read<OwnTipForm>('own', `/admin/helper/own-tips?side=${x.side}`, r => {
    const tip = r.tips.find(o => o.id === x.n)
    if (tip) ownForm.value = { edit: tip }
  })
}
function ownDone(saved: boolean) {
  ownForm.value = null
  if (saved) { note.value = t('ad.fh.a.saved'); void loadTips() }
}
async function dropOwn(x: TipRow) {
  if (confirm(t('ad.fh.a.delete_q'))) await change(() => del(`/admin/helper/own-tips/${x.n}`), t('ad.fh.a.saved'), loadTips)
}

function load() {
  switch (tab.value) {
    case 'overview': return loadOverview()
    case 'misses': return loadMisses()
    case 'hard': return loadHard()
    case 'added': return loadAdded()
    case 'settings': return loadSettings()
    case 'tips': return Promise.all([loadTips(), loadSettings()])
  }
}
watch(tab, v => {
  note.value = ''; error.value = ''
  // the tips are not said on the platform's own side
  if (v === 'tips' && side.value === 'admin') side.value = ''
  void load()
})
// another time or side is another list; the settings typed next to it stay
watch([days, side], () => { note.value = ''; void (tab.value === 'tips' ? loadTips() : load()) })
watch(sideAdded, () => { void loadAdded() })
onMounted(load)
const sideName = (s: string) => t('ad.fh.side.' + s)
// what the learning made of a group not found
function missLearn(l: MissLearn): string {
  if (l.kind === 'wish') return t('ad.fh.m.l.wish', { s: t('ad.fh.wi.st.' + l.status) })
  const why = !l.why ? '' : learnWhy(l.why) === 'conflict' ? t('ad.fh.l.why.conflict_any') : t('ad.fh.l.why.' + learnWhy(l.why))
  if (l.status) return t('ad.fh.m.l.' + l.status, { e: l.entry?.title ?? '', why })
  return l.short > 0 ? t('ad.fh.m.l.short', { n: Math.ceil(l.short) }) : t('ad.fh.m.l.enough')
}
</script>

<template>
  <div class="adm-page adm-fh" data-testid="admin-helper">
    <p class="muted small" style="margin:0">{{ t('ad.fh.sub') }}</p>
    <div class="row wrap">
      <div class="tabs">
        <button v-for="k in TABS" :key="k" :class="{ on: tab === k }" :data-testid="'fh-tab-' + k" @click="tab = k">{{ t('ad.fh.tab.' + k) }}</button>
      </div>
      <select v-if="tab === 'grow'" v-model="side" class="fh-auto" data-testid="fh-side">
        <option value="">{{ t('ad.fh.all_sides') }}</option>
        <option v-for="s in SIDES" :key="s" :value="s">{{ sideName(s) }}</option>
      </select>
      <template v-if="tab === 'overview' || tab === 'misses' || tab === 'hard' || tab === 'tips'">
        <div class="tabs">
          <button v-for="d in [1, 7, 30] as const" :key="d" :class="{ on: days === d }" :data-testid="'fh-days-' + d" @click="days = d">{{ t('ad.fh.d' + d) }}</button>
        </div>
        <select v-if="tab !== 'overview'" v-model="side" class="fh-auto" data-testid="fh-side">
          <option value="">{{ t('ad.fh.all_sides') }}</option>
          <option v-for="s in (tab === 'tips' ? TIP_SIDES : SIDES)" :key="s" :value="s">{{ sideName(s) }}</option>
        </select>
      </template>
    </div>
    <div v-if="error" class="banner bad" data-testid="fh-error">{{ error }}</div>
    <div v-if="note" class="banner ok" data-testid="fh-note">{{ note }}</div>

    <!-- 概况 -->
    <template v-if="tab === 'overview' && ov">
      <div v-if="!ov.model" class="banner warn">{{ t('ad.fh.model_off') }}</div>
      <div v-if="!ov.tips" class="banner warn">{{ t('ad.fh.tips_off') }}</div>
      <div class="fh-kpis">
        <div v-for="p in ov.periods" :key="p.days" class="card" :data-testid="'fh-period-' + p.days">
          <h3>{{ t('ad.fh.d' + p.days) }}</h3>
          <div class="fh-kpi"><small>{{ t('ad.fh.c.asks') }}</small><b>{{ p.asks }}</b></div>
          <div class="fh-kpi"><small>{{ t('ad.fh.c.sure') }}</small><span>{{ p.sure }}</span></div>
          <div class="fh-kpi"><small>{{ t('ad.fh.c.model') }}</small><span>{{ p.model }}</span></div>
          <div v-if="p.card" class="fh-kpi"><small>{{ t('ad.fh.c.card') }}</small><span>{{ p.card }}</span></div>
          <div class="fh-kpi"><small>{{ t('ad.fh.c.found') }}</small><b>{{ pct(p.found, p.asks) }}</b></div>
          <div class="fh-kpi"><small>{{ t('ad.fh.c.support') }}</small><span>{{ p.support }}</span></div>
          <div class="fh-kpi"><small>{{ t('ad.fh.c.votes') }}</small><span>{{ p.up }} / {{ p.down }}</span></div>
          <div class="fh-kpi"><small>{{ t('ad.fh.c.cost') }}</small><span>{{ usd(p.cost_usd) }}</span></div>
        </div>
      </div>
      <p class="muted small">{{ t('ad.fh.found_hint') }} · {{ t('ad.fh.c.budget', { v: ov.budget_usd }) }}</p>
      <div v-if="!ov.sides.length" class="card muted">{{ t('ad.fh.nothing') }}</div>
      <template v-else>
        <div v-for="part in [{ k: 'by_side', rows: ov.sides, name: sideName }, { k: 'by_lang', rows: ov.langs, name: langName }]" :key="part.k" class="card flush">
          <div class="head"><h3>{{ t('ad.fh.' + part.k) }} · {{ t('ad.fh.d' + ov.days) }}</h3></div>
          <table class="data" :data-testid="'fh-' + part.k">
            <thead><tr><th></th><th class="right">{{ t('ad.fh.c.asks') }}</th><th class="right">{{ t('ad.fh.c.sure') }}</th><th class="right">{{ t('ad.fh.c.model') }}</th><th class="right">{{ t('ad.fh.c.card') }}</th>
              <th class="right">{{ t('ad.fh.c.local') }}</th><th class="right">{{ t('ad.fh.c.none') }}</th><th class="right">{{ t('ad.fh.c.clicked') }}</th>
              <th class="right">{{ t('ad.fh.c.found') }}</th><th class="right">{{ t('ad.fh.c.support') }}</th><th class="right">{{ t('ad.fh.c.votes') }}</th></tr></thead>
            <tbody>
              <tr v-for="r in part.rows" :key="r.key"><td>{{ part.name(r.key) }}</td><td class="right">{{ r.asks }}</td><td class="right">{{ r.sure }}</td>
                <td class="right">{{ r.model }}</td><td class="right">{{ r.card }}</td><td class="right">{{ r.local }}</td><td class="right">{{ r.none }}</td><td class="right">{{ r.clicked }}</td>
                <td class="right">{{ pct(r.found, r.asks) }}</td><td class="right">{{ r.support }}</td><td class="right">{{ r.up }} / {{ r.down }}</td></tr>
            </tbody>
          </table>
        </div>
        <div v-if="whyKeys.length" class="card">
          <h3>{{ t('ad.fh.why') }}</h3>
          <div v-for="k in whyKeys" :key="k" class="fh-why"><span>{{ t('ad.fh.why.' + k) }}</span><b>{{ ov.why[k] }}</b></div>
        </div>
      </template>
    </template>

    <!-- 成长 -->
    <HelperGrow v-if="tab === 'grow'" :side="side" />

    <!-- 没找到的问题 -->
    <template v-if="tab === 'misses'">
      <p class="muted small">{{ t('ad.fh.m.sub') }}</p>
      <div v-if="!misses.length && !busy" class="card muted" data-testid="fh-misses-empty">{{ t('ad.fh.m.empty') }}</div>
      <div v-for="m in misses" :key="m.asks[0]" class="card fh-miss" data-testid="fh-miss">
        <div class="fh-miss-head">
          <b class="fh-q" data-testid="fh-miss-text">{{ m.text }}</b>
          <span class="muted small">{{ sideName(m.side) }} · {{ langName(m.lang) }} · {{ t('ad.fh.m.n', { n: m.n, p: m.people }) }} · {{ fmtDateTime(m.last) }}</span>
        </div>
        <div class="fh-chips">
          <span v-for="(n, w) in m.why" :key="w" class="fh-chip" :class="w">{{ t('ad.fh.m.why.' + w) }} {{ n }}</span>
        </div>
        <div v-if="m.also.length" class="small"><span class="muted">{{ t('ad.fh.m.also') }}：</span>{{ m.also.join(' / ') }}</div>
        <div v-if="m.pages.length" class="small"><span class="muted">{{ t('ad.fh.m.pages') }}：</span>{{ m.pages.join('、') }}</div>
        <div v-if="m.gave.length" class="small"><span class="muted">{{ t('ad.fh.m.gave') }}：</span>{{ m.gave.map(g => g.title).join('、') }}</div>
        <div v-if="m.notes.length" class="small"><span class="muted">{{ t('ad.fh.m.notes') }}：</span>{{ m.notes.join(' / ') }}</div>
        <!-- what people found on their own after, and the support's answers (docs/HELPER_GROW_DESIGN.md ZS56) -->
        <div v-if="m.taught?.length" class="small" data-testid="fh-miss-taught"><span class="muted">{{ t('ad.fh.m.taught') }}：</span>
          <span v-for="x in m.taught" :key="x.id" class="fh-chip on" :title="t('ad.fh.m.taught_how', { s: x.strong, m: x.mid, w: x.weak, a: x.against })">{{ t('ad.fh.m.taught_one', { n: x.people, e: x.title }) }}</span></div>
        <!-- what the learning made of it (docs/HELPER_GROW_DESIGN.md §12 2., 第二批) -->
        <div v-if="m.learn?.phrase" class="small" data-testid="fh-miss-learn"><span class="muted">{{ t('ad.fh.m.learn') }}：</span>
          <span class="fh-chip" :class="m.learn.status === 'watch' || m.learn.status === 'live' ? 'on' : m.learn.status === 'hold' || m.learn.status === 'withdrawn' ? 'down' : ''">{{ missLearn(m.learn) }}</span></div>
        <div v-if="wordFor?.miss === m" class="fh-form" data-testid="fh-word-form">
          <label>{{ t('ad.fh.a.word') }}<input v-model.trim="wordFor.word" maxlength="60" data-testid="fh-word-word" /></label>
          <label>{{ t('ad.fh.a.lang') }}<select v-model="wordFor.lang"><option v-for="l in added?.langs ?? ['zh', 'zh-Hant', 'en', 'ja', 'fr', 'es', 'ru', 'vi', 'th', 'ar', 'my', 'km']" :key="l" :value="l">{{ langName(l) }}</option></select></label>
          <label>{{ t('ad.fh.a.entry') }}
            <select v-model="wordFor.entry" data-testid="fh-word-entry">
              <option value="">—</option>
              <option v-for="p in picks[m.side] ?? []" :key="p.id" :value="p.id">{{ p.title }}{{ p.where ? ' · ' + p.where : '' }}</option>
            </select></label>
          <div class="row"><button class="btn primary small" :disabled="busy || !wordFor.entry || !wordFor.word" data-testid="fh-word-save" @click="saveWord">{{ t('save') }}</button>
            <button class="btn small" @click="wordFor = null">{{ t('cancel') }}</button></div>
        </div>
        <div v-else class="row wrap">
          <button class="btn small" data-testid="fh-miss-word" @click="makeWord(m)">{{ t('ad.fh.m.word') }}</button>
          <button class="btn small" data-testid="fh-miss-answer" @click="makeCard(m, 'answer')">{{ t('ad.fh.m.answer') }}</button>
          <button class="btn small" data-testid="fh-miss-none" @click="makeCard(m, 'none')">{{ t('ad.fh.m.none') }}</button>
          <button class="btn small link" data-testid="fh-miss-ignore" @click="ignore(m)">{{ t('ad.fh.m.ignore') }}</button>
        </div>
      </div>
    </template>

    <!-- 最难找的地方 -->
    <template v-if="tab === 'hard'">
      <p class="muted small">{{ t('ad.fh.h.sub') }}</p>
      <div v-if="!hard.length && !busy" class="card muted">{{ t('ad.fh.nothing') }}</div>
      <div v-else class="card flush">
        <table class="data" data-testid="fh-hard">
          <thead><tr><th>{{ t('ad.fh.h.entry') }}</th><th class="right">{{ t('ad.fh.h.people') }}</th><th class="right">{{ t('ad.fh.h.asks') }}</th>
            <th class="right">{{ t('ad.fh.c.clicked') }}</th><th class="right">{{ t('ad.fh.c.found') }}</th><th class="right">👎</th><th class="right">{{ t('ad.fh.c.support') }}</th></tr></thead>
          <tbody>
            <template v-for="h in hard" :key="h.side + h.entry">
              <tr class="click" data-testid="fh-hard-row" @click="toggleHard(h)">
                <td><b>{{ h.title }}</b><div class="muted small">{{ sideName(h.side) }}<template v-if="h.kind"> · {{ t('ad.fh.kind.' + h.kind) }}</template><template v-if="h.where"> · {{ h.where }}</template></div></td>
                <td class="right">{{ h.people }}</td><td class="right">{{ h.asks }}</td><td class="right">{{ h.clicked }}</td>
                <td class="right">{{ pct(h.found, h.asks) }}</td><td class="right">{{ h.down }}</td><td class="right">{{ h.support }}</td>
              </tr>
              <tr v-if="openHard === h.side + ' ' + h.entry"><td colspan="7" data-testid="fh-hard-asked">
                <b class="small">{{ t('ad.fh.h.how') }}</b>
                <div v-if="!asked.length" class="muted small">{{ t('ad.fh.h.gone') }}</div>
                <ul class="fh-asked"><li v-for="q in asked" :key="q">{{ q }}</li></ul>
              </td></tr>
            </template>
          </tbody>
        </table>
      </div>
    </template>

    <!-- 同义词和答案 -->
    <template v-if="tab === 'added'">
      <p class="muted small">{{ t('ad.fh.a.sub') }}</p>
      <div class="tabs">
        <button v-for="s in SIDES" :key="s" :class="{ on: sideAdded === s }" :data-testid="'fh-added-' + s" @click="showAdded(s)">{{ sideName(s) }}</button>
      </div>
      <div class="card">
        <div class="head"><h3>{{ t('ad.fh.a.cards') }}</h3>
          <button v-if="!form" class="btn small" data-testid="fh-card-new" @click="editCard({ side: sideAdded, kind: 'answer', title: {}, say: {}, words: {}, related: [], kinds: [], asks: [] })">{{ t('ad.fh.a.new') }}</button></div>
        <div v-if="form" class="fh-form fh-card-form" data-testid="fh-card-form">
          <div v-if="form.asks.length" class="banner">{{ t('ad.fh.a.from_miss', { n: form.asks.length }) }}</div>
          <div class="tabs">
            <button v-for="k in ['answer', 'none'] as const" :key="k" :class="{ on: form.kind === k }" :data-testid="'fh-card-kind-' + k" @click="form.kind = k">{{ t('ad.fh.a.kind.' + k) }}</button>
          </div>
          <small class="muted">{{ t('ad.fh.a.kind_hint.' + form.kind) }}</small>
          <label>{{ t('ad.fh.a.title') }} · 中文<input v-model="form.title.zh" maxlength="40" data-testid="fh-card-title" /></label>
          <label>{{ t('ad.fh.a.title') }} · English<input v-model="form.title.en" maxlength="80" /></label>
          <label>{{ t('ad.fh.a.say') }} · 中文<textarea v-model="form.say.zh" maxlength="200" rows="2" data-testid="fh-card-say"></textarea></label>
          <label>{{ t('ad.fh.a.say') }} · English<textarea v-model="form.say.en" maxlength="400" rows="2"></textarea></label>
          <details>
            <summary class="small">{{ t('ad.fh.a.more_langs') }}</summary>
            <div v-for="l in others" :key="l" class="fh-lang"><span class="small">{{ langName(l) }}</span>
              <input v-model="form.title[l]" maxlength="80" :placeholder="t('ad.fh.a.title')" /><input v-model="form.say[l]" maxlength="400" :placeholder="t('ad.fh.a.say')" /></div>
          </details>
          <label>{{ t('ad.fh.a.words_box') }} · 中文<textarea v-model="wordBox.zh" rows="2" data-testid="fh-card-words"></textarea></label>
          <label>{{ t('ad.fh.a.words_box') }} · English<textarea v-model="wordBox.en" rows="2"></textarea></label>
          <div><span class="small">{{ t('ad.fh.a.related') }}</span>
            <div class="fh-chips">
              <span v-for="(r, i) in form.related" :key="r" class="fh-chip on">{{ titleOf(r) }} <button class="link" @click="form.related.splice(i, 1)">×</button></span>
            </div>
            <input v-if="form.related.length < 5" v-model="find" :placeholder="t('ad.fh.a.find')" data-testid="fh-card-find" />
            <div v-if="found.length" class="fh-found">
              <button v-for="p in found" :key="p.id" class="link" data-testid="fh-card-found" @click="form.related.push(p.id); find = ''">{{ p.title }}<span class="muted small">{{ p.where ? ' · ' + p.where : '' }}</span></button>
            </div>
          </div>
          <div v-if="form.side === 'merchant' || form.side === 'hq'"><span class="small">{{ t('ad.fh.a.kinds') }}</span>
            <div class="fh-chips"><label v-for="k in added?.kinds ?? []" :key="k" class="fh-chip"><input v-model="form.kinds" type="checkbox" :value="k" /> {{ t('ad.fh.kinds.' + k) }}</label></div>
          </div>
          <div class="row"><button class="btn primary" :disabled="busy || !form.title.zh || !form.say.zh" data-testid="fh-card-save" @click="saveCard">{{ t('save') }}</button>
            <button class="btn" @click="form = null">{{ t('cancel') }}</button></div>
        </div>
        <div v-if="!added?.cards.length" class="muted small">{{ t('ad.fh.a.no_cards') }}</div>
        <div v-for="c in added?.cards ?? []" :key="c.id" class="fh-card" data-testid="fh-card">
          <div><span class="fh-chip" :class="c.kind">{{ t('ad.fh.a.kind.' + c.kind) }}</span>
            <span v-if="c.src === 'auto'" class="fh-chip on" data-testid="fh-card-auto" :title="t('ad.fh.a.card_auto_hint')">{{ t('ad.fh.a.auto') }}</span> <b>{{ c.title.zh }}</b></div>
          <div class="small">{{ cardSay(c) }}</div>
          <div v-if="c.related.length" class="small muted">→ {{ c.related.map(r => r.title).join('、') }}</div>
          <div class="small muted">{{ Object.values(c.words).flat().join('、') }}</div>
          <div class="row wrap small muted"><span>{{ t('ad.fh.a.asked', { n: c.asked }) }}</span><span>{{ t('ad.fh.a.by', { by: c.by || '—', at: fmtDateTime(c.updated_at) }) }}</span>
            <button class="btn small" @click="editSaved(c)">{{ t('edit') }}</button><button class="btn small link" @click="dropCard(c)">{{ t('delete') }}</button></div>
        </div>
      </div>
      <div class="card">
        <div class="head"><h3>{{ t('ad.fh.a.words') }}</h3></div>
        <div class="fh-form fh-word-add">
          <!-- other words are for another entry: the one picked before is not it (F31-16) -->
          <input v-model="newWord.q" @input="newWord.entry = ''" :placeholder="t('ad.fh.a.find')" data-testid="fh-new-find" />
          <div v-if="wordPicks.length && !newWord.entry" class="fh-found">
            <button v-for="p in wordPicks" :key="p.id" class="link" @click="newWord.entry = p.id; newWord.q = p.title">{{ p.title }}<span class="muted small">{{ p.where ? ' · ' + p.where : '' }}</span></button>
          </div>
          <div class="row wrap">
            <input v-model.trim="newWord.word" maxlength="60" :placeholder="t('ad.fh.a.word')" data-testid="fh-new-word" />
            <select v-model="newWord.lang" class="fh-auto"><option v-for="l in added?.langs ?? []" :key="l" :value="l">{{ langName(l) }}</option></select>
            <button class="btn small" :disabled="busy || !newWord.entry || !newWord.word" data-testid="fh-new-add" @click="addWord">{{ t('ad.fh.a.add_word') }}</button>
          </div>
        </div>
        <div v-if="!added?.words.length" class="muted small">{{ t('ad.fh.a.no_words') }}</div>
        <table v-else class="data" data-testid="fh-words">
          <thead><tr><th>{{ t('ad.fh.a.word') }}</th><th>{{ t('ad.fh.a.lang') }}</th><th>{{ t('ad.fh.a.entry') }}</th><th></th><th></th></tr></thead>
          <tbody><tr v-for="w in added?.words ?? []" :key="w.id"><td><b>{{ w.word }}</b></td><td>{{ langName(w.lang) }}</td><td>{{ w.title }}</td>
            <td class="muted small"><span v-if="w.src === 'auto'" class="fh-chip on" data-testid="fh-word-auto" :title="t('ad.fh.a.auto_hint')">{{ t('ad.fh.a.auto') }}</span> {{ w.src === 'auto' ? t('ad.fh.a.by_hippo') : w.by || '—' }} · {{ fmtDateTime(w.created_at) }}</td><td><button class="btn small link" @click="dropWord(w.id)">{{ t('delete') }}</button></td></tr></tbody>
        </table>
      </div>
    </template>

    <!-- 设置 -->
    <div v-if="(tab === 'settings' || tab === 'tips') && !have && !busy" class="card row wrap" data-testid="fh-settings-none"><span class="grow">{{ t('ad.fh.s.none') }}</span>
      <button class="btn small" data-testid="fh-settings-again" @click="loadSettings">{{ t('retry') }}</button></div>
    <div v-if="tab === 'settings' && have" class="card fh-set" data-testid="fh-settings">
      <div class="fh-row"><span><b>{{ t('ad.fh.s.on') }}</b><small>{{ t('ad.fh.s.on_hint') }}</small></span>
        <div class="fh-ons">
          <label v-for="[k, s] in SIDE_KEYS" :key="k"><input type="checkbox" class="as-switch" :checked="onOf(k)" :data-testid="'fh-on-' + s" @change="flip(k, ($event.target as HTMLInputElement).checked)" />
            {{ sideName(s) }}<small v-if="s === 'merchant'" class="muted">（{{ t('ad.fh.s.merchant_hint') }}）</small></label>
        </div></div>
      <label class="fh-row"><span><b>{{ t('ad.fh.s.model') }}</b><small>{{ t('ad.fh.s.model_hint') }}</small></span>
        <input type="checkbox" class="as-switch" :checked="onOf('HELPER_MODEL_ON')" data-testid="fh-model-on" @change="flip('HELPER_MODEL_ON', ($event.target as HTMLInputElement).checked)" /></label>
      <label class="fh-row"><span><b>{{ t('ad.fh.s.teach') }}</b><small>{{ t('ad.fh.s.teach_hint') }}</small></span>
        <input type="checkbox" class="as-switch" :checked="onOf('HELPER_ASK_TEACH')" data-testid="fh-teach-on" @change="flip('HELPER_ASK_TEACH', ($event.target as HTMLInputElement).checked)" /></label>
      <label class="fh-row"><span><b>{{ t('ad.fh.s.look') }}</b><small>{{ t('ad.fh.s.look_hint') }}</small></span>
        <select v-model="keys.HELPER_LOOK" class="fh-auto" data-testid="fh-look"><option value="">{{ t('ad.fh.s.look.pet') }}</option><option value="plain">{{ t('ad.fh.s.look.plain') }}</option></select></label>
      <div class="fh-row"><span><b>{{ t('ad.fh.s.limits') }}</b><small>{{ t('ad.fh.s.limits_hint') }}</small></span>
        <div class="fh-nums"><label v-for="k in ASK_KEYS" :key="k"><small>{{ t('ad.fh.s.l.' + k) }}</small><input v-model.number="limits[k]" type="number" min="0" max="10000" :data-testid="'fh-limit-' + k" /></label></div></div>
      <label class="fh-row"><span><b>{{ t('ad.fh.s.budget') }}</b><small>{{ t('ad.fh.s.budget_hint') }}</small></span>
        <input v-model.trim="keys.HELPER_DAY_BUDGET" inputmode="decimal" placeholder="10" data-testid="fh-budget" /></label>
      <!-- 自动学 (docs/HELPER_GROW_DESIGN.md §12 4., 第二批) -->
      <h3 class="fh-set-h">{{ t('ad.fh.s.learn') }}</h3>
      <label class="fh-row"><span><b>{{ t('ad.fh.s.learn_on') }}</b><small>{{ t('ad.fh.s.learn_on_hint') }}</small></span>
        <input type="checkbox" class="as-switch" :checked="onOf('HELPER_LEARN_ON')" data-testid="fh-learn-on" @change="flip('HELPER_LEARN_ON', ($event.target as HTMLInputElement).checked)" /></label>
      <div class="fh-row"><span><b>{{ t('ad.fh.s.learn_kinds') }}</b><small>{{ t('ad.fh.s.learn_kinds_hint') }}；{{ t('ad.fh.s.learn_card_hint') }}；{{ t('ad.fh.s.learn_tip_hint') }}</small></span>
        <div class="fh-ons"><label v-for="k in LEARN_KINDS" :key="k"><input v-model="learnOn" type="checkbox" class="as-switch" :value="k" :data-testid="'fh-learn-kind-' + k" />{{ t('ad.fh.s.lk.' + k) }}</label></div></div>
      <label class="fh-row"><span><b>{{ t('ad.fh.s.review') }}</b><small>{{ t('ad.fh.s.review_hint') }}</small></span>
        <input type="checkbox" class="as-switch" :checked="keys.HELPER_LEARN_REVIEW === 'true'" data-testid="fh-learn-review" @change="flip('HELPER_LEARN_REVIEW', ($event.target as HTMLInputElement).checked)" /></label>
      <div class="fh-row"><span><b>{{ t('ad.fh.s.learn_nums') }}</b><small>{{ t('ad.fh.s.learn_nums_hint') }}</small></span>
        <div class="fh-nums"><label v-for="k in LEARN_KEYS" :key="k"><small>{{ t('ad.fh.s.ln.' + k) }}</small>
          <input v-model.number="learnNums[k]" type="number" :min="k === 'order_share' ? 50 : 1" :max="k === 'order_share' ? 100 : 1000" :data-testid="'fh-learn-n-' + k" /></label></div></div>
      <label class="fh-row"><span><b>{{ t('ad.fh.s.learn_at') }}</b><small>{{ t('ad.fh.s.learn_at_hint') }}</small></span>
        <input v-model.trim="keys.HELPER_LEARN_AT" type="time" class="fh-auto" data-testid="fh-learn-at" /></label>
      <div class="row"><button class="btn primary" :disabled="busy" data-testid="fh-settings-save" @click="saveSettings(SETTING_KEYS)">{{ t('save') }}</button></div>
    </div>

    <!-- 评测 -->
    <HelperEval v-if="tab === 'eval'" />

    <!-- 提示 -->
    <template v-if="tab === 'tips'">
      <div v-if="have" class="card fh-set">
        <label class="fh-row"><span><b>{{ t('ad.fh.t.on') }}</b><small>{{ t('ad.fh.t.on_hint') }}</small></span>
          <input type="checkbox" class="as-switch" :checked="onOf('HELPER_TIPS_ON')" data-testid="fh-tips-on" @change="flip('HELPER_TIPS_ON', ($event.target as HTMLInputElement).checked)" /></label>
        <div class="fh-row"><span><b>{{ t('ad.fh.t.limits') }}</b></span>
          <table class="fh-grid">
            <thead><tr><th></th><th>{{ t('ad.fh.t.col.customer') }}</th><th>{{ t('ad.fh.t.col.back') }}</th><th>{{ t('ad.fh.t.col.work') }}</th></tr></thead>
            <tbody><tr v-for="k in TIP_KEYS" :key="k"><th>{{ t('ad.fh.t.' + k) }}</th>
              <td v-for="i in [0, 1, 2]" :key="i"><input v-model.number="tipNums[k][i]" type="number" min="0" :step="k === 'gap' ? 'any' : 1" :data-testid="'fh-tip-' + k + '-' + i" /></td></tr></tbody>
          </table></div>
        <div class="row"><button class="btn primary" :disabled="busy" data-testid="fh-tips-save" @click="saveSettings(['HELPER_TIPS_ON', 'HELPER_TIP_LIMITS'])">{{ t('save') }}</button></div>
      </div>
      <div class="row wrap">
        <button class="btn" :disabled="!!ownForm" data-testid="fh-own-new" @click="newOwn">{{ t('ad.fh.o.new') }}</button>
        <button class="btn" :class="{ on: holOpen }" data-testid="fh-hol-open" @click="holOpen = !holOpen">{{ t('ad.fh.h.open') }}</button>
      </div>
      <HelperOwnTip v-if="ownForm" :key="ownForm.edit?.id ?? 'new'" :edit="ownForm.edit" :side="side || 'merchant'" @done="ownDone" />
      <HelperHolidays v-if="holOpen" @note="note = $event" />
      <p class="muted small">{{ t('ad.fh.t.rules', { n: rules.shown, p: Math.round(rules.ignored * 100) + '%' }) }}</p>
      <div class="card flush">
        <table class="data" data-testid="fh-tips">
          <thead><tr><th>{{ t('ad.fh.t.text') }}</th><th class="right">{{ t('ad.fh.t.shown') }}</th><th class="right">{{ t('ad.fh.t.clicked') }}</th><th class="right">{{ t('ad.fh.t.ok') }}</th>
            <th class="right">{{ t('ad.fh.t.ignored') }}</th><th class="right">{{ t('ad.fh.t.never') }}</th><th class="right">{{ t('ad.fh.t.quieted') }}</th><th class="right">{{ t('ad.fh.t.rate') }}</th><th></th></tr></thead>
          <tbody>
            <tr v-for="x in tips" :key="x.id" :class="{ 'fh-auto-paused': x.auto }" data-testid="fh-tip" :data-tip="x.id">
              <td><div><span v-if="x.own" class="fh-chip on">{{ t('ad.fh.o.own') }}</span><span v-if="x.learned" class="fh-chip on" data-testid="fh-tip-auto">{{ t('ad.fh.a.auto') }}</span> {{ x.text }}</div><div class="muted small">{{ sideName(x.side) }} · {{ t('ad.fh.t.kind.' + x.kind) }} · {{ x.page || t('ad.fh.t.any_page') }}<template v-if="x.go_title"> · {{ t('ad.fh.t.goes', { v: x.go_title }) }}</template><template v-if="x.until"> · {{ t('ad.fh.o.until', { d: x.until }) }}</template></div>
                <div v-if="x.own" class="row small"><button class="btn small" data-testid="fh-own-edit" @click="editOwn(x)">{{ t('edit') }}</button><button class="btn small link" data-testid="fh-own-drop" @click="dropOwn(x)">{{ t('delete') }}</button></div></td>
              <td class="right">{{ x.shown }}</td><td class="right">{{ x.clicked }}</td><td class="right">{{ x.ok }}</td><td class="right">{{ x.ignored }}</td>
              <td class="right">{{ x.never }}</td><td class="right">{{ x.quieted }}</td><td class="right">{{ pct(x.ignored, x.shown) }}</td>
              <td class="nowrap"><span class="fh-chip" :class="{ down: x.auto, none: x.paused && !x.auto }">{{ x.auto ? t('ad.fh.t.auto') : x.paused ? t('ad.fh.t.paused') : t('ad.fh.t.saying') }}</span>
                <button class="btn small" :data-testid="x.paused ? 'fh-tip-resume' : 'fh-tip-pause'" @click="pauseTip(x, !x.paused)">{{ x.paused ? t('ad.fh.t.resume') : t('ad.fh.t.pause') }}</button></td>
            </tr>
          </tbody>
        </table>
      </div>
    </template>
  </div>
</template>

<style>
.adm-fh > .row { min-width: 0; gap: 8px; } .adm-fh .tabs { max-width: 100%; overflow-x: auto; scrollbar-width: none; } .adm-fh .tabs button { flex: none; }
.adm-fh select.fh-auto { width: auto; }
.adm-fh h3 { margin: 0 0 8px; font-size: 15px; }
.fh-kpis { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 12px; }
.fh-kpi { display: flex; justify-content: space-between; gap: 8px; padding: 3px 0; font-size: 14px; } .fh-kpi small { color: var(--muted); } .fh-kpi b { font-size: 18px; }
.fh-why { display: flex; justify-content: space-between; padding: 4px 0; border-top: 1px solid var(--line); font-size: 14px; }
.fh-miss { display: grid; gap: 6px; }
.fh-miss-head { display: flex; flex-wrap: wrap; align-items: baseline; gap: 4px 12px; } .fh-q { font-size: 15px; overflow-wrap: anywhere; }
.fh-chips { display: flex; flex-wrap: wrap; gap: 6px; }
.fh-chip { display: inline-flex; align-items: center; gap: 4px; padding: 1px 8px; border-radius: 10px; background: #eef0f2; font-size: 12px; white-space: nowrap; }
.fh-chip.none, .fh-chip.down { background: #fde8e3; color: #b3261e; } .fh-chip.support { background: #fff3d6; } .fh-chip.on, .fh-chip.answer { background: #e6f2ea; }
.fh-chip button.link { padding: 0; min-height: 0; }
.fh-form { display: grid; gap: 8px; padding: 10px; background: #f8f9fa; border-radius: 10px; }
.fh-form label { display: grid; gap: 4px; font-size: 13px; } .fh-form label.fh-chip { display: inline-flex; gap: 4px; }
.fh-card-form { margin-bottom: 12px; }
.fh-lang { display: grid; grid-template-columns: 90px minmax(0, 1fr) minmax(0, 2fr); gap: 6px; align-items: center; margin-top: 6px; }
.fh-found { display: grid; gap: 2px; justify-items: start; padding: 4px 0; }
.fh-card { display: grid; gap: 4px; padding: 10px 0; border-top: 1px solid var(--line); }
.fh-word-add { margin-bottom: 10px; }
.fh-set { display: grid; max-width: 900px; } .fh-set-h { margin: 18px 0 0 !important; }
.fh-row { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 380px); gap: 16px; align-items: center; padding: 12px 0; border-bottom: 1px solid var(--line); }
.fh-row > span { display: grid; gap: 2px; } .fh-row small { color: var(--muted); font-size: 12.5px; }
.fh-row > .as-switch { justify-self: end; }
.fh-ons { display: grid; gap: 6px; justify-items: start; } .fh-ons label { display: flex; align-items: center; gap: 8px; font-size: 14px; }
.fh-nums { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 6px; } .fh-nums label { display: grid; gap: 2px; }
.fh-grid { border-collapse: collapse; } .fh-grid th, .fh-grid td { padding: 3px 4px; font-size: 12.5px; font-weight: normal; text-align: start; } .fh-grid input { width: 72px; }
.adm-fh .as-switch { appearance: none; width: 42px; height: 24px; border-radius: 12px; background: #cfd4da; position: relative; cursor: pointer; margin: 0; flex: none; }
.adm-fh .as-switch::after { content: ''; position: absolute; top: 3px; inset-inline-start: 3px; width: 18px; height: 18px; border-radius: 50%; background: #fff; transition: inset-inline-start .15s; }
.adm-fh .as-switch:checked { background: var(--brand); } .adm-fh .as-switch:checked::after { inset-inline-start: 21px; }
tr.fh-auto-paused td { background: #fff1ef; }
.fh-asked { margin: 4px 0 0; padding-inline-start: 18px; font-size: 13px; }
.adm-fh td.nowrap { white-space: nowrap; }
.adm-fh table.data td.right { text-align: end; font-variant-numeric: tabular-nums; }
@media (max-width: 767px) { .fh-kpis { grid-template-columns: minmax(0, 1fr); } .fh-row { grid-template-columns: minmax(0, 1fr); } .fh-row > .as-switch { justify-self: start; } .fh-nums { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
</style>
