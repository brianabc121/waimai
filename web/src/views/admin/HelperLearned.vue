<script setup lang="ts">
// 学到的, on the 成长 tab (docs/HELPER_GROW_DESIGN.md 第 12 节 1., 效果图 04、05,
// 第二批): every word and order the helper learned by night, held or taken
// back, latest first; one opened shows where it came from (the questions as
// kept, the signs, each check of §8, the watch) and the platform withdraws
// (not learned again for 90 days), locks (never withdrawn by itself),
// unlocks and restores it (ZS72). "立刻学一次" runs the night's learning now.
// 第三批上: the answers and 你想做哪个？ it wrote (ZS59) with their card and how
// their trial goes against what people got before (ZS74, 效果图 06); with
// 先给我看再用 on, what waits for the platform's 用上 (ZS80).
import { computed, nextTick, ref, watch } from 'vue'
import { ApiError, get, post } from '../../api'
import { t } from '../../i18n'
import { fmtDate, fmtDateTime } from './util'
import { LEARN_KINDS_SHOWN, LEARN_STATUSES, langName, learnWhy, pct, type Learned, type LearnedList, type LearnedOf, type LearnRun, type Side } from './helperAdmin'

const props = defineProps<{ side: Side | '' }>()
const emit = defineEmits<{ ran: [] }>()
const list = ref<LearnedList | null>(null), open = ref<LearnedOf | null>(null)
const status = ref(''), kind = ref(''), lang = ref('')
const error = ref(''), note = ref(''), busy = ref(false)
const say = (e: unknown) => e instanceof ApiError && t('ad.fh.l.err.' + e.code) !== 'ad.fh.l.err.' + e.code ? t('ad.fh.l.err.' + e.code) : (e as Error).message

let turn = 0
async function load() {
  const n = ++turn
  try {
    const q = new URLSearchParams({ side: props.side, status: status.value, kind: kind.value, lang: lang.value })
    const v = await get<LearnedList>(`/admin/helper/learned?${q}`)
    if (n === turn) { list.value = v; error.value = '' }
  } catch (e) { if (n === turn) error.value = say(e) }
}
// which one is open: what comes late of one pressed before is not put in its
// place, 撤回 took back another (review 1184f67 F31-7)
let seen = 0
function shut() { seen++; open.value = null }
watch(() => [props.side, status.value, kind.value, lang.value], () => { shut(); void load() }, { immediate: true })
// reload: something else on the page changed what was learned (HelperGrow)
async function reload() {
  const x = open.value, n = seen
  await load()
  if (!x || n !== seen) return
  const v = await get<LearnedOf>(`/admin/helper/learned/${x.id}`).catch(() => null)
  if (v && n === seen) open.value = v
}
defineExpose({ load: reload })
const total = computed(() => Object.values(list.value?.counts ?? {}).reduce((a, b) => a + b, 0))
const langs = computed(() => [...new Set((list.value?.items ?? []).map(x => x.lang).concat(lang.value ? [lang.value] : []))].sort())

async function show(x: Learned) {
  if (open.value?.id === x.id) { shut(); return }
  const n = ++seen
  try {
    const v = await get<LearnedOf>(`/admin/helper/learned/${x.id}`)
    if (n !== seen) return
    open.value = v
    // on a narrow screen it is under the list: brought to sight
    await nextTick()
    document.querySelector('[data-testid=fh-learned-of]')?.scrollIntoView({ block: 'nearest' })
  } catch (e) { if (n === seen) error.value = say(e) }
}
async function act(a: 'withdraw' | 'lock' | 'unlock' | 'restore' | 'use') {
  const x = open.value
  if (!x || busy.value || (a === 'withdraw' && !confirm(t('ad.fh.l.withdraw_q', { p: x.phrase })))) return
  busy.value = true
  note.value = ''
  const n = ++seen
  try {
    const v = await post<LearnedOf>(`/admin/helper/learned/${x.id}/${a}`)
    if (n === seen) open.value = v
    // the phrase went to another entry while it waited: held, not in use
    const held = a === 'use' && v.status === 'hold' ? t('ad.fh.l.not_used', { why: whyText(v) }) : ''
    if (!held) note.value = t('ad.fh.l.done.' + a)
    await load()
    emit('ran')
    if (held) error.value = held
  } catch (e) { error.value = say(e) } finally { busy.value = false }
}
async function runNow() {
  if (busy.value) return
  busy.value = true
  note.value = ''
  try {
    const r = await post<LearnRun>('/admin/helper/learn/run')
    note.value = t('ad.fh.l.ran', { n: learnedOf(r), h: heldOf(r) })
    shut()
    await load()
    emit('ran')
  } catch (e) { error.value = say(e) } finally { busy.value = false }
}

