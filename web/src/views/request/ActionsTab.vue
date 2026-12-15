<script setup lang="ts">
// The back office's "奖惩" tab (docs/STAFF_REQUEST_DESIGN.md §8, §10, effect
// picture 08): the store's warnings, fines and rewards on the left; on the
// right a new one or a draft being written (the rule, whether the person
// read it, earlier warnings on the same rule and the level they suggest,
// the clockings of a rule about attendance; a fine's or bonus's money and
// how it moves, with what the local law says), or one sent (signed,
// explained, reviewed, confirmed by the owner, the money handed in or paid,
// revoked); and the printed letter beside it.
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { blob, del, get, post, put } from '../../api'
import { stableKey } from '../../retry'
import { sendFile } from '../../directUpload'
import { LANGS } from '../../langs'
import { currencySymbol, loadLocale, locale, money, t, whenText, type Locale } from '../../i18n'
import { currentRole, session } from '../../session'
import { bonusWays, fineWays, howText, lawText, levelIcon, levelText, markOn, markStart, markText, reviewText, ruleName, ruleText, stateClass, stateText,
  jgError, warnLevels, type ActionBox, type ActionHint, type ActionInput, type ActionText, type ActKind, type DisciplineHint, type StaffAction,
  type StoreRule } from '../../discipline'
import { watermark } from '../work/proofPhoto'
import ActionLetter, { type LetterData } from './ActionLetter.vue'
import PaySheet from './PaySheet.vue'
import StaffFile from './StaffFile.vue'
import './disciplineStrings'
import MoneyBox from './MoneyBox.vue'

const props = defineProps<{ openId?: number | null }>()
const emit = defineEmits<{ count: [n: number]; settings: [] }>()
const bid = session.branchId!
const base = `/merchant/branches/${bid}`
const error = ref(''), notice = ref(''), busy = ref(false)

const box = ref<ActionBox | null>(null)
const rules = ref<StoreRule[]>([])
const filter = ref<'' | ActKind>('')
async function load() {
  try {
    box.value = await get<ActionBox>(`${base}/staff-actions`)
    emit('count', box.value.review)
  } catch (e) { error.value = jgError(e) }
}
// what might be worth a letter (§8.2, §8.4): the manager opens it, nothing goes by itself
const hints = ref<DisciplineHint[]>([])
async function loadHints() {
  try { hints.value = (await get<{ hints: DisciplineHint[] }>(`${base}/staff-actions/hints`)).hints } catch { /* the tab works without */ }
}
const monthText = (ym: string) => new Date(`${ym}-01T00:00:00`).toLocaleDateString(locale.value, { year: 'numeric', month: 'long' })
const hintText = (h: DisciplineHint) => t('jg.h.' + h.kind, { name: h.name, n: h.count, month: monthText(h.month) })
function hintFacts(h: DisciplineHint): string {
  if (h.kind === 'review') {
    const lines = (h.reviews ?? []).map(r => `${r.day} ★★★★★${r.comment ? ' “' + r.comment + '”' : ''}`)
    return [t('jg.h.facts_review', { n: h.count }), ...lines].join('\n')
  }
  return t('jg.h.facts_' + h.kind, { n: h.count, month: monthText(h.month) })
}
function fromHint(h: DisciplineHint) {
  startNew(h.kind === 'late' ? 'warning' : 'reward')
  const f = form.value!
  f.user_id = h.user_id; f.hint = h.key; f.facts = hintFacts(h)
  if (h.kind === 'late') f.rule_id = h.rule_id
  // a new form, its person and rule set: the clockings go in (the watch
  // below is for a change in the same form)
  void loadHint(true)
}
async function dropHint(h: DisciplineHint) {
  await act(async () => { await post(`${base}/staff-actions/hints/drop`, { key: h.key }); hints.value = hints.value.filter(x => x.key !== h.key) })
}
// a person's file (§8.5)
const fileOf = ref<number | null>(null)
async function loadRules() {
  try { rules.value = (await get<{ rules: StoreRule[] }>(`${base}/store-rules?lang=${locale.value}`)).rules.filter(r => r.active && r.here) } catch { /* shown when writing */ }
}
const items = computed(() => (box.value?.items ?? []).filter(x => !filter.value || x.kind === filter.value))
const person = (id: number) => box.value?.people.find(p => p.id === id)

// ---- one: new, a draft, or sent ----
const one = ref<StaffAction | null>(null)
const form = ref<ActionInput | null>(null)
const draftId = ref<number | null>(null)
const levelSet = ref(false)
const hint = ref<ActionHint | null>(null)
const tr = ref<ActionText | null>(null)
function blank(kind: ActKind): ActionInput {
  return { kind, level: kind === 'reward' ? 'praise' : kind === 'fine' ? 'fine' : 'note', user_id: 0, rule_id: null, facts: '', marks: [], expect: '',
    months: null, amount: 0, how: kind === 'fine' && noMoney.value ? 'record' : '' }
}
// fines carry no money in the store's country: recorded only (§8.3)
const noMoney = computed(() => box.value?.law?.fine_money === false)
const country = computed(() => box.value?.law?.country ?? '')
const cur = computed(() => box.value?.currency ?? '')
const withMoney = computed(() => form.value?.level === 'fine' || form.value?.level === 'bonus')
const ways = computed(() => form.value?.level === 'fine' ? (noMoney.value ? ['record'] as const : fineWays) : bonusWays)
function pickHow(h: ActionInput['how']) { if (form.value) { form.value.how = h; if (h === 'record') form.value.amount = 0 } }
function startNew(kind: ActKind) {
  one.value = null; draftId.value = null; hint.value = null; levelSet.value = false; tr.value = null; error.value = ''; notice.value = ''
  form.value = blank(kind)
}
// the letter opened last is the one shown (as the requests' open)
let openSeq = 0
async function open(id: number) {
  const n = ++openSeq
  error.value = ''; review.value = null; refusing.value = null; revoking.value = null; confirming.value = null
  try {
    const x = await get<StaffAction>(`${base}/staff-actions/${id}`)
    if (n !== openSeq) return
    one.value = x
    if (x.can_edit) {
      draftId.value = x.id; levelSet.value = true
      // a draft keeps its own months and clockings: the hint only says what it says (review 5b80f72 F09b-1)
      form.value = { kind: x.kind, level: x.level, user_id: x.user_id, rule_id: x.rule?.id ?? null, facts: x.facts, marks: x.marks, expect: x.expect, months: x.months,
        amount: x.amount, how: x.how }
      await loadHint(false)
    } else { form.value = null; draftId.value = null }
  } catch (e) { if (n === openSeq) error.value = jgError(e) }
}

