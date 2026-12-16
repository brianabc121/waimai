<script setup lang="ts">
// The request the message assistant wrote up, at the top of a conversation
// on the store's desk and in platform support (docs/MESSAGE_ASSISTANT_DESIGN.md §7.1).
// Every line it says the customer said links back to their message; a line
// whose sources did not check out is marked as inferred.
import { computed, ref, watch } from 'vue'
import { t } from '../../i18n'
import { LANGS } from '../../langs'
import { clock } from '../../chat'
import { copyText } from '../../voids'
import { intentName, memoryDay, type AssistCase, type AssistDo, type AssistMemory } from '../../assist'

const props = defineProps<{
  cases: AssistCase[] // newest first; the card is the newest one still open
  act?: (id: number, d: AssistDo, rating?: string, note?: string) => Promise<AssistCase> // none: read only
  // a "not right" may come with a sentence of what is right, which the
  // assistant learns from (the store's desk: docs/MESSAGE_ASSISTANT_V2_DESIGN.md §7.1 ③)
  noteOnBad?: boolean
  drafting?: boolean // the box already has the staff's own words: copy, do not fill
  intent?: (k: string) => string // the kind's name (platform support has its own kinds)
  noOrder?: boolean // no order page to open from here
  // "这位顾客说过": what the assistant remembers the customer said of
  // themselves, three at most, allergies first (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §6.3)
  remembered?: AssistMemory[]
}>()
const emit = defineEmits<{ fill: [text: string]; highlight: [id: string]; order: [id: number, no: string, edit: boolean]; changed: [c: AssistCase]; memory: [m: AssistMemory] }>()

const kind = (k: string) => props.intent ? props.intent(k) : intentName(k)
const c = computed(() => {
  const x = props.cases[0]
  return x && x.status !== 'done' ? x : null
})
const folded = ref(typeof window !== 'undefined' && window.innerWidth < 768)
const busy = ref(false), error = ref(''), copied = ref(false), rated = ref(false)
const noting = ref(false), note = ref('')
watch(() => c.value?.id, () => { error.value = ''; copied.value = false; rated.value = false; noting.value = false; note.value = '' })

const talking = computed(() => c.value?.status === 'active' || c.value?.status === 'confirming')
const s = computed(() => c.value?.summary ?? null)
// what was gathered: the summary's lines, or what the assistant has so far
const fields = computed(() => (s.value?.fields?.length ? s.value.fields : c.value?.fields ?? []).filter(f => f.value))
const lang = (code: string) => LANGS.find(l => l.code === code)?.name ?? code
const title = computed(() => s.value?.title || (c.value ? kind(c.value.intent || 'other') : ''))
const urgent = computed(() => !!(c.value?.urgent || s.value?.urgent))

// the chat's own id of a field's first source message the page can show
function source(src: number[]): string {
  for (const id of src ?? []) { const m = c.value?.msgs?.[String(id)]; if (m) return m }
  return ''
}
async function run(d: AssistDo, rating = '', text = '') {
  if (!props.act || !c.value || busy.value) return
  busy.value = true; error.value = ''
  try {
    const v = await props.act(c.value.id, d, rating, text.trim())
    if (d === 'feedback') { rated.value = true; noting.value = false; note.value = '' }
    emit('changed', v)
  } catch (e) {
    error.value = (e as { code?: string }).code === 'ASSIST_STATE' ? t('ast.err_state') : (e as Error).message
    if ((e as { code?: string }).code === 'ASSIST_STATE') emit('changed', c.value)
  }
  busy.value = false
}
async function reply() {
  const text = s.value?.reply ?? ''
  if (!text) return
  if (props.drafting) { await copyText(text); copied.value = true; window.setTimeout(() => { copied.value = false }, 2500) }
  else emit('fill', text)
}
const nextText = (n: { kind: string; order?: string }) => t('ast.n.' + n.kind, { no: n.order ?? '' })
</script>

