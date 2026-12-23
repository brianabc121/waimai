<script setup lang="ts">
// The platform's "AI 抽查" tab (docs/GEO_DESIGN.md §8, §10, 效果图 07): the
// switch, the lines that search, the monthly cap, the questions; the trend
// of how many questions cited us, the other sites cited most; the last
// run's answers, one to read, and a person's check of the brand answers.
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { ApiError, del, get, post, put } from '../../api'
import { t } from '../../i18n'
import { LANGS } from '../../langs'
import { fmtDate } from './util'

interface Line { relay_id: number; name: string; model: string; protocol: string; ready: boolean; web_ok: boolean | null }
interface Question { id: number; kind: string; lang: string; text: string; enabled: boolean; position: number }
interface Week { week: string; asked: number; cited: number; rate: number; stores: number; brand_open: number }
interface Answer { id: number; question: string; kind: string; lang: string; relay_name: string; model: string; status: string; error?: string
  cited: boolean; named: boolean; ours: Record<string, number>; stores: string[]; verdict: string; verdict_note: string; asked_at: string | null; cost_usd: number }
interface Run extends Week { id: number; trigger: string; status: string; questions: number; lines: number; started_at: string; finished_at: string | null
  pending: number; answers: Answer[] }
interface View { settings: { enabled: boolean; cap_usd: number; local_langs: boolean }; lines: Line[]; spent_usd: number; questions: Question[]
  planned: number; all: number; by_lang: Record<string, number>; next_at: string; run: Run | null; trend: Week[]; others: { host: string; n: number }[] }
interface Detail extends Answer { answer: string; citations: { url: string; title?: string; ours?: string }[]; quotes: Record<string, string>; searches: number }

const KINDS = ['store', 'food', 'jobs', 'system', 'brand']
const view = ref<View | null>(null)
const error = ref(''), busy = ref(false), saved = ref(false)
const cap = ref('')
const open = ref<Detail | null>(null)
const note = ref('')
const wrongDone = ref(false)
const editing = ref(false)
const drafts = ref<(Question & { dirty?: boolean })[]>([])
let timer: number | undefined

// what comes back (a look again while a run goes on, or another change)
// leaves what is being written: the cap typed and not saved, the questions
// changed and not saved; done is the one just saved (review 5b80f72 F07a-3)
function show(v: View, o: { done?: Question; settings?: boolean } = {}) {
  const was = view.value
  if (!was || o.settings || Number(cap.value) === was.settings.cap_usd) cap.value = String(v.settings.cap_usd)
  view.value = v
  // the one just saved is told by its id too: the list may have been put in
  // place again since it was sent, and the row is then another object
  const kept = drafts.value.filter(q => q.dirty && q !== o.done && !(o.done?.id && q.id === o.done.id))
  drafts.value = [...v.questions.map(q => ({ ...(kept.find(k => k.id && k.id === q.id) ?? q) })), ...kept.filter(k => !k.id)]
  clearTimeout(timer)
  // while a run goes on, look again
  if (v.run?.status === 'running') timer = window.setTimeout(() => void load(), 4000)
}
// the errors a person can do something about, in their words
const ERRS = ['GEO_PLACEHOLDER', 'GEO_CHECK_NO_LINE', 'GEO_CHECK_CAP', 'GEO_CHECK_RUNNING']
const say = (e: unknown) => {
  const x = e as ApiError
  return ERRS.includes(x.code) ? t('ad.gc.e_' + x.code) : x.message
}
// writes counts the saves sent and answered. A look again (every 4 seconds
// while a run goes on) that was asked before a save went out, or while it
// was on its way, shows the page as it was before the save: its answer is
// dropped, and the next look is set. Taken, it put the old text back under
// "saved", or kept the saved question marked as not saved (review 21f1e0c
// F06+F07a+F07b-18).
let writes = 0
async function load() {
  const w = writes
  const again = () => { if (view.value?.run?.status === 'running') { clearTimeout(timer); timer = window.setTimeout(() => void load(), 4000) } }
  try {
    const v = await get<View>('/admin/seo/check')
    if (w !== writes) { again(); return }
    show(v)
  } catch (e) { if (w === writes) error.value = say(e); else again() }
}
onMounted(load)
onUnmounted(() => clearTimeout(timer))