// how a row says its status: watched for so many days of so many
function statusOf(x: Learned): string {
  if (x.status === 'watch' && x.live_at && x.watch_until) {
    const day = 86400000, from = Date.parse(x.live_at)
    const all = Math.max(1, Math.round((Date.parse(x.watch_until) - from) / day))
    return t('ad.fh.l.watch_days', { d: Math.min(all, Math.max(1, Math.ceil((Date.now() - from) / day))), n: all })
  }
  if (x.status === 'trial' && x.trial) return t('ad.fh.l.trial_n', { a: x.trial.a, b: x.trial.b })
  return t('ad.fh.l.st.' + x.status)
}
const isCard = (x: Learned) => x.kind === 'card' || x.kind === 'choose'
// what an answer says, its {1} {2} its places
const cardTitle = (x: Learned) => x.card?.title.zh ?? x.card?.title.en ?? ''
const cardSay = (x: Learned) => (x.card?.say.zh ?? x.card?.say.en ?? '').replace(/\{(\d)\}/g, (_, k: string) => '「' + (x.entries[+k - 1]?.title ?? '') + '」')
const whoOf = (x: Learned) => x.kind === 'order' ? t('ad.fh.l.chose', { p: fmtN(x.people) })
  : t(x.side === 'customer' ? 'ad.fh.l.who_c' : 'ad.fh.l.who', { p: fmtN(x.people), s: x.stores })
const fmtN = (n: number) => String(Math.round(n * 10) / 10)
// what held it or took it back; where that is another entry, by its name,
// never by a code of ours ("conflict", "same": review 1184f67 F31-17)
const whyText = (x: { why?: string; why_entry?: { title: string } }) => x.why ? whySays(x.why, x.why_entry?.title) : ''
const whySays = (v: string, title?: string) => {
  const k = learnWhy(v)
  return title || k !== 'conflict' && k !== 'same' ? t('ad.fh.l.why.' + k, { e: title ?? '' }) : t(`ad.fh.l.why.${k}_any`)
}
const pointsTo = (x: Learned) => x.kind === 'order' ? t('ad.fh.l.first', { e: x.entries[0]?.title ?? '—' }) : x.entries.map(e => e.title).join('、')
// a tip (第三批下, ZS61): its phrase is the page it is said on
// an answer's checks say what it was checked as (§8, ZS71, ZS67)
const whyOf = (x: LearnedOf, v: string) => whySays(x.checks.same && v === x.checks.same ? 'same' : v, x.why_entry?.title)