<template>
  <section v-if="c" class="acard" :class="{ urgent, talking, folded }" data-testid="assist-card" :data-status="c.status" :data-case="c.id">
    <header class="ac-head" @click="folded = !folded">
      <span class="ac-kicker">✦ {{ t('ast.card') }}</span>
      <span v-if="!talking" class="ac-by">{{ t('ast.card_by', { time: clock(c.handed_at || c.started_at), n: c.turns }) }}</span>
      <button type="button" class="ac-fold" data-testid="assist-fold">{{ t(folded ? 'ast.unfold' : 'ast.fold') }}</button>
    </header>
    <template v-if="talking">
      <p class="ac-collect" data-testid="assist-collecting"><i class="dot"></i>{{ t('ast.st.active') }} · {{ t('ast.collecting') }}</p>
      <div v-if="!folded && fields.length" class="ac-fields">
        <div v-for="f in fields" :key="f.key" class="ac-f"><span>{{ f.label || f.key }}</span><b>{{ f.value }}</b></div>
      </div>
      <div v-if="!folded && remembered?.length" class="ac-mem" data-testid="assist-remembered"><b>{{ t('ast.mem.said_by') }}</b>
        <span v-for="m in remembered" :key="m.id" :class="{ al: m.kind === 'allergy' }" data-testid="assist-remembered-item" :data-kind="m.kind">{{ m.text }}<small>{{ memoryDay(m.said_at) }}</small><button v-if="m.src.length" type="button" class="ac-src" data-testid="assist-remembered-src" @click="emit('memory', m)">{{ t('ast.src') }}</button></span>
      </div>
      <div v-if="act" class="ac-acts"><button class="btn small" :disabled="busy" data-testid="assist-take" @click="run('take')">{{ t('ast.take') }}</button></div>
    </template>
    <template v-else>
      <h3 class="ac-title" data-testid="assist-title">{{ title }}</h3>
      <div class="ac-tags">
        <i class="k">{{ kind(c.intent || s?.intent || 'other') }}</i>
        <i :class="urgent ? 'bad' : 'n'" data-testid="assist-urgency">{{ t(urgent ? 'ast.urgent' : 'ast.normal') }}</i>
        <i v-if="c.lang" class="n">{{ lang(c.lang) }}</i>
        <i v-if="c.confirmed !== null" :class="c.confirmed ? 'ok' : 'n'" data-testid="assist-confirmed">{{ t(c.confirmed ? 'ast.confirmed' : 'ast.not_confirmed') }}</i>
        <i v-if="c.handoff_reason" class="n">{{ t('ast.reason', { r: t('ast.r.' + c.handoff_reason) }) }}</i>
        <i v-if="c.status === 'handling'" class="h">{{ c.taken_by ? t('ast.st.handling', { name: c.taken_by }) : t('ast.st.handling_any') }}</i>
        <i v-if="c.status === 'answered'" class="ok">{{ t('ast.st.answered') }}</i>
      </div>
      <template v-if="!folded">
        <div v-if="fields.length" class="ac-fields" data-testid="assist-fields">
          <div v-for="f in fields" :key="f.key" class="ac-f" data-testid="assist-field">
            <span>{{ f.label || f.key }}</span><b>{{ f.value }}</b>
            <button v-if="f.verified && source(f.src)" type="button" class="ac-src" data-testid="assist-src" @click="emit('highlight', source(f.src))">{{ t('ast.src') }}</button>
            <em v-else-if="!f.verified" class="ac-guess" data-testid="assist-inferred">{{ t('ast.inferred') }}</em>
          </div>
        </div>
        <p v-if="!s" class="ac-muted" data-testid="assist-summarizing">{{ t('ast.summarizing') }}</p>
        <template v-else>
          <div v-for="m in s.missing ?? []" :key="m" class="ac-miss">{{ t('ast.missing', { what: m }) }}</div>
          <div v-for="a in s.answered ?? []" :key="a" class="ac-said">{{ t('ast.answered', { what: a }) }}</div>
          <div v-for="(n, i) in s.next ?? []" :key="i" class="ac-next" data-testid="assist-next">
            <span>{{ t('ast.next', { what: nextText(n) }) }}</span>
            <button v-if="n.order_id && !noOrder" type="button" class="btn small" data-testid="assist-open-order" @click="emit('order', n.order_id!, n.order ?? '', n.kind === 'change_address')">{{ n.kind === 'change_address' ? t('ast.edit_order') : t('ast.open_order') }}</button>
          </div>
          <div v-if="s.reply && act && c.status !== 'answered'" class="ac-reply" data-testid="assist-reply">
            <div class="grow"><small>{{ t('ast.suggest') }}</small><p>{{ s.reply }}</p><p v-if="s.reply_store && s.reply_store !== s.reply" class="ac-muted">{{ t('ast.suggest_store', { t: s.reply_store }) }}</p></div>
            <button type="button" class="btn small" data-testid="assist-fill" @click="reply">{{ copied ? t('ast.copied') : t(drafting ? 'ast.copy' : 'ast.fill') }}</button>
          </div>
        </template>
      </template>
      <div v-if="!folded && remembered?.length" class="ac-mem" data-testid="assist-remembered"><b>{{ t('ast.mem.said_by') }}</b>
        <span v-for="m in remembered" :key="m.id" :class="{ al: m.kind === 'allergy' }" data-testid="assist-remembered-item" :data-kind="m.kind">{{ m.text }}<small>{{ memoryDay(m.said_at) }}</small><button v-if="m.src.length" type="button" class="ac-src" data-testid="assist-remembered-src" @click="emit('memory', m)">{{ t('ast.src') }}</button></span>
      </div>
      <div v-if="error" class="banner bad">{{ error }}</div>
      <div v-if="act" class="ac-acts">
        <button v-if="c.status === 'pending'" class="btn primary small" :disabled="busy" data-testid="assist-take" @click="run('take')">{{ t('ast.take') }}</button>
        <button class="btn small" :disabled="busy" data-testid="assist-done" @click="run('done')">{{ t('ast.done') }}</button>
        <button v-if="c.status === 'pending' || c.status === 'handling'" class="btn link small" :disabled="busy" data-testid="assist-resume" @click="run('resume')">{{ t('ast.resume') }}</button>
        <span class="ac-rate">
          <template v-if="rated || c.rating">{{ c.rating ? t(c.rating === 'good' ? 'ast.good' : 'ast.bad') + ' · ' : '' }}{{ t('ast.rated') }}</template>
          <template v-else>{{ t('ast.rate') }}
            <button type="button" :disabled="busy" data-testid="assist-good" @click="run('feedback', 'good')">👍 {{ t('ast.good') }}</button>
            <button type="button" :disabled="busy" :class="{ on: noting }" data-testid="assist-bad" @click="noteOnBad ? (noting = !noting) : run('feedback', 'bad')">👎 {{ t('ast.bad') }}</button>
          </template>
        </span>
        <form v-if="noting && !rated && !c.rating" class="ac-note" data-testid="assist-note" @submit.prevent="run('feedback', 'bad', note)">
          <input v-model="note" maxlength="500" :placeholder="t('kb.note_ph')" data-testid="assist-note-input" />
          <button class="btn primary small" :disabled="busy" data-testid="assist-note-send">{{ t('kb.note_send') }}</button>
          <button type="button" class="btn link small" :disabled="busy" data-testid="assist-note-skip" @click="run('feedback', 'bad')">{{ t('kb.note_skip') }}</button>
        </form>
      </div>
    </template>
  </section>