async function act(fn: () => Promise<View>, o: { done?: Question; settings?: boolean } = {}) {
  busy.value = true; error.value = ''; saved.value = false
  writes++
  try { const v = await fn(); writes++; show(v, o); saved.value = true } catch (e) { writes++; error.value = say(e) }
  busy.value = false
}
const saveSettings = (patch: Partial<View['settings']> = {}) => act(() => put<View>('/admin/seo/check', {
  ...view.value!.settings, cap_usd: Number(cap.value) || 0, ...patch }), { settings: true })
const runNow = () => act(() => post<View>('/admin/seo/check/run', {}))

const usd = (n: number) => n.toFixed(2)
const langName = (code: string) => LANGS.find(l => l.code === code)?.name ?? code
const byLang = computed(() => Object.entries(view.value?.by_lang ?? {}).sort((a, b) => b[1] - a[1])
  .map(([l, n]) => `${langName(l)} ${n}`).join(' · '))
const linesText = computed(() => (view.value?.lines ?? []).map(l => l.name + (l.ready ? '' : t('ad.gc.not_ready')) +
  (l.web_ok === false ? t('ad.gc.web_bad') : '')).join('、'))
const delta = computed(() => {
  const tr = view.value?.trend ?? []
  return tr.length >= 2 ? tr[tr.length - 1].rate - tr[tr.length - 2].rate : null
})
const topOther = computed(() => Math.max(1, ...(view.value?.others.map(o => o.n) ?? [])))

// "城市页、2 个店铺页" / "官网" / "提到名字，没链接" / "没有"
function citesUs(a: Answer): { text: string; cls: string } {
  if (a.status !== 'ok') return { text: t('ad.gc.' + a.status), cls: a.status === 'failed' ? 'bad' : 'grey' }
  const parts = Object.entries(a.ours).map(([k, n]) => k === 'store' ? t('ad.gc.o_store', { n }) : t('ad.gc.o_' + k))
  if (parts.length) return { text: parts.join('、'), cls: 'good' }
  if (a.named) return { text: t('ad.gc.name_only'), cls: 'warn' }
  return { text: t('ad.gc.none'), cls: 'grey' }
}

async function read(a: Answer) {
  if (a.status !== 'ok') return
  error.value = ''; wrongDone.value = false
  try {
    open.value = await get<Detail>(`/admin/seo/check/answers/${a.id}`)
    note.value = open.value.verdict_note
  } catch (e) { error.value = say(e) }
}
async function verdict(v: 'right' | 'wrong') {
  if (!open.value) return
  busy.value = true; error.value = ''
  try {
    open.value = await put<Detail>(`/admin/seo/check/answers/${open.value.id}/verdict`, { verdict: v, note: v === 'wrong' ? note.value : '' })
    wrongDone.value = v === 'wrong'
    const a = view.value?.run?.answers.find(x => x.id === open.value!.id)
    if (a) { a.verdict = open.value.verdict; a.verdict_note = open.value.verdict_note }
    if (view.value?.run) view.value.run.brand_open = view.value.run.answers.filter(x => x.kind === 'brand' && x.status === 'ok' && !x.verdict).length
  } catch (e) { error.value = say(e) }
  busy.value = false
}

// the questions: each saved by itself
function addQuestion() {
  drafts.value.push({ id: 0, kind: 'store', lang: 'zh', text: '', enabled: true, position: 0, dirty: true })
}
async function saveQuestion(q: Question & { dirty?: boolean }) {
  const body = { kind: q.kind, lang: q.lang, text: q.text, enabled: q.enabled }
  await act(() => q.id ? put<View>(`/admin/seo/check/questions/${q.id}`, body) : post<View>('/admin/seo/check/questions', body), { done: q })
}
async function deleteQuestion(q: Question) {
  if (!q.id) { drafts.value = drafts.value.filter(x => x !== q); return }
  if (!confirm(t('ad.gc.del_confirm'))) return
  await act(() => del<View>(`/admin/seo/check/questions/${q.id}`))
}
</script>