// each check of §8 as it said: [key, passed, what it says]; a check not
// reached (held before it) says so
type Check = [string, boolean | null, string]
const checks = computed<Check[]>(() => {
  const x = open.value
  if (!x) return []
  const c = x.checks, out: Check[] = []
  const of = (k: string, v: string, okText: string) => out.push([k, v === 'ok' ? true : v ? false : null, v === 'ok' ? okText : v ? whyOf(x, v) : t('ad.fh.l.c.not_run')])
  if (x.kind === 'tip') {
    // a tip is put together from the catalog's words, never by a model (ZS61)
    of('people', c.people, t('ad.fh.l.c.people_card', { p: fmtN(x.count.people), s: x.stores }))
    out.push(['tip_page', c.people === 'ok' ? true : null, t('ad.fh.l.c.tip_page_ok')])
    of('tip_text', c.phrase, t('ad.fh.l.c.tip_text_ok'))
    return out
  }
  if (isCard(x)) {
    of('people', c.people, t('ad.fh.l.c.people_card', { p: fmtN(x.count.people), s: x.stores }))
    of('money', c.money ?? '', t('ad.fh.l.c.money_ok'))
    of('same', c.same && c.same !== 'ok' ? 'same' : c.same === 'ok' || c.money === 'ok' ? 'ok' : '', t('ad.fh.l.c.same_ok'))
  } else of('people', c.people, x.kind === 'order' ? t('ad.fh.l.c.people_order', { p: fmtN(x.count.people) }) : t('ad.fh.l.c.people_ok', { p: fmtN(x.count.people), s: x.stores }))
  if (!isCard(x)) {
  of('phrase', c.phrase, t('ad.fh.l.c.phrase_ok'))
  if (x.kind === 'word') of('name', c.name, t('ad.fh.l.c.name_ok'))
  of('banned', c.banned, t('ad.fh.l.c.banned_ok'))
  if (x.kind === 'word') of('conflict', c.conflict, t('ad.fh.l.c.conflict_ok', { w: x.phrase }))
  }
  const ran = c.was > 0 || c.now > 0 || c.regress !== 'ok'
  out.push(['regress', !ran ? null : c.regress === 'ok', !ran ? t('ad.fh.l.c.not_run') : t('ad.fh.l.c.regress_n', { a: c.was, b: c.now }) + (c.lost?.length ? t('ad.fh.l.c.lost', { n: c.lost.length }) : '')])
  if (isCard(x)) {
    const w = c.write ?? ''
    out.push(['write', w === 'ok' ? true : w === '' || w === 'asking' || w === 'no_model' || w === 'failed' ? null : false,
      w === 'ok' ? t('ad.fh.l.c.write_ok') : w === '' ? t('ad.fh.l.c.not_run') : ['asking', 'no_model', 'failed'].includes(w) ? t('ad.fh.l.w.' + w) : t('ad.fh.l.w.dropped', { why: w })])
  }
  const m = !c.model ? '' : ['yes', 'no', 'unsure', 'asking', 'no_model'].includes(c.model) ? c.model : 'failed'
  out.push(['model', m === 'yes' ? true : m === 'no' || m === 'unsure' ? false : null, m ? t('ad.fh.l.m.' + m) : t('ad.fh.l.c.not_run')])
  return out
})
const chose = computed(() => {
  const x = open.value
  if (!x || x.kind !== 'order') return []
  return x.entries.map(e => ({ ...e, n: x.chose[e.id] ?? 0 }))
})
const learnedOf = (r: LearnRun) => (r.counts.word ?? 0) + (r.counts.order ?? 0) + (r.counts.card ?? 0) + (r.counts.tip ?? 0)
// the trial's two halves (ZS74)
const trial = computed(() => {
  const x = open.value
  if (!x?.trial || !isCard(x)) return null
  const tr = x.trial
  return { round: tr.round, rows: [{ k: 'a', n: tr.a, found: pct(tr.a_found, tr.a), bad: tr.a_bad }, { k: 'b', n: tr.b, found: pct(tr.b_found, tr.b), bad: tr.b_bad }] }
})
const heldOf = (r: LearnRun) => Object.values(r.held ?? {}).reduce((a, b) => a + b, 0)
</script>