// the hint: whether the person read the rule, the same rule before, the clockings
// fill: the person or the rule was just changed, so the hint's clockings and
// months go in; a draft opened keeps its own (review 5b80f72 F09b-1)
async function loadHint(fill: boolean) {
  const f = form.value
  if (!f || !f.user_id) { hint.value = null; return }
  try {
    const h = await get<ActionHint>(`${base}/staff-actions/hint?user=${f.user_id}${f.rule_id ? '&rule=' + f.rule_id : ''}`)
    if (form.value !== f) return
    hint.value = h
    if (f.kind !== 'warning' || !fill) return
    if (!levelSet.value) f.level = h.level as ActionInput['level']
    f.marks = h.marks
    f.months = h.months[f.level] ?? null
  } catch (e) { error.value = jgError(e) }
}
// the person or the rule changed in the same form: not a form replaced (a draft opened)
watch(() => [form.value, form.value?.user_id, form.value?.rule_id] as const, (now, was) => {
  if (form.value && was && now[0] === was[0] && (now[1] !== was[1] || now[2] !== was[2])) void loadHint(true)
})
function pickLevel(l: ActionInput['level']) {
  if (!form.value) return
  form.value.level = l; levelSet.value = true
  if (hint.value) form.value.months = hint.value.months[l] ?? form.value.months
}
const rule = computed(() => rules.value.find(r => r.id === form.value?.rule_id) ?? null)
const who = computed(() => form.value ? person(form.value.user_id)?.name ?? '' : one.value?.user_name ?? '')
const until = computed(() => {
  const m = form.value?.months
  if (!m || !box.value) return ''
  const d = new Date(box.value.today + 'T00:00:00')
  d.setMonth(d.getMonth() + m)
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
})
const moneyOk = computed(() => {
  const f = form.value
  if (!f || !withMoney.value) return true
  return !!f.how && (f.how === 'record' || f.amount > 0)
})
const canSend = computed(() => !!form.value && !!form.value.user_id && !!form.value.facts.trim() && (form.value.kind === 'reward' || !!form.value.rule_id) &&
  moneyOk.value)
const sameList = computed(() => (hint.value?.same ?? []).map(s => `${s.no} ${levelText(s.level)}`).join('、'))

async function save(send: boolean) {
  const f = form.value
  if (!f || busy.value) return
  if (send && !confirm(t('jg.f.confirm_send', { name: who.value }))) return
  busy.value = true; error.value = ''
  try {
    const body = { ...f, send }
    const x = draftId.value ? await put<StaffAction>(`${base}/staff-actions/${draftId.value}`, body) : await post<StaffAction>(`${base}/staff-actions`, body)
    notice.value = send ? t('jg.f.sent', { name: x.user_name }) : t('jg.f.saved')
    await Promise.all([load(), loadHints()])
    await open(x.id)
  } catch (e) { error.value = jgError(e) }
  busy.value = false
}
async function drop() {
  if (!draftId.value || !confirm(t('jg.f.confirm_drop'))) return
  await act(async () => { await del(`${base}/staff-actions/${draftId.value}`); form.value = null; one.value = null; draftId.value = null; await load() })
}
async function act(f: () => Promise<unknown>) {
  if (busy.value) return
  busy.value = true; error.value = ''
  try { await f() } catch (e) { error.value = jgError(e) }
  busy.value = false
}
async function reopen(x: StaffAction) { one.value = x; await load() }

// refused before a witness; reviewed; revoked
const refusing = ref<{ witness_id: number; witness_name: string } | null>(null)
const review = ref<{ result: 'keep' | 'lessen' | 'drop'; note: string; amount: number } | null>(null)
const reviewOk = computed(() => !!review.value && (review.value.result === 'keep' || !!review.value.note.trim()) &&
  (one.value?.kind !== 'fine' || review.value.result !== 'lessen' || (review.value.amount > 0 && review.value.amount < one.value.amount)))