<template>
  <div class="gc" data-testid="seo-check">
    <div class="banner info">{{ t('ad.gc.intro') }}</div>
    <div v-if="error" class="banner bad" data-testid="gc-error">{{ error }}</div>
    <template v-if="view">
      <div class="card gc-bar">
        <label class="gc-sw"><input type="checkbox" :checked="view.settings.enabled" :disabled="busy" data-testid="gc-on"
          @change="saveSettings({ enabled: ($event.target as HTMLInputElement).checked })" /><span></span>{{ t('ad.gc.on') }}</label>
        <div class="bit">
          <span class="muted">{{ t('ad.gc.lines') }}：</span>
          <span v-if="view.lines.length" data-testid="gc-lines">{{ linesText }}</span>
          <span v-else class="warn-text" data-testid="gc-no-line">{{ t('ad.gc.no_line') }}</span>
          <router-link to="/admin/ai-relays" class="btn small">{{ t('ad.gc.change') }}</router-link>
        </div>
        <div class="bit">
          <label class="capin">{{ t('ad.gc.cap_edit') }} <input v-model="cap" inputmode="decimal" data-testid="gc-cap" @keydown.enter="saveSettings()" /></label>
          <button class="btn small" :disabled="busy || Number(cap) === view.settings.cap_usd" data-testid="gc-cap-save" @click="saveSettings()">{{ t('ad.gc.save') }}</button>
          <span class="muted" data-testid="gc-spent">{{ t('ad.gc.spent', { n: usd(view.spent_usd) }) }}</span>
        </div>
        <div class="bit">
          <span data-testid="gc-planned">{{ t('ad.gc.planned', { n: view.planned }) }}<template v-if="byLang">（{{ byLang }}）</template></span>
          <span v-if="view.all > view.planned" class="muted">{{ t('ad.gc.planned_more', { n: view.all }) }}</span>
          <button class="btn small outline" data-testid="gc-edit-qs" @click="editing = !editing">{{ t('ad.gc.edit_qs') }}</button>
        </div>
        <div class="bit end">
          <span v-if="view.run?.status === 'running'" class="muted" data-testid="gc-running">{{ t('ad.gc.running', { n: view.run.pending }) }}</span>
          <span v-else-if="view.settings.enabled" class="muted">{{ t('ad.gc.next', { d: fmtDate(view.next_at) }) }}</span>
          <button class="btn primary" :disabled="busy || !view.lines.length || view.run?.status === 'running'" data-testid="gc-run" @click="runNow">{{ t('ad.gc.run_now') }}</button>
        </div>
        <div v-if="saved && !error" class="small ok-text" data-testid="gc-saved">{{ t('ad.gc.saved') }}</div>
      </div>

      <div v-if="editing" class="card" data-testid="gc-questions">
        <div class="head"><h2>{{ t('ad.gc.qs_title') }}</h2></div>
        <p class="small muted">{{ t('ad.gc.qs_hint') }}</p>
        <label class="radio small"><input type="checkbox" :checked="view.settings.local_langs" :disabled="busy" data-testid="gc-local"
          @change="saveSettings({ local_langs: ($event.target as HTMLInputElement).checked })" /> {{ t('ad.gc.local') }}</label>
        <div class="qs">
          <div v-for="(q, i) in drafts" :key="q.id || 'new' + i" class="qrow" :class="{ off: !q.enabled }" data-testid="gc-q">
            <select v-model="q.kind" @change="q.dirty = true"><option v-for="k in KINDS" :key="k" :value="k">{{ t('ad.gc.k_' + k) }}</option></select>
            <select v-model="q.lang" @change="q.dirty = true"><option v-for="l in LANGS" :key="l.code" :value="l.code">{{ l.name }}</option></select>
            <input v-model="q.text" maxlength="200" :dir="q.lang === 'ar' ? 'rtl' : undefined" data-testid="gc-q-text" @input="q.dirty = true" />
            <label class="radio small"><input v-model="q.enabled" type="checkbox" @change="q.dirty = true" /> {{ t('ad.gc.q_on') }}</label>
            <button class="btn small" :disabled="busy || !q.dirty || q.text.trim().length < 4" data-testid="gc-q-save" @click="saveQuestion(q)">{{ t('ad.gc.save') }}</button>
            <button class="btn small" :disabled="busy" @click="deleteQuestion(q)">{{ t('ad.gc.del_q') }}</button>
          </div>
        </div>
        <button class="btn small outline" data-testid="gc-add-q" @click="addQuestion">+ {{ t('ad.gc.add_q') }}</button>
      </div>

      <div class="gc-cols">
        <div>
          <div class="card" data-testid="gc-trend">
            <div class="head"><h2>{{ t('ad.gc.trend') }}</h2><span class="muted small">{{ t('ad.gc.weeks8') }}</span></div>
            <template v-if="view.run && view.run.status !== 'running' || view.trend.length">
              <div class="tiles">
                <div class="tile"><b data-testid="gc-rate">{{ view.trend.length ? view.trend[view.trend.length - 1].rate : 0 }}%</b>
                  <small v-if="delta != null" :class="delta >= 0 ? 'up' : 'down'">{{ delta >= 0 ? '↑' : '↓' }} {{ Math.abs(delta) }}%</small>
                  <span>{{ t('ad.gc.rate') }}</span></div>
                <div class="tile"><b data-testid="gc-stores">{{ view.trend.length ? view.trend[view.trend.length - 1].stores : 0 }}</b><span>{{ t('ad.gc.stores') }}</span></div>
                <div class="tile"><b data-testid="gc-brand-open">{{ view.run?.brand_open ?? 0 }}</b><span>{{ t('ad.gc.brand_open') }}</span></div>
              </div>
              <div class="bars"><i v-for="(w, i) in view.trend" :key="w.week" :class="{ last: i === view.trend.length - 1 }"
                :style="{ height: Math.max(3, w.rate) + '%' }" :title="`${w.week} · ${w.rate}% (${w.cited}/${w.asked})`"></i></div>
              <div class="bar-lab"><span>{{ view.trend[0]?.week.slice(5) }}</span><span>{{ view.trend[view.trend.length - 1]?.week.slice(5) }}</span></div>
            </template>
            <p v-else class="muted small" data-testid="gc-no-runs">{{ t('ad.gc.no_runs') }}</p>
            <small class="muted">{{ t('ad.gc.caveat') }}</small>
          </div>
          <div v-if="view.others.length" class="card" data-testid="gc-others">
            <div class="head"><h2>{{ t('ad.gc.others') }}</h2><span class="muted small">{{ t('ad.gc.same_run') }}</span></div>
            <div v-for="o in view.others" :key="o.host" class="orow" :data-host="o.host">
              <span class="mono">{{ o.host }}</span><i><b :style="{ width: o.n * 100 / topOther + '%' }"></b></i><span>{{ t('ad.gc.times', { n: o.n }) }}</span>
            </div>
          </div>
        </div>
        <div>
          <div v-if="view.run" class="card" :data-run="view.run.id" data-testid="gc-run-card">
            <div class="head"><h2>{{ t('ad.gc.run', { d: fmtDate(view.run.started_at) }) }}</h2>
              <span class="muted small">{{ t('ad.gc.run_size', { q: view.run.questions, l: view.run.lines }) }}
                · <span :data-status="view.run.status" data-testid="gc-run-status">{{ t('ad.gc.st_' + view.run.status) }}</span>
                <template v-if="view.run.trigger === 'manual'"> · {{ t('ad.gc.manual') }}</template></span></div>
            <div class="scroll">
              <table class="data" data-testid="gc-answers"><thead><tr><th>{{ t('ad.gc.q') }}</th><th>{{ t('ad.gc.line') }}</th>
                <th>{{ t('ad.gc.cites_us') }}</th><th>{{ t('ad.gc.named_stores') }}</th></tr></thead>
                <tbody><tr v-for="a in view.run.answers" :key="a.id" :class="{ brand: a.kind === 'brand', open: open?.id === a.id, click: a.status === 'ok' }"
                  :data-answer="a.id" :data-kind="a.kind" @click="read(a)">
                  <td class="qcell">{{ a.question }}<span v-if="a.kind === 'brand'" class="pill brand-pill">{{ t('ad.gc.brand') }}</span>
                    <span v-if="a.verdict" class="pill" :class="a.verdict">{{ t('ad.gc.' + a.verdict) }}</span></td>
                  <td>{{ a.relay_name }}</td>
                  <td><span class="pill" :class="citesUs(a).cls" :title="a.error || ''" data-testid="gc-cites">{{ citesUs(a).text }}</span></td>
                  <td>{{ a.stores.join('、') || '—' }}</td></tr></tbody></table>
            </div>
            <div v-if="open" class="answer" data-testid="gc-answer">
              <div class="row"><b class="grow">{{ t('ad.gc.answer', { q: open.question }) }}</b>
                <button class="btn small" @click="open = null">{{ t('ad.gc.close') }}</button></div>
              <div class="small muted">{{ open.relay_name }} · {{ open.model }}<template v-if="open.searches"> · {{ t('ad.gc.searches', { n: open.searches }) }}</template>
                · {{ t('ad.gc.cost', { n: open.cost_usd.toFixed(3) }) }}</div>
              <p v-if="open.answer" class="text" data-testid="gc-answer-text">{{ open.answer }}</p>
              <p v-else class="muted small">{{ t('ad.gc.answer_gone') }}</p>
              <div v-if="open.citations.length" class="cites">
                <b class="small">{{ t('ad.gc.cited_pages') }}</b>
                <ol><li v-for="c in open.citations" :key="c.url"><a :href="c.url" target="_blank" rel="noopener noreferrer">{{ c.title || c.url }}</a>
                  <span v-if="c.ours" class="pill good">{{ t('ad.gc.ours') }} · {{ c.ours === 'store' ? t('ad.gc.o_store', { n: 1 }) : t('ad.gc.o_' + c.ours) }}</span></li></ol>
              </div>
              <template v-if="open.kind === 'brand'">
                <div class="row verdict">
                  <button class="btn outline" :class="{ on: open.verdict === 'right' }" :disabled="busy" data-testid="gc-right" @click="verdict('right')">{{ t('ad.gc.right') }}</button>
                  <button class="btn primary" :disabled="busy" data-testid="gc-wrong" @click="verdict('wrong')">{{ t('ad.gc.wrong') }}</button>
                  <input v-model="note" class="grow" maxlength="300" :placeholder="t('ad.gc.note_ph')" data-testid="gc-note" />
                </div>
                <div v-if="wrongDone" class="banner warn small" data-testid="gc-wrong-hint">{{ t('ad.gc.wrong_hint') }}</div>
              </template>
            </div>
          </div>
        </div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.gc { display: grid; gap: 14px; }