<template>
  <div class="card flush fh-learned" data-testid="fh-learned">
    <div class="head row wrap">
      <h3 class="grow">{{ t('ad.fh.l.title') }} <span class="muted small">{{ t('ad.fh.l.n', { n: total }) }}</span></h3>
      <button class="btn small" :disabled="busy" data-testid="fh-learn-run" @click="runNow">{{ busy ? '…' : t('ad.fh.l.run') }}</button>
    </div>
    <p class="muted small fh-pad">{{ t('ad.fh.l.hint') }}</p>
    <div v-if="error" class="banner bad fh-pad">{{ error }}</div>
    <div v-if="note" class="banner ok fh-pad" data-testid="fh-learn-note">{{ note }}</div>
    <div class="fh-pad row wrap fh-learn-filter">
      <div class="fh-chips">
        <button class="fh-chip" :class="{ on: !status }" @click="status = ''">{{ t('ad.fh.l.all') }} {{ total }}</button>
        <button v-for="s in LEARN_STATUSES" :key="s" class="fh-chip" :class="{ on: status === s }" :data-testid="'fh-learn-st-' + s" @click="status = s">
          {{ t('ad.fh.l.st.' + s) }} {{ list?.counts[s] ?? 0 }}</button>
      </div>
      <select v-model="kind" class="fh-auto" data-testid="fh-learn-kind"><option value="">{{ t('ad.fh.l.any_kind') }}</option>
        <option v-for="k in LEARN_KINDS_SHOWN" :key="k" :value="k">{{ t('ad.fh.l.k.' + k) }}</option></select>
      <select v-model="lang" class="fh-auto"><option value="">{{ t('ad.fh.l.any_lang') }}</option><option v-for="l in langs" :key="l" :value="l">{{ langName(l) }}</option></select>
    </div>
    <div class="fh-learn-body" :class="{ opened: open }">
      <div class="fh-learn-list">
        <div v-if="list && !list.items.length" class="muted small fh-pad" data-testid="fh-learned-empty">{{ t('ad.fh.l.empty') }}</div>
        <table v-else-if="list" class="data">
          <thead><tr><th>{{ t('ad.fh.l.kind') }}</th><th>{{ t('ad.fh.l.what') }}</th><th>{{ t('ad.fh.l.where') }}</th><th>{{ t('ad.fh.l.taught') }}</th>
            <th>{{ t('ad.fh.l.status') }}</th><th class="right">{{ t('ad.fh.l.used') }}</th></tr></thead>
          <tbody><tr v-for="x in list.items" :key="x.id" class="fh-learn-row" :class="{ sel: open?.id === x.id }" data-testid="fh-learned-row" @click="show(x)">
            <td><span class="fh-chip" :class="'k-' + x.kind">{{ t('ad.fh.l.k.' + x.kind) }}</span></td>
            <td><template v-if="x.kind === 'tip'"><span class="muted small">{{ t('ad.fh.l.tip_on') }}</span> <b data-testid="fh-learned-phrase">{{ x.phrase }}</b> → {{ pointsTo(x) }}
              <div v-if="x.tip" class="muted small" data-testid="fh-learned-tip">“{{ x.tip }}”</div></template>
              <template v-else><b data-testid="fh-learned-phrase">{{ x.phrase }}</b> → {{ pointsTo(x) }}</template><div v-if="x.card" class="muted small">「{{ cardTitle(x) }}」</div>
              <div v-if="x.status === 'hold' || x.status === 'withdrawn'" class="muted small">{{ whyText(x) }}</div></td>
            <td class="nowrap small">{{ t('ad.fh.side.' + x.side) }} · {{ langName(x.lang) }}</td>
            <td class="nowrap small">{{ whoOf(x) }}</td>
            <td class="nowrap"><span class="fh-chip" :class="['st-' + x.status, { red: x.red }]" data-testid="fh-learned-status">{{ statusOf(x) }}</span><span v-if="x.locked" class="small" :title="t('ad.fh.l.locked')"> 🔒</span></td>
            <td class="right nowrap">{{ x.uses }} · <span :class="{ 'fh-bad': x.bad }">{{ x.bad }}</span></td>
          </tr></tbody>
        </table>
        <div v-else class="muted fh-pad">…</div>
      </div>

      <!-- one opened: where it came from (效果图 05) -->
      <aside v-if="open" class="fh-learn-of" data-testid="fh-learned-of">
        <div class="row"><h3 class="grow">{{ t('ad.fh.l.k.' + open.kind) }}：{{ open.phrase }}</h3><button class="btn small link" @click="open = null">×</button></div>
        <div class="muted small">{{ t('ad.fh.side.' + open.side) }} · {{ langName(open.lang) }} · {{ t('ad.fh.l.since', { d: fmtDate(open.live_at ?? open.created_at) }) }} · #{{ open.id }}</div>
        <div v-if="open.status === 'hold' || open.status === 'withdrawn'" class="banner" :class="open.red ? 'bad' : ''">{{ t('ad.fh.l.st.' + open.status) }}：{{ whyText(open) }}</div>
        <div v-if="open.status === 'waiting'" class="banner" data-testid="fh-learned-waiting"><b>{{ t('ad.fh.l.wait_h') }}</b> {{ t('ad.fh.l.wait_hint', { d: fmtDate(open.wait_until ?? null) }) }}</div>
        <template v-if="open.tip">
          <h4>{{ t('ad.fh.l.tip_h') }}</h4>
          <div class="fh-form" data-testid="fh-learned-tip-of">“{{ open.tip }}”<div class="muted small">{{ t('ad.fh.l.tip_where', { p: open.phrase }) }}</div></div>
        </template>
        <template v-if="open.card">
          <h4>{{ t('ad.fh.l.card') }}</h4>
          <div class="fh-form fh-card-shown" data-testid="fh-learned-card"><b>{{ cardTitle(open) }}</b><div>{{ cardSay(open) }}</div></div>
        </template>

        <h4>{{ open.kind === 'order' ? t('ad.fh.l.order_is') : t('ad.fh.l.to') }}</h4>
        <ol v-if="open.kind === 'order'" class="fh-asked"><li v-for="e in chose" :key="e.id">{{ e.title }} <span class="muted small">{{ e.n ? t('ad.fh.l.chose', { p: fmtN(e.n) }) : t('ad.fh.l.as_found') }}</span></li></ol>
        <div v-else class="fh-form">{{ open.entries.map(e => e.title).join('、') }}</div>

        <h4>{{ t('ad.fh.l.who_h', { s: open.count.strong, m: open.count.mid, w: open.count.weak, a: open.count.against }) }}</h4>
        <div class="small muted">{{ whoOf(open) }}<template v-if="open.count.new"> · {{ t('ad.fh.l.new', { n: open.count.new }) }}</template>
          <template v-if="open.count.units > 1"> · {{ t('ad.fh.l.same_net', { n: open.count.same_net, of: open.count.units }) }}</template>
          <template v-if="open.count.support"> · {{ t('ad.fh.l.support') }}</template></div>
        <ul v-if="open.asked.length" class="fh-asked" data-testid="fh-learned-asked"><li v-for="(q, i) in open.asked" :key="i">“{{ q.text }}” <span class="muted small">{{ q.page }} · {{ fmtDate(q.at) }}</span></li></ul>
        <p class="muted small">{{ t('ad.fh.l.asked_hint') }}</p>

        <h4>{{ t('ad.fh.l.checks') }}</h4>
        <div class="fh-checks">
          <div v-for="[k, ok, s] in checks" :key="k" class="fh-check" :data-testid="'fh-check-' + k">
            <span :class="ok === true ? 'yes' : ok === false ? 'no' : 'wait'">{{ ok === true ? '✓' : ok === false ? '✕' : '…' }}</span>
            <div><b>{{ t('ad.fh.l.c.' + k) }}</b><div class="muted small">{{ s }}</div></div>
          </div>
        </div>
        <ul v-if="open.checks.lost?.length" class="fh-asked small"><li v-for="q in open.checks.lost" :key="q.q + q.lang">“{{ q.q }}”</li></ul>

        <template v-if="trial">
          <h4>{{ t('ad.fh.l.trial_h') }}</h4>
          <table class="data fh-trial" data-testid="fh-learned-trial">
            <thead><tr><th></th><th class="right">{{ t('ad.fh.l.trial_asks') }}</th><th class="right">{{ t('ad.fh.l.trial_found') }}</th><th class="right">{{ t('ad.fh.l.trial_bad') }}</th></tr></thead>
            <tbody><tr v-for="r in trial.rows" :key="r.k" :data-testid="'fh-trial-' + r.k"><td>{{ t('ad.fh.l.trial_' + r.k) }}</td><td class="right">{{ r.n }}</td><td class="right">{{ r.found }}</td>
              <td class="right" :class="{ 'fh-bad': r.bad }">{{ r.bad }}</td></tr></tbody>
          </table>
          <p v-if="open.status === 'trial'" class="muted small">{{ t('ad.fh.l.trial_hint', { d: fmtDate(open.trial_until ?? null) }) }}<template v-if="trial.round > 1"> {{ t('ad.fh.l.trial_round2') }}</template></p>
        </template>
        <template v-if="open.status === 'watch' || open.status === 'live'">
          <h4>{{ t('ad.fh.l.watch_h') }}</h4>
          <div class="fh-watch"><div><b>{{ open.uses }}</b><small>{{ t('ad.fh.l.uses') }}</small></div><div><b>{{ open.good }}</b><small>{{ t('ad.fh.l.good') }}</small></div>
            <div><b :class="{ 'fh-bad': open.bad }">{{ open.bad }}</b><small>{{ t('ad.fh.l.bad') }}</small></div>
            <p class="muted small">{{ open.status === 'watch' ? t('ad.fh.l.watch_until', { d: fmtDate(open.watch_until) }) : t('ad.fh.l.live_hint') }}</p></div>
        </template>
        <p v-if="open.status === 'withdrawn'" class="muted small">{{ open.cool_until ? t('ad.fh.l.cool', { d: fmtDate(open.cool_until) }) : open.withdrawals >= 2 ? t('ad.fh.l.for_good') : '' }}</p>
        <p v-if="open.by" class="muted small">{{ t('ad.fh.l.by', { u: open.by, d: fmtDateTime(open.updated_at) }) }}</p>

        <div class="row wrap">
          <button v-if="open.status !== 'withdrawn' && open.status !== 'merged'" class="btn small" :disabled="busy" data-testid="fh-learned-withdraw" @click="act('withdraw')">{{ t('ad.fh.l.withdraw') }}</button>
          <button v-if="(open.status === 'watch' || open.status === 'live') && !open.locked" class="btn small" :disabled="busy" data-testid="fh-learned-lock" @click="act('lock')">{{ t('ad.fh.l.lock') }}</button>
          <button v-if="(open.status === 'watch' || open.status === 'live') && open.locked" class="btn small" :disabled="busy" data-testid="fh-learned-unlock" @click="act('unlock')">{{ t('ad.fh.l.unlock') }}</button>
          <button v-if="open.status === 'waiting'" class="btn small primary" :disabled="busy" data-testid="fh-learned-use" @click="act('use')">{{ t('ad.fh.l.use') }}</button>
          <button v-if="(open.status === 'withdrawn' || open.status === 'hold') && (!isCard(open) || open.card)" class="btn small" :disabled="busy" data-testid="fh-learned-restore" @click="act('restore')">{{ t('ad.fh.l.restore') }}</button>
          <span class="muted small grow">{{ t('ad.fh.l.act_hint') }}</span>
        </div>
      </aside>
    </div>
  </div>