// a manager's fine or bonus: the owner's word (§8.3, §8.4)
const confirming = ref<{ ok: boolean; note: string } | null>(null)
// One key for one press of confirm, review or revoke: pressed again after a
// lost answer it is the same press, answered with the letter as the first
// one left it (review 5b80f72 F09b-18).
const actKey = stableKey()
const sendConfirm = () => act(async () => {
  const id = one.value!.id
  try {
    const x = await post<StaffAction>(`${base}/staff-actions/${id}/confirm`, confirming.value, { 'Idempotency-Key': actKey.for({ confirm: id, ...confirming.value }) })
    actKey.done(); await reopen(x)
    confirming.value = null
  } catch (e) {
    // a "确认" that failed: both buttons back (review 5b80f72 F09b-15); a "不确认" keeps what was written
    if (confirming.value?.ok) confirming.value = null
    throw e
  }
})
// money in or out against it: a fine handed in, a bonus paid; a fine revoked
// with cash in: given back
const paying = ref<'receive' | 'pay' | 'back' | null>(null)
async function paid() { paying.value = null; notice.value = t('jg.a.paid'); if (one.value) await open(one.value.id) }
const revoking = ref<string | null>(null)
const witnesses = computed(() => (box.value?.people ?? []).filter(p => p.id !== one.value?.user_id))
const sendRefused = () => act(async () => {
  const r = refusing.value!
  await reopen(await post<StaffAction>(`${base}/staff-actions/${one.value!.id}/refused`,
    r.witness_id ? { witness_id: r.witness_id } : { witness_name: r.witness_name }))
  refusing.value = null
})
const sendReview = () => act(async () => {
  const id = one.value!.id
  const x = await post<StaffAction>(`${base}/staff-actions/${id}/review`, review.value, { 'Idempotency-Key': actKey.for({ review: id, ...review.value }) })
  actKey.done(); await reopen(x)
  review.value = null
})
const sendRevoke = () => act(async () => {
  if (!confirm(t('jg.a.confirm_revoke'))) return
  const id = one.value!.id
  const x = await post<StaffAction>(`${base}/staff-actions/${id}/revoke`, { note: revoking.value }, { 'Idempotency-Key': actKey.for({ revoke: id, note: revoking.value }) })
  actKey.done(); await reopen(x)
  revoking.value = null
})
// photos: watermarked with the store and the number
async function shoot(e: Event) {
  const input = e.target as HTMLInputElement
  const f = input.files?.[0]
  input.value = ''
  const x = one.value
  if (!f || !x) return
  await act(async () => {
    const { photo } = await watermark(f, [`${x.store} · ${x.user_name}`, `${new Date().toLocaleString()} · ${x.no}`])
    await sendFile(`${base}/staff-actions/${x.id}/files`, 'staff_action', photo)
    await open(x.id)
  })
}
const urls = ref<Record<number, string>>({})
watch(() => one.value?.files, async files => {
  for (const id of files ?? []) if (!urls.value[id]) { try { urls.value[id] = await blob(`/staff-action-files/${id}`) } catch { /* gone */ } }
})
onBeforeUnmount(() => { for (const u of Object.values(urls.value)) URL.revokeObjectURL(u) })
const big = ref<string | null>(null)

// the letter, in the store's language and maybe the person's
const second = ref<Locale | ''>('')
const langs = computed<Locale[]>(() => second.value && second.value !== locale.value ? [locale.value, second.value] : [locale.value])
// the second language's words for the letter open: read again when the
// letter changes too, and an answer for another letter is left (review
// 5b80f72 F09b-5)
let trFor = ''
watch(() => [second.value, one.value?.id, one.value?.state] as const, async ([l, id, state], was) => {
  if (was && l === was[0] && id === was[1] && state === was[2]) return
  const want = `${l}|${id ?? 0}`
  trFor = want
  tr.value = null
  if (!l) return
  await loadLocale(l)
  if (id && state !== 'draft') {
    try {
      const x = await post<ActionText>(`/staff-actions/${id}/translate`, { lang: l })
      if (trFor === want) tr.value = x
    } catch { /* the letter goes without */ }
  }
})
const letter = computed<LetterData | null>(() => {
  if (form.value) {
    const r = rule.value
    return { no: one.value?.no ?? '', store: one.value?.store ?? currentRole()?.branch_name ?? '', kind: form.value.kind, level: form.value.level, person: who.value,
      role: person(form.value.user_id)?.role ?? '', date: box.value?.today ?? '', rule: r ? { no: r.no, cat: r.cat, body: r.body } : null,
      months: form.value.months, until: until.value, facts: form.value.facts, marks: form.value.marks, expect: form.value.expect,
      issued_by: session.user?.display_name ?? '', issued_role: '', signed: null, amount: form.value.amount, currency: cur.value, how: form.value.how,
      law: lawText(box.value?.law, country.value) }
  }
  const x = one.value
  if (!x) return null
  const day = (iso: string | null) => iso ? iso.slice(0, 10) : null
  return { no: x.no, store: x.store, kind: x.kind, level: x.level, person: x.user_name, role: x.user_role, date: day(x.sent_at) ?? box.value?.today ?? '',
    rule: x.rule, months: x.months, until: x.expires_on, facts: x.facts, marks: x.marks, expect: x.expect, issued_by: x.issued_by,
    issued_role: x.issued_role, signed: day(x.ack_at), amount: x.amount, currency: x.currency, how: x.how, law: lawText(box.value?.law, x.country) }
})
function print() {
  document.body.classList.add('print-letter')
  const off = () => { document.body.classList.remove('print-letter'); window.removeEventListener('afterprint', off) }
  window.addEventListener('afterprint', off)
  window.print()
}
// a manager reading the person's side in their own language (§13)
const explainTr = ref('')
const translateExplain = () => act(async () => {
  explainTr.value = (await post<ActionText>(`/staff-actions/${one.value!.id}/translate`, { lang: locale.value })).explain
})
watch(() => one.value?.id, () => { explainTr.value = '' })

onMounted(async () => {
  await Promise.all([load(), loadRules(), loadHints()])
  if (props.openId) await open(props.openId)
})
// another letter asked for while the tab is open (a person's file, review 5b80f72 F09b-4)
watch(() => props.openId, id => { if (id && id !== one.value?.id) void open(id) })
defineExpose({ load })
</script>