.gc-bar { display: flex; flex-wrap: wrap; gap: 12px 22px; align-items: center; }
.gc-bar .bit { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; font-size: 13.5px; }
.gc-bar .bit.end { margin-inline-start: auto; }
.capin { display: flex; gap: 6px; align-items: center; font-size: 13px; }
.capin input { width: 72px; }
.gc-sw { display: inline-flex; align-items: center; gap: 8px; font-weight: 600; cursor: pointer; white-space: nowrap; position: relative; }
.gc-sw input { position: absolute; opacity: 0; width: 1px; height: 1px; }
.gc-sw span { width: 40px; height: 22px; border-radius: 99px; background: #cbd5e1; position: relative; transition: background .15s; flex: none; }
.gc-sw span::after { content: ''; position: absolute; top: 3px; left: 3px; width: 16px; height: 16px; border-radius: 50%; background: #fff; transition: transform .15s; }
.gc-sw input:checked + span { background: var(--brand, #c2410c); }
.gc-sw input:checked + span::after { transform: translateX(18px); }
.gc-sw input:focus-visible + span { outline: 2px solid var(--brand, #c2410c); outline-offset: 2px; }
.gc-cols { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1.5fr); gap: 16px; align-items: start; }
.gc-cols .card { margin-bottom: 16px; }
@media (max-width: 1100px) { .gc-cols { grid-template-columns: 1fr; } }
.tiles { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 10px; margin: 6px 0 12px; }
.tile { background: #f6f7f9; border-radius: 10px; padding: 10px 12px; display: grid; gap: 2px; }
.tile b { font-size: 22px; }
.tile span { font-size: 12px; color: var(--muted, #8a929c); }
.tile small { font-size: 12px; }
.tile small.up { color: #15803d; }
.tile small.down { color: #b91c1c; }
.bars { display: flex; align-items: flex-end; gap: 6px; height: 90px; border-bottom: 1px solid var(--line, #eee); }
.bars i { flex: 0 1 36px; background: #fed7aa; border-radius: 3px 3px 0 0; }
.bars i.last { background: var(--brand, #c2410c); }
.bar-lab { display: flex; justify-content: space-between; font-size: 12px; color: var(--muted, #8a929c); margin: 4px 0 8px; }
.card small { display: block; font-size: 12px; }
.orow { display: grid; grid-template-columns: minmax(0, 9em) minmax(0, 1fr) auto; gap: 10px; align-items: center; padding: 5px 0; font-size: 13.5px; }
.orow span:first-child { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.orow i { height: 8px; background: #f1f5f9; border-radius: 99px; overflow: hidden; }
.orow i b { display: block; height: 100%; background: var(--brand, #c2410c); border-radius: 99px; }
.scroll { overflow-x: auto; max-height: 520px; overflow-y: auto; }
.data td { vertical-align: top; font-size: 13.5px; }
.data tr.click { cursor: pointer; }
.data tr.brand td { background: #fefce8; }
.data tr.open td { background: #fff7ed; }
.qcell { min-width: 14em; }
.pill { display: inline-block; padding: 1px 8px; border-radius: 99px; font-size: 12px; background: #f1f5f9; color: #475569; white-space: nowrap; margin-inline-start: 4px; }
.pill.good { background: #dcfce7; color: #166534; }
.pill.warn { background: #fef3c7; color: #92400e; }
.pill.bad { background: #fee2e2; color: #991b1b; }
.pill.brand-pill { background: #ffedd5; color: #c2410c; }
.pill.right { background: #dcfce7; color: #166534; }
.pill.wrong { background: #fee2e2; color: #991b1b; }
.answer { margin-top: 12px; border: 1px solid var(--line, #eee); border-radius: 10px; padding: 12px; display: grid; gap: 8px; }
.answer .text { white-space: pre-wrap; font-size: 14px; line-height: 1.6; margin: 0; }
.cites ol { margin: 4px 0 0; padding-inline-start: 20px; font-size: 13px; }
.cites li { margin: 2px 0; word-break: break-all; }
.verdict { gap: 8px; flex-wrap: wrap; }
.verdict input { min-width: 12em; }
.btn.on { background: #dcfce7; }
.qs { display: grid; gap: 8px; margin: 10px 0; }
.qrow { display: grid; grid-template-columns: 7em 8em minmax(0, 1fr) auto auto auto; gap: 8px; align-items: center; }
.qrow.off input[type=text], .qrow.off > input { color: var(--muted, #8a929c); }
@media (max-width: 760px) { .qrow { grid-template-columns: 1fr 1fr; } .qrow > input { grid-column: 1 / -1; } }
.warn-text { color: #b45309; }
.ok-text { color: #15803d; }
.mono { font-family: ui-monospace, Menlo, Consolas, monospace; }
</style>