</template>

<style scoped>
.fh-pad { padding: 0 12px; }
.fh-learn-filter { gap: 8px; padding-bottom: 8px; }
.fh-learn-filter button.fh-chip { border: 0; cursor: pointer; }
.fh-learn-body { display: grid; grid-template-columns: minmax(0, 1fr); gap: 12px; }
.fh-learn-body.opened { grid-template-columns: minmax(0, 3fr) minmax(300px, 2fr); }
.fh-learn-list { min-width: 0; overflow-x: auto; }
.fh-learn-row { cursor: pointer; } .fh-learn-row.sel td { background: #fff8e6; }
.fh-learn-of { display: grid; gap: 8px; align-content: start; margin: 0 12px 12px 0; padding: 14px; border: 1px solid var(--line); border-radius: 12px; }
.fh-learn-of h4 { margin: 6px 0 0; font-size: 13.5px; }
.fh-chip.k-word { background: #e5eefb; color: #1f4f8f; } .fh-chip.k-order { background: #fbf0dc; color: #8a5a12; }
.fh-chip.k-card, .fh-chip.k-choose { background: #efe7f7; color: #5b3a87; }
.fh-chip.st-trial { background: #efe7f7; color: #5b3a87; } .fh-chip.st-waiting { background: #fff3d6; color: #8a5a12; }
.fh-card-shown { display: grid; gap: 4px; padding: 10px; border-radius: 10px; background: #faf7f2; }
.fh-chip.st-watch { background: #fff3d6; color: #8a5a12; } .fh-chip.st-live { background: #e6f2ea; color: #2a6b3a; } .fh-chip.st-checking { background: #e5eefb; }
.fh-chip.st-hold, .fh-chip.st-withdrawn, .fh-chip.red { background: #fde8e3; color: #b3261e; } .fh-chip.st-merged { background: #eef0f2; }
.fh-checks { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px 12px; }
.fh-check { display: flex; gap: 8px; align-items: flex-start; font-size: 13px; }
.fh-check > span { flex: none; width: 20px; height: 20px; border-radius: 50%; display: grid; place-items: center; font-size: 12px; color: #fff; }
.fh-check .yes { background: #2a6b3a; } .fh-check .no { background: #b3261e; } .fh-check .wait { background: #cfd4da; color: #333; }
.fh-watch { display: flex; flex-wrap: wrap; gap: 6px 18px; align-items: center; }
.fh-watch > div { display: grid; } .fh-watch b { font-size: 20px; } .fh-watch small { color: var(--muted); font-size: 12px; } .fh-watch p { flex: 1 1 180px; margin: 0; }
.fh-bad { color: #a02c20; }
@media (max-width: 1023px) { .fh-learn-body.opened { grid-template-columns: minmax(0, 1fr); } .fh-learn-of { margin: 0 12px 12px; } }
@media (max-width: 767px) { .fh-checks { grid-template-columns: minmax(0, 1fr); } }
</style>