<template>
  <section class="jg" data-testid="jg-tab">
    <div v-if="error" class="banner bad" data-testid="jg-error">{{ error }}</div>
    <div v-if="notice" class="banner ok" data-testid="jg-notice">{{ notice }}</div>
    <div v-if="hints.length" class="jg-hints" data-testid="jg-hints">
      <b class="jg-hints-h">💡 {{ t('jg.h.title') }}</b>
      <span v-for="h in hints" :key="h.key" class="jg-hint" data-testid="jg-hint" :data-kind="h.kind" :data-user="h.user_id">
        <span>{{ hintText(h) }}</span>
        <button class="btn small" :class="h.kind === 'late' ? 'danger-o' : ''" data-testid="jg-hint-go" @click="notice = ''; fromHint(h)">
          {{ h.kind === 'late' ? t('jg.o.new_warning') : t('jg.o.new_praise') }}</button>
        <button class="btn link small" :title="t('jg.h.drop_hint')" data-testid="jg-hint-drop" @click="dropHint(h)">{{ t('jg.h.drop') }}</button>
      </span>
      <span class="small muted jg-hints-note">{{ t('jg.h.note') }}</span>
    </div>
    <div class="jg-grid" :class="{ letter: !!letter }">
      <!-- the list -->
      <div class="ox-panel jg-list">
        <div class="row between jg-tools">
          <div class="seg light">
            <button :class="{ on: !filter }" data-filter="" @click="filter = ''">{{ t('jg.o.all') }}</button>
            <button :class="{ on: filter === 'warning' }" data-filter="warning" @click="filter = 'warning'">{{ t('jg.kind.warning') }}</button>
            <button :class="{ on: filter === 'fine' }" data-filter="fine" @click="filter = 'fine'">{{ t('jg.kind.fine') }}</button>
            <button :class="{ on: filter === 'reward' }" data-filter="reward" @click="filter = 'reward'">{{ t('jg.o.new_reward') }}</button>
          </div>
        </div>
        <div class="row jg-new">
          <button class="btn primary small" data-testid="jg-new-warning" @click="startNew('warning')">＋ {{ t('jg.o.new_warning') }}</button>
          <button class="btn small" data-testid="jg-new-fine" @click="startNew('fine')">💸 {{ t('jg.o.new_fine') }}</button>
          <button class="btn small" data-testid="jg-new-praise" @click="startNew('reward')">🏅 {{ t('jg.o.new_reward') }}</button>
        </div>
        <p v-if="box?.review" class="small jg-review-n">{{ t('jg.o.review_n', { n: box.review }) }}</p>
        <button v-for="x in items" :key="x.id" class="jg-item" :class="{ on: one?.id === x.id }" :data-no="x.no" :data-state="x.state" @click="notice = ''; open(x.id)">
          <span class="ic">{{ levelIcon[x.level] }}</span>
          <span class="grow">
            <span class="row between"><b>{{ levelText(x.level) }}<template v-if="x.rule"> · {{ t('jg.rule_no', { n: x.rule.no }) }} {{ t('jg.cat.' + x.rule.cat) }}</template></b>
              <span class="ox-pill" :class="stateClass(x)">{{ stateText(x) }}</span></span>
            <span class="small muted"><template v-if="x.public">🏆 </template>{{ x.user_name }} · {{ x.no }}<template v-if="x.amount"> · {{ money(x.amount, x.currency) }}</template><template v-if="x.facts"> · {{ x.facts.slice(0, 30) }}</template></span>
          </span>
        </button>
        <p v-if="box && !items.length" class="muted small jg-empty">{{ t('jg.o.empty') }}</p>
      </div>

      <!-- writing one -->
      <div v-if="form" class="ox-panel jg-main" data-testid="jg-form" :data-kind="form.kind">
        <div class="jg-h"><span class="ic">{{ levelIcon[form.level] }}</span><h2>{{ form.kind === 'warning' ? t('jg.kind.warning') : levelText(form.level) }}</h2>
          <span v-if="one" class="muted">{{ one.no }}</span><span v-if="one" class="ox-pill plain">{{ t('jg.st.draft') }}</span></div>
        <label class="jg-row"><span>{{ t('jg.f.person') }}</span>
          <span class="stack">
            <select v-model.number="form.user_id" data-testid="jg-person"><option :value="0" disabled>{{ t('jg.f.pick_person') }}</option>
              <option v-for="p in box?.people ?? []" :key="p.id" :value="p.id">{{ p.name }} · {{ t('role.' + p.role) }}</option></select>
            <span v-if="hint" class="small muted"><template v-if="hint.hired_on">{{ t('jg.f.hired', { day: hint.hired_on }) }} · </template>{{ t('jg.f.active_n', { n: hint.active }) }}
              · <button type="button" class="btn link small" data-testid="jg-file" @click="fileOf = form.user_id">{{ t('jg.file.open') }}</button></span>
            <span v-if="form.hint" class="small ok-t" data-testid="jg-from-hint">💡 {{ t('jg.h.from') }}</span>
          </span></label>
        <div v-if="form.kind === 'warning'" class="jg-row"><span>{{ t('jg.f.level') }}</span>
          <div class="jg-levels">
            <button v-for="l in warnLevels" :key="l" type="button" :class="{ on: form.level === l }" :data-level="l" @click="pickLevel(l)">
              <b>{{ levelText(l) }}</b>
              <small>{{ t('jg.lv.months', { n: hint?.months[l] ?? box?.settings[`${l}_months`] ?? '' }) }} · {{ l === 'final' ? t('jg.lv.explain_first') : t('jg.lv.at_once') }}</small></button>
          </div></div>
        <div v-if="form.kind === 'reward'" class="jg-row"><span>{{ t('jg.f.level') }}</span>
          <div class="seg light" data-testid="jg-reward-level">
            <button v-for="l in (['praise', 'bonus'] as const)" :key="l" type="button" :class="{ on: form.level === l }" :data-level="l"
              @click="form.level = l; form.amount = 0; form.how = ''">{{ levelIcon[l] }} {{ levelText(l) }}</button></div></div>
        <div class="jg-row"><span>{{ t('jg.f.rule') }}</span>
          <span class="stack">
            <select v-model="form.rule_id" data-testid="jg-rule">
              <option :value="null" :disabled="form.kind !== 'reward'">{{ form.kind !== 'reward' ? t('jg.f.pick_rule') : t('jg.f.no_rule') }}</option>
              <option v-for="r in rules" :key="r.id" :value="r.id">{{ ruleName(r) }} · {{ ruleText(r).slice(0, 30) }}</option></select>
            <span v-if="rule" class="jg-rule">{{ ruleText(rule) }}<template v-if="rule.suggest"><br /><span class="muted">{{ t('jg.f.suggested', { text: rule.suggest_tr || rule.suggest }) }}</span></template></span>
            <span v-if="hint?.rule" class="small" :class="hint.rule.read_at ? 'ok-t' : 'bad-t'" data-testid="jg-read">
              {{ hint.rule.read_at ? '✓ ' + t('jg.d.read', { name: who, day: hint.rule.read_at.slice(0, 10) }) : hint.rule.read_old ? t('jg.d.read_old', { name: who }) : t('jg.d.read_none', { name: who }) }}</span>
            <span v-if="hint?.same.length && form.kind === 'warning'" class="small warn-t" data-testid="jg-same">{{ t('jg.f.same', { n: hint.same.length, list: sameList, level: levelText(hint.level) }) }}</span>
            <span v-if="!rules.length" class="small muted">{{ t('jg.o.no_rules') }} <button class="btn link small" @click="emit('settings')">{{ t('jg.o.to_settings') }}</button></span>
          </span></div>
        <div class="jg-row"><span>{{ form.kind !== 'reward' ? t('jg.f.facts') : t('jg.f.reason') }}</span>
          <span class="stack">
            <table v-if="form.marks.length" class="jg-marks" data-testid="jg-marks">
              <tr><th>{{ t('jg.m.day') }}</th><th>{{ t('jg.m.shift') }}</th><th>{{ t('jg.m.on') }}</th><th>{{ t('jg.m.what') }}</th><th></th></tr>
              <tr v-for="(m, i) in form.marks" :key="m.day + i" :data-day="m.day"><td>{{ m.day }}</td><td>{{ markStart(m) }}</td><td>{{ markOn(m) }}</td>
                <td class="bad-t">{{ markText(m) }}</td><td><button class="btn link small" type="button" @click="form.marks.splice(i, 1)">×</button></td></tr>
            </table>
            <span v-if="form.marks.length" class="small muted">{{ t('jg.f.marks_hint') }}</span>
            <textarea v-model="form.facts" rows="3" maxlength="2000" data-testid="jg-facts" :placeholder="form.kind !== 'reward' ? t('jg.f.facts_ph') : t('jg.f.reason_ph')"></textarea>
          </span></div>
        <template v-if="withMoney">
          <div class="jg-row" data-testid="jg-money"><span>{{ form.level === 'fine' ? t('jg.f.how_fine') : t('jg.f.how_bonus') }}</span>
            <span class="stack">
              <div class="jg-ways">
                <button v-for="h in ways" :key="h" type="button" :class="{ on: form.how === h }" :data-how="h" @click="pickHow(h)">
                  <b>{{ howText(form.level, h) }}</b><small>{{ t(`jg.how.${form.level}.${h}_hint`) }}</small></button></div>
              <label v-if="form.how && form.how !== 'record'" class="jg-amt">{{ currencySymbol(cur) }}
                <MoneyBox v-model="form.amount" data-testid="jg-amount" /></label>
              <span v-if="form.level === 'fine' && noMoney" class="small warn-t" data-testid="jg-no-money">{{ t('jg.f.no_money') }}</span>
              <span v-if="!box?.decides_money && form.how !== 'record' && form.how" class="small warn-t" data-testid="jg-owner-confirms">{{ t('jg.f.owner_confirms') }}</span>
            </span></div>
          <div v-if="form.level === 'fine'" class="jg-law small" data-testid="jg-law"><b>⚖️ {{ t('jg.law.title') }}</b><p>{{ lawText(box?.law, country) }}</p></div>
        </template>
        <label v-if="form.kind === 'warning'" class="jg-row"><span>{{ t('jg.f.expect') }}</span>
          <textarea v-model="form.expect" rows="2" maxlength="1000" data-testid="jg-expect" :placeholder="t('jg.f.expect_ph')"></textarea></label>
        <div v-if="form.kind === 'warning'" class="jg-row"><span>{{ t('jg.f.months') }}</span>
          <span class="row wrap"><input v-model.number="form.months" type="number" min="1" max="36" class="jg-num" data-testid="jg-months" />
            <span class="small muted">{{ t('jg.f.months_n', { n: form.months ?? '' }) }}<template v-if="until">, {{ t('jg.f.until', { day: until }) }}</template> · {{ t('jg.f.expired_note') }}</span></span></div>
        <p v-if="form.level === 'final'" class="small warn-t">{{ t('jg.f.final_note', { n: box?.settings.explain_days ?? box?.settings.explain_default ?? 3 }) }}</p>
        <p v-if="form.level === 'fine'" class="small warn-t">{{ t('jg.f.fine_note', { n: box?.settings.explain_days ?? box?.settings.explain_default ?? 3 }) }}</p>
        <div class="jg-row"><span>{{ t('jg.d.photos') }}</span>
          <span class="row wrap">
            <button v-for="id in one?.files ?? []" :key="id" class="jg-thumb" @click="big = urls[id] ?? null"><img v-if="urls[id]" :src="urls[id]" alt="" /></button>
            <label v-if="one?.can_file" class="btn small" data-testid="jg-photo">📷 {{ t('jg.f.photo') }}<input type="file" accept="image/*" hidden @change="shoot" /></label>
            <span v-else class="small muted">{{ t('jg.f.photo_later') }}</span></span></div>
        <div class="jg-row"><span>{{ t('jg.l.langs') }}</span>
          <select v-model="second" data-testid="jg-lang2"><option value="">{{ t('jg.l.one_lang') }}</option>
            <option v-for="l in LANGS.filter(x => x.code !== locale)" :key="l.code" :value="l.code">{{ l.name }}</option></select></div>
        <div class="row wrap jg-acts">
          <button class="btn primary" :disabled="busy || !canSend" data-testid="jg-send" @click="save(true)">{{ t('jg.f.send', { name: who || '…' }) }}</button>
          <button class="btn" :disabled="busy || !form.user_id" data-testid="jg-save" @click="save(false)">{{ t('jg.f.save') }}</button>
          <button class="btn" :disabled="!form.user_id" data-testid="jg-print" @click="print">🖨 {{ t('jg.l.print') }}</button>
          <button v-if="draftId" class="btn link danger" data-testid="jg-drop" @click="drop">{{ t('jg.f.drop') }}</button>
        </div>
        <p v-if="form.kind === 'warning'" class="small muted">{{ t('jg.f.send_hint') }}</p>
      </div>

      <!-- one sent -->
      <div v-else-if="one" class="ox-panel jg-main" data-testid="jg-one" :data-state="one.state" :data-no="one.no">
        <div class="jg-h"><span class="ic">{{ levelIcon[one.level] }}</span><h2>{{ levelText(one.level) }}</h2><span class="muted">{{ one.no }}</span>
          <span class="ox-pill" :class="stateClass(one)" data-testid="jg-state">{{ stateText(one) }}</span></div>
        <div class="jg-row"><span>{{ t('jg.f.person') }}</span><span>{{ one.user_name }} · {{ t('role.' + one.user_role) }}<template v-if="one.hired_on"> · {{ t('jg.f.hired', { day: one.hired_on }) }}</template>
          · <button type="button" class="btn link small" data-testid="jg-file" @click="fileOf = one.user_id">{{ t('jg.file.open') }}</button>
          <span v-if="one.public" class="ox-pill ok" data-testid="jg-public">🏆 {{ t('jg.hb.on_board') }}</span></span></div>
        <div v-if="one.rule" class="jg-row"><span>{{ t('jg.f.rule') }}</span>
          <span class="stack"><span class="jg-rule"><b>{{ ruleName(one.rule) }}</b><br />{{ one.rule.body }}</span>
            <span class="small" :class="one.rule.read_at ? 'ok-t' : 'bad-t'">{{ one.rule.read_at ? '✓ ' + t('jg.d.read', { name: one.user_name, day: one.rule.read_at.slice(0, 10) })
              : one.rule.read_old ? t('jg.d.read_old', { name: one.user_name }) : t('jg.d.read_none', { name: one.user_name }) }}</span></span></div>
        <div class="jg-row"><span>{{ one.kind !== 'reward' ? t('jg.f.facts') : t('jg.f.reason') }}</span>
          <span class="stack">
            <table v-if="one.marks.length" class="jg-marks"><tr v-for="m in one.marks" :key="m.day"><td>{{ m.day }}</td><td>{{ markStart(m) }}</td><td>{{ markOn(m) }}</td><td class="bad-t">{{ markText(m) }}</td></tr></table>
            <span class="pre">{{ one.facts }}</span></span></div>
        <div v-if="one.expect" class="jg-row"><span>{{ t('jg.f.expect') }}</span><span class="pre">{{ one.expect }}</span></div>
        <div v-if="one.how" class="jg-row" data-testid="jg-one-money"><span>{{ t('jg.d.amount') }}</span>
          <span class="stack"><span><b v-if="one.how !== 'record'" class="jg-big-amt">{{ money(one.amount, one.currency) }}</b>
            <span v-if="one.from_amount" class="muted small"> · {{ t('jg.d.was', { n: money(one.from_amount, one.currency) }) }}</span>
            · {{ howText(one.level, one.how) }}</span>
            <span v-if="one.moved" class="small ok-t" data-testid="jg-moved">{{ t(one.level === 'fine' ? 'jg.d.moved_fine' : 'jg.d.moved_bonus', { n: money(one.moved, one.currency) }) }}</span>
            <span v-if="one.confirmed_by" class="small muted">{{ t('jg.d.confirmed', { name: one.confirmed_by }) }}</span></span></div>
        <div v-if="one.files.length || one.can_file" class="jg-row"><span>{{ t('jg.d.photos') }}</span>
          <span class="row wrap">
            <button v-for="id in one.files" :key="id" class="jg-thumb" :data-file="id" @click="big = urls[id] ?? null"><img v-if="urls[id]" :src="urls[id]" alt="" /></button>
            <label v-if="one.can_file" class="btn small" data-testid="jg-photo">📷 {{ t('jg.f.photo') }}<input type="file" accept="image/*" hidden @change="shoot" /></label></span></div>
        <ul class="jg-steps" data-testid="jg-steps">
          <li v-if="one.sent_at">{{ t('jg.d.sent', { name: one.issued_by, when: whenText(one.sent_at) }) }}</li>
          <li v-if="one.explain_until && one.state === 'explaining'" class="warn-t">{{ t('jg.d.until', { when: whenText(one.explain_until) }) }}</li>
          <li v-if="one.ack_at" class="ok-t">{{ t('jg.d.acked', { when: whenText(one.ack_at) }) }}</li>
          <li v-if="one.refused_at">{{ t('jg.d.refused', { when: whenText(one.refused_at), name: one.witness }) }}</li>
          <li v-if="one.seen_at" class="ok-t">{{ t('jg.d.seen', { when: whenText(one.seen_at) }) }}</li>
          <li v-if="one.reviewed_at">{{ t('jg.d.reviewed', { name: one.reviewed_by, result: reviewText(one) }) }}<template v-if="one.review_note">：{{ one.review_note }}</template>
            <template v-if="one.from_level"> · {{ t('jg.d.from_level', { level: levelText(one.from_level) }) }}</template></li>
          <li v-if="one.revoked_at && !one.reviewed_at">{{ t('jg.d.revoked', { name: one.revoked_by, note: one.revoke_note }) }}</li>
          <li v-if="one.expires_on && one.state !== 'revoked'">{{ t('jg.d.expires', { day: one.expires_on }) }}</li>
        </ul>
        <div v-if="one.kind !== 'reward'" class="jg-explain" data-testid="jg-explain">
          <b>{{ t('jg.d.explain') }}</b>
          <p v-if="one.explain" class="pre">{{ one.explain }}</p><p v-else class="muted small">{{ t('jg.d.no_explain') }}</p>
          <p v-if="explainTr" class="pre muted">{{ explainTr }}</p>
          <button v-if="one.explain && !explainTr" class="btn link small" @click="translateExplain">🌐 {{ t('jg.d.translate') }}</button>
        </div>
        <!-- review a final warning or a fine -->
        <div v-if="one.can_review" class="jg-box stack" data-testid="jg-review">
          <b>{{ t('jg.a.review') }}</b><p class="small muted">{{ one.kind === 'fine' ? t('jg.a.review_hint_fine') : t('jg.a.review_hint') }}</p>
          <div class="seg light"><button v-for="r in (['keep', 'lessen', 'drop'] as const)" :key="r" :class="{ on: review?.result === r }" :data-result="r"
            @click="review = { result: r, note: review?.note ?? '', amount: review?.amount ?? 0 }">{{ one.kind === 'fine' && r === 'lessen' ? t('jg.rv.lessen_fine') : t('jg.rv.' + r) }}</button></div>
          <label v-if="review?.result === 'lessen' && one.kind === 'fine'" class="jg-amt">{{ t('jg.a.lessen_to') }} {{ currencySymbol(one.currency) }}
            <MoneyBox v-model="review.amount" data-testid="jg-review-amount" /></label>
          <input v-if="review" v-model="review.note" maxlength="500" :placeholder="t('jg.a.note')" data-testid="jg-review-note" />
          <p v-if="review && one.kind === 'fine' && !box?.decides_money && review.result !== 'drop' && one.how !== 'record'" class="small warn-t">{{ t('jg.f.owner_confirms') }}</p>
          <button class="btn primary" :disabled="busy || !reviewOk" data-testid="jg-review-go" @click="sendReview">{{ t('jg.a.review') }}</button>
        </div>
        <!-- the owner confirms a manager's fine or bonus -->
        <div v-if="one.can_confirm" class="jg-box stack" data-testid="jg-confirm">
          <b>{{ t('jg.a.confirm_h', { name: one.issued_by }) }}</b>
          <div class="row wrap">
            <button class="btn primary" :disabled="busy" data-testid="jg-confirm-ok" @click="confirming = { ok: true, note: '' }; sendConfirm()">{{ t('jg.a.confirm_ok') }}</button>
            <button v-if="!confirming" class="btn" data-testid="jg-confirm-no" @click="confirming = { ok: false, note: '' }">{{ t('jg.a.confirm_no') }}</button></div>
          <template v-if="confirming && !confirming.ok">
            <input v-model="confirming.note" maxlength="500" :placeholder="t('jg.a.confirm_no_ph')" data-testid="jg-confirm-note" />
            <button class="btn danger" :disabled="busy || !confirming.note.trim()" data-testid="jg-confirm-no-go" @click="sendConfirm">{{ t('jg.a.confirm_no') }}</button>
          </template>
        </div>
        <!-- given in person, would not sign -->
        <div v-if="refusing" class="jg-box stack" data-testid="jg-refuse-form">
          <label>{{ t('jg.a.witness') }}<select v-model.number="refusing.witness_id" data-testid="jg-witness"><option :value="0">—</option>
            <option v-for="p in witnesses" :key="p.id" :value="p.id">{{ p.name }}</option></select></label>
          <input v-if="!refusing.witness_id" v-model="refusing.witness_name" maxlength="40" :placeholder="t('jg.a.witness_name')" />
          <button class="btn primary" :disabled="busy || (!refusing.witness_id && !refusing.witness_name.trim())" data-testid="jg-refuse-go" @click="sendRefused">{{ t('jg.a.record') }}</button>
        </div>
        <div v-if="revoking !== null" class="jg-box stack" data-testid="jg-revoke-form">
          <p v-if="one.how && one.how !== 'record' && one.state === 'effective'" class="small muted">{{ t('jg.a.revoke_money') }}</p>
          <input v-model="revoking" maxlength="500" :placeholder="t('jg.a.revoke_ph')" data-testid="jg-revoke-note" />
          <button class="btn danger" :disabled="busy || !revoking.trim()" data-testid="jg-revoke-go" @click="sendRevoke">{{ t('jg.a.revoke') }}</button>
        </div>
        <div class="row wrap jg-acts">
          <button v-if="one.can_collect" class="btn primary" data-testid="jg-collect" @click="paying = 'receive'">{{ t('jg.a.collect') }} {{ money(one.amount - one.moved, one.currency) }}</button>
          <button v-if="one.can_pay" class="btn primary" data-testid="jg-pay" @click="paying = 'pay'">{{ t('jg.a.pay') }} {{ money(one.amount - one.moved, one.currency) }}</button>
          <button v-if="one.give_back" class="btn" data-testid="jg-give-back" @click="paying = 'back'">{{ t('jg.a.give_back', { n: money(one.give_back, one.currency) }) }}</button>
          <button v-if="one.can_refuse && !refusing" class="btn" data-testid="jg-refuse" @click="refusing = { witness_id: 0, witness_name: '' }">{{ t('jg.a.refused') }}</button>
          <label class="jg-lang">{{ t('jg.l.langs') }}<select v-model="second" data-testid="jg-lang2"><option value="">{{ t('jg.l.one_lang') }}</option>
            <option v-for="l in LANGS.filter(x => x.code !== locale)" :key="l.code" :value="l.code">{{ l.name }}</option></select></label>
          <button class="btn" data-testid="jg-print" @click="print">🖨 {{ t('jg.l.print') }}</button>
          <button v-if="one.can_revoke && revoking === null" class="btn link danger" data-testid="jg-revoke" @click="revoking = ''">{{ t('jg.a.revoke') }}</button>
        </div>
      </div>
      <div v-else class="ox-panel jg-main muted">{{ t('jg.o.pick') }}</div>

      <div v-if="letter" class="jg-paper">
        <ActionLetter :d="letter" :langs="langs" :tr="tr" />
        <p class="small muted">{{ t('jg.l.title_hint') }}<template v-if="tr"> · {{ t('jg.a.translated') }}</template></p>
      </div>
    </div>
    <div v-if="big" class="sheet-mask" @click="big = null"><img class="jg-big" :src="big" alt="" /></div>
    <PaySheet v-if="paying && one" :base="base" :mode="paying === 'receive' ? 'receive' : 'pay'" :name="one.user_name" :user-id="one.user_id"
      :action-id="paying === 'back' ? undefined : one.id" :max="paying === 'back' ? one.give_back ?? 0 : one.amount - one.moved" :currency="one.currency"
      :note="one.no" @done="paid" @close="paying = null" />
    <StaffFile v-if="fileOf" :user-id="fileOf" @close="fileOf = null" />
  </section>