</template>

<style>
.acard { flex: none; margin: 10px 12px 0; background: #fff; border: 1px solid #f2c9a8; border-radius: 14px; padding: 12px 14px; display: grid; gap: 8px; box-shadow: 0 2px 8px rgba(160, 44, 32, .06);
  max-height: 55vh; overflow-y: auto; }
.acard.urgent { border-color: #e5352b; }
.acard.talking { border-color: #eadfcd; background: #fffdf8; }
.ac-head { display: flex; gap: 10px; align-items: center; cursor: pointer; font-size: 12.5px; color: #8a7a6c; }
.ac-kicker { color: var(--brand, #a02c20); font-weight: 700; }
.ac-by { flex: 1; min-width: 0; }
.ac-fold { margin-inline-start: auto; border: 0; background: none; color: #8a7a6c; font: inherit; cursor: pointer; }
.ac-title { margin: 0; font-size: 16px; color: #2f1810; }
.ac-tags { display: flex; flex-wrap: wrap; gap: 6px; }
.ac-tags i { font-style: normal; font-size: 12px; border-radius: 6px; padding: 1px 8px; background: #f3eee7; color: #6b5a4c; }
.ac-tags i.k { background: #fdeee4; color: #c2410c; } .ac-tags i.bad { background: #fde8e7; color: #b42318; }
.ac-tags i.ok { background: #e6f4ea; color: #1d6b42; } .ac-tags i.h { background: #e8effc; color: #2456b3; }
.ac-fields { display: grid; border-top: 1px solid #f1e8dc; padding-top: 6px; }
.ac-f { display: grid; grid-template-columns: 96px minmax(0, 1fr) auto; gap: 10px; align-items: baseline; padding: 4px 0; font-size: 14px; }
.ac-f span { color: #8a7a6c; } .ac-f b { font-weight: 500; color: #2f1810; overflow-wrap: anywhere; }
.ac-src { border: 1px solid #f2b48c; color: #c2410c; background: #fff; border-radius: 6px; font: inherit; font-size: 12px; padding: 0 8px; cursor: pointer; }
.ac-src:hover { background: #c2410c; color: #fff; }
.ac-guess { font-style: normal; font-size: 12px; color: #9a6700; background: #fff8e1; border-radius: 6px; padding: 0 6px; }
.ac-miss, .ac-said, .ac-muted { font-size: 13px; color: #8a7a6c; }
.ac-said { color: #6b5a4c; }
.ac-next { display: flex; gap: 10px; align-items: center; justify-content: space-between; background: #f7f3ee; border-radius: 10px; padding: 8px 12px; font-size: 14px; }
.ac-reply { display: flex; gap: 10px; align-items: flex-start; border: 1px dashed #e6c36a; background: #fffaf0; border-radius: 10px; padding: 8px 12px; }
.ac-reply .grow { flex: 1; min-width: 0; } .ac-reply small { color: #9a6700; font-size: 12px; } .ac-reply p { margin: 2px 0 0; font-size: 14px; overflow-wrap: anywhere; }
.ac-acts { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.ac-rate { margin-inline-start: auto; font-size: 12.5px; color: #8a7a6c; display: flex; gap: 6px; align-items: center; }
.ac-rate button { border: 1px solid #e5ded4; background: #fff; border-radius: 8px; padding: 2px 8px; font: inherit; font-size: 12.5px; cursor: pointer; }
.ac-rate button.on { border-color: #e5352b; color: #b42318; }
.ac-note { display: flex; gap: 6px; width: 100%; } .ac-note input { flex: 1; min-width: 0; font-size: 13px; }
/* what the customer said before (§6.3) */
.ac-mem { border: 1px solid #f0dfb0; background: #fffbeb; border-radius: 9px; padding: 6px 10px; font-size: 13px; display: flex; gap: 6px 12px; align-items: center; flex-wrap: wrap; }
.ac-mem b { color: #7a5a00; } .ac-mem span { display: inline-flex; gap: 6px; align-items: center; overflow-wrap: anywhere; }
.ac-mem .al { color: #b42318; font-weight: 700; } .ac-mem small { color: #9a7b3a; font-weight: 400; font-size: 12px; }
.ac-collect { margin: 0; font-size: 13.5px; color: #6b5a4c; display: flex; gap: 8px; align-items: center; }
.ac-collect .dot, .ast-tag.bot::before { width: 7px; height: 7px; border-radius: 50%; background: #e0a800; flex: none; display: inline-block; }
.acard.folded .ac-fields, .acard.folded .ac-acts { display: none; }
/* the tag on a list row */
.ast-tag { justify-self: start; font-size: 12px; border-radius: 6px; padding: 1px 8px; font-style: normal; display: inline-flex; gap: 5px; align-items: center; }
.ast-tag.bot { background: #f3eee7; color: #6b5a4c; } .ast-tag.bot::before { content: ''; }
.ast-tag.pending { background: #fdeee4; color: #c2410c; } .ast-tag.urgent { background: #fde8e7; color: #b42318; font-weight: 700; }
.ast-tag.handling { background: #e8effc; color: #2456b3; } .ast-tag.answered { background: #e6f4ea; color: #1d6b42; }
/* earlier requests beside the conversation */
.ast-hist { display: grid; gap: 2px; padding: 6px 0; border-bottom: 1px solid #f1e8dc; font-size: 13.5px; }
.ast-hist small { color: #8a7a6c; }
@media (max-width: 767px) { .acard { margin: 8px 8px 0; max-height: 60vh; } .ac-f { grid-template-columns: 80px minmax(0, 1fr) auto; } }
</style>