</template>

<style scoped>
.jg-hints { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 14px; background: #fff8ea; border: 1px solid #f3dfb6; border-radius: 12px;
  padding: 8px 12px; margin-bottom: 12px; font-size: 13px; }
.jg-hints-h { color: #b45309; }
.jg-hint { display: inline-flex; align-items: center; gap: 6px; padding-inline-start: 12px; border-inline-start: 1px solid #f3dfb6; }
.jg-hints-note { margin-inline-start: auto; }
.btn.danger-o { border-color: var(--bad); color: var(--bad); background: #fff; }
.jg-grid { display: grid; grid-template-columns: minmax(280px, 380px) minmax(0, 1fr); gap: 14px; align-items: start; }
.jg-grid.letter { grid-template-columns: minmax(260px, 340px) minmax(0, 1fr) minmax(320px, 420px); }
.jg-grid > * { min-width: 0; }
.jg-tools { margin-bottom: 8px; }
.jg-new { gap: 6px; margin-bottom: 8px; }
.jg-review-n { color: var(--brand); font-weight: 600; margin: 0 0 6px; }
.jg-item { display: flex; gap: 10px; width: 100%; text-align: start; background: none; border: 0; border-top: 1px solid var(--line, #eee); padding: 10px 6px; cursor: pointer; }
.jg-item.on { background: #fdf2f2; box-shadow: inset 3px 0 0 var(--brand); }
.jg-item .ic { font-size: 18px; }
.jg-item .grow { display: flex; flex-direction: column; gap: 2px; min-width: 0; }
.jg-empty { padding: 12px 6px; }
.jg-h { display: flex; align-items: center; gap: 8px; margin-bottom: 10px; }
.jg-h h2 { margin: 0; font-size: 17px; }
.jg-h .ic { font-size: 20px; }
.jg-row { display: grid; grid-template-columns: 90px minmax(0, 1fr); gap: 10px; padding: 7px 0; align-items: start; }
.jg-row > span:first-child { color: var(--muted); font-size: 13px; padding-top: 4px; }
.jg-row .stack { gap: 4px; display: flex; flex-direction: column; }
.jg-levels { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 6px; }
.jg-levels button { border: 1px solid var(--line, #ddd); border-radius: 8px; background: #fff; padding: 6px; display: flex; flex-direction: column; cursor: pointer; }
.jg-levels button.on { border-color: var(--brand); background: #fdf2f2; color: var(--brand); }
.jg-levels small { font-size: 11px; color: var(--muted); }
.jg-rule { background: #fafaf9; border: 1px solid var(--line, #eee); border-radius: 8px; padding: 6px 8px; font-size: 13px; }
.jg-marks { width: 100%; border-collapse: collapse; font-size: 13px; }
.jg-marks th, .jg-marks td { border-bottom: 1px solid var(--line, #eee); padding: 4px; text-align: start; }
.jg-num { width: 70px; }
.jg-ways { display: grid; grid-template-columns: repeat(auto-fit, minmax(130px, 1fr)); gap: 6px; }
.jg-ways button { border: 1px solid var(--line, #ddd); border-radius: 8px; background: #fff; padding: 6px 8px; display: flex; flex-direction: column; gap: 2px;
  text-align: start; cursor: pointer; }
.jg-ways button.on { border-color: var(--brand); background: #fdf2f2; color: var(--brand); }
.jg-ways small { font-size: 11px; color: var(--muted); }
.jg-amt { display: flex; align-items: center; gap: 6px; font-weight: 700; font-size: 16px; }
.jg-amt input { width: 140px; font-size: 16px; }
.jg-big-amt { font-size: 17px; }
.jg-law { background: #fffaf0; border: 1px solid #f3dfb6; border-radius: 8px; padding: 6px 10px; margin: 4px 0; }
.jg-law p { margin: 2px 0 0; }
.jg-thumb { width: 54px; height: 54px; border-radius: 6px; overflow: hidden; border: 1px solid var(--line, #ddd); padding: 0; background: #f5f5f4; }
.jg-thumb img { width: 100%; height: 100%; object-fit: cover; }
.jg-acts { gap: 8px; margin-top: 10px; align-items: center; }
.jg-lang { display: flex; align-items: center; gap: 6px; font-size: 13px; }
.jg-steps { margin: 10px 0; padding-inline-start: 18px; font-size: 13px; }
.jg-explain { background: #fafaf9; border-radius: 8px; padding: 8px 10px; margin: 8px 0; }
.jg-explain p { margin: 4px 0; }
.jg-box { border: 1px solid var(--line, #ddd); border-radius: 8px; padding: 10px; margin-top: 8px; gap: 6px; }
.jg-paper { position: sticky; top: 12px; }
.jg-big { max-width: 92vw; max-height: 92vh; margin: auto; display: block; }
.pre { white-space: pre-wrap; }
.ok-t { color: var(--ok, #15803d); }
.bad-t { color: var(--bad, #b91c1c); }
.warn-t { color: #b45309; }
@media (max-width: 1280px) { .jg-grid.letter { grid-template-columns: minmax(240px, 320px) minmax(0, 1fr); } .jg-paper { grid-column: 1 / -1; position: static; } }
@media (max-width: 860px) { .jg-grid, .jg-grid.letter { grid-template-columns: minmax(0, 1fr); } }
</style>
