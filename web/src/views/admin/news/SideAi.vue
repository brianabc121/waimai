<script setup lang="ts">
// The side's "AI 助手" tab (docs/NEWS_DESK_DESIGN.md §8): the reference text
// (editors only, cleared after 30 days), and the AI asked for one piece at a
// time — the whole draft, three titles, the lead, "对你有什么影响", or the
// paragraph the caret was last in, said shorter. Nothing goes in by itself:
// each answer waits for "用这个", what it changed is tinted for 3 seconds
// and "撤回" puts the editor's words back. A draft's facts go to the check
// tab, to be ticked off against the sources.
import { computed, reactive, toRaw } from 'vue'
import { t } from '../../../i18n'
import type { NewsBlock } from '../../../news'
import { deskError, draftNews, type NewsDeskInfo, type NewsDraft, type NewsDraftPart, type NewsFact, type NewsIn } from './newsAdmin'
import { bodyRunes, storyTexts } from './paperText'

const props = defineProps<{ f: NewsIn; info: NewsDeskInfo | null; editable: boolean; focusP: number }>()
// facts: 撤回 brings the facts back with the words; whole: a draft over it all, with facts of its own
const emit = defineEmits<{ flash: [string | number]; error: [string]; facts: [NewsFact[], string[]]; whole: [] }>()
const can = computed(() => !!props.info?.ai_draft && (props.f.kind === 'report' || props.f.kind === 'brief') && props.editable)
const busy = reactive({ part: '' as NewsDraftPart | 'all' | '' })
const got = reactive({
  all: null as NewsDraft | null, pick: 0, titles: [] as string[], dek: '', impact: [] as string[],
  shorter: null as { b: object; before: string; after: string } | null,
})
// what each answer replaced, for 撤回; which answers went in
const was = reactive<{ title?: string; dek?: string; impact?: string[]; usedTitle: number }>({ usedTitle: -1 })
type Part = 'title' | 'dek' | 'impact' | 'shorter'
const wasFacts: Partial<Record<Part, { facts: string; lines: string[] }>> = {}
const keepFacts = (k: Part) => { wasFacts[k] = { facts: JSON.stringify(props.f.facts), lines: storyTexts(props.f) } }
const backFacts = (k: Part) => { const w = wasFacts[k]; if (w) emit('facts', JSON.parse(w.facts) as NewsFact[], w.lines) }
const used = reactive({ dek: false, impact: false, shorter: false })

// the paragraph to shorten: the one the caret was last in
const para = computed(() => { const b = props.f.body[props.focusP]; return b?.t === 'p' && [...(b.x ?? '')].length >= 20 ? b : null })
const sources = () => props.f.sources.filter(s => s.name.trim() || s.url.trim()).map(s => ({ ...s, name: s.name.trim(), url: s.url.trim() }))
const soFar = () => [props.f.title, props.f.dek, ...props.f.body.map(b => b.x ?? (b.items ?? []).join('；'))].map(s => (s ?? '').trim()).filter(Boolean).join('\n').slice(0, 20000)

async function ask(part: NewsDraftPart | 'all') {
  if (part === 'all' && !props.f.refs.trim()) { emit('error', t('ad.nw.ai.need_refs')); return }
  busy.part = part
  try {
    const kind = props.f.kind === 'brief' ? 'brief' : 'report'
    if (part === 'all') { got.all = await draftNews({ kind, refs: props.f.refs, sources: sources() }); got.pick = 0 }
    else if (part === 'shorter') {
      const b = toRaw(para.value) ?? {}, before = para.value?.x ?? ''
      const d = await draftNews({ kind, refs: props.f.refs, sources: sources(), part, text: before })
      got.shorter = { b, before, after: d.body[0]?.x ?? '' }
      used.shorter = false
    } else {
      const d = await draftNews({ kind, refs: props.f.refs, sources: sources(), part, text: soFar() })
      if (part === 'titles') { got.titles = d.titles; was.usedTitle = -1 }
      if (part === 'dek') { got.dek = d.dek; used.dek = false }
      if (part === 'impact') { got.impact = d.impact; used.impact = false }
    }
  } catch (e) { emit('error', deskError(e)) }
  busy.part = ''
}
const helped = () => { props.f.used_ai = true }
function useTitle(i: number) {
  if (was.usedTitle < 0) { was.title = props.f.title; keepFacts('title') }
  props.f.title = got.titles[i]; was.usedTitle = i; helped(); emit('flash', 'title')
}
function undoTitle() { props.f.title = was.title ?? ''; was.usedTitle = -1; backFacts('title') }
function useDek() { was.dek = props.f.dek; keepFacts('dek'); props.f.dek = got.dek; used.dek = true; helped(); emit('flash', 'dek') }
function undoDek() { props.f.dek = was.dek ?? ''; used.dek = false; backFacts('dek') }
function useImpact() { was.impact = [...props.f.impact]; keepFacts('impact'); props.f.impact = [...got.impact]; used.impact = true; helped(); emit('flash', 'impact') }
function undoImpact() { props.f.impact = was.impact ?? ['', '']; used.impact = false; backFacts('impact') }
// the paragraph the answer is for, wherever it is by now: the one asked
// about, or one that says the same (an undo makes each anew). By its place
// alone another paragraph was written over once one was put in, taken out or
// dragged before it (review d70f746 F24-13). Changed since: nowhere.
function paraSaying(x: string): number {
  const own = props.f.body.findIndex(b => toRaw(b) === toRaw(got.shorter?.b) && b.x === x)
  return own >= 0 ? own : props.f.body.findIndex(b => b.t === 'p' && b.x === x)
}
function useShorter() {
  const s = got.shorter, i = s ? paraSaying(s.before) : -1
  if (!s) return
  if (i < 0) { emit('error', t('ad.nw.d.ai.shorter_gone')); return }
  keepFacts('shorter')
  props.f.body[i].x = s.after; used.shorter = true; helped(); emit('flash', i)
}
function undoShorter() {
  const s = got.shorter, i = s ? paraSaying(s.after) : -1
  if (!s) return
  if (i < 0) { emit('error', t('ad.nw.d.ai.shorter_gone')); return }
  props.f.body[i].x = s.before; used.shorter = false; backFacts('shorter')
}
// the whole draft over what is written: asked first
function useAll() {
  const d = got.all
  if (!d) return
  const has = props.f.title.trim() || props.f.dek.trim() || bodyRunes(props.f.body) > 0
  if (has && !confirm(t('ad.nw.ai.replace_ask'))) return
  props.f.title = d.titles[got.pick] ?? d.titles[0] ?? props.f.title
  props.f.dek = d.dek
  props.f.body = d.body.length ? d.body.map(b => ({ ...b }) as NewsBlock) : [{ t: 'p', x: '' }]
  if (props.f.kind === 'report') props.f.impact = d.impact.length ? [...d.impact] : ['', '']
  props.f.facts = d.facts.map(x => ({ x: x.x, ok: false }))
  emit('whole')
  helped()
  got.all = null
  emit('flash', 'all')
}
</script>

<template>
  <div class="sai" data-testid="side-ai">
    <label class="refs">
      <span><b>{{ t('ad.nw.d.ai.refs') }}</b> <small class="muted">{{ t('ad.nw.d.ai.refs_em') }}</small></span>
      <textarea v-model="f.refs" rows="6" :placeholder="t('ad.nw.f.refs_ph')" :disabled="!editable" data-testid="nf-refs"></textarea>
    </label>

    <p v-if="!info?.ai_draft" class="muted small">{{ t('ad.nw.d.ai.off') }}</p>
    <template v-else-if="can">
      <b class="ask">{{ t('ad.nw.d.ai.ask') }}</b>
      <div class="btns" data-testid="nf-ai">
        <button type="button" class="btn sm" :disabled="!!busy.part" data-testid="nf-ai-draft" @click="ask('all')">✦ {{ busy.part === 'all' ? t('ad.nw.ai.busy') : t('ad.nw.d.ai.all') }}</button>
        <button type="button" class="btn sm" :disabled="!!busy.part" data-testid="nf-ai-titles" @click="ask('titles')">✦ {{ busy.part === 'titles' ? t('ad.nw.ai.busy') : t('ad.nw.d.ai.titles') }}</button>
        <button type="button" class="btn sm" :disabled="!!busy.part" data-testid="nf-ai-dek" @click="ask('dek')">✦ {{ busy.part === 'dek' ? t('ad.nw.ai.busy') : t('ad.nw.d.ai.dek') }}</button>
        <button v-if="f.kind === 'report'" type="button" class="btn sm" :disabled="!!busy.part" data-testid="nf-ai-impact" @click="ask('impact')">✦ {{ busy.part === 'impact' ? t('ad.nw.ai.busy') : t('ad.nw.d.ai.impact') }}</button>
        <button type="button" class="btn sm" :disabled="!!busy.part || !para" :title="para ? '' : t('ad.nw.d.ai.shorter_pick')" data-testid="nf-ai-shorter" @click="ask('shorter')">
          ✦ {{ busy.part === 'shorter' ? t('ad.nw.ai.busy') : t('ad.nw.d.ai.shorter') }}</button>
      </div>
      <small v-if="!para" class="muted">{{ t('ad.nw.d.ai.shorter_pick') }}</small>

      <div v-if="got.all" class="res" data-testid="nf-ai-result">
        <b>{{ t('ad.nw.ai.titles') }}</b>
        <label v-for="(x, i) in got.all.titles" :key="i" class="tick"><input v-model="got.pick" type="radio" :value="i" /> <span>{{ x }}</span></label>
        <p class="dek">{{ got.all.dek }}</p>
        <p v-for="(b, i) in got.all.body" :key="i" class="small">{{ b.x ?? (b.items ?? []).join(' / ') }}</p>
        <ul v-if="got.all.impact.length" class="small"><li v-for="(x, i) in got.all.impact" :key="i">{{ x }}</li></ul>
        <b>{{ t('ad.nw.facts') }}</b>
        <ul class="small"><li v-for="(x, i) in got.all.facts" :key="i">{{ x.x }}</li></ul>
        <div class="row"><button type="button" class="btn primary sm" data-testid="nf-ai-use" @click="useAll">{{ t('ad.nw.ai.use') }}</button>
          <button type="button" class="btn sm" @click="got.all = null">{{ t('cancel') }}</button></div>
      </div>

      <div v-if="got.titles.length" class="res" data-testid="nf-ai-titles-result">
        <b>{{ t('ad.nw.d.ai.titles') }}</b>
        <div v-for="(x, i) in got.titles" :key="i" class="one"><span>{{ x }}</span>
          <button v-if="was.usedTitle === i" type="button" class="btn link sm" @click="undoTitle">{{ t('ad.nw.d.ai.used') }} · {{ t('ad.nw.d.ai.undo') }}</button>
          <button v-else type="button" class="btn sm" data-testid="nf-ai-use-title" @click="useTitle(i)">{{ t('ad.nw.d.ai.use_this') }}</button></div>
      </div>
      <div v-if="got.dek" class="res">
        <b>{{ t('ad.nw.d.ai.dek') }}</b>
        <div class="one"><span>{{ got.dek }}</span>
          <button v-if="used.dek" type="button" class="btn link sm" @click="undoDek">{{ t('ad.nw.d.ai.used') }} · {{ t('ad.nw.d.ai.undo') }}</button>
          <button v-else type="button" class="btn sm" data-testid="nf-ai-use-dek" @click="useDek">{{ t('ad.nw.d.ai.use_this') }}</button></div>
      </div>
      <div v-if="got.impact.length" class="res">
        <b>{{ t('ad.nw.d.ai.impact') }}</b>
        <ul class="small"><li v-for="(x, i) in got.impact" :key="i">{{ x }}</li></ul>
        <button v-if="used.impact" type="button" class="btn link sm" @click="undoImpact">{{ t('ad.nw.d.ai.used') }} · {{ t('ad.nw.d.ai.undo') }}</button>
        <button v-else type="button" class="btn sm" data-testid="nf-ai-use-impact" @click="useImpact">{{ t('ad.nw.d.ai.use_all') }}</button>
      </div>
      <div v-if="got.shorter" class="res" data-testid="nf-ai-shorter-result">
        <b>{{ t('ad.nw.d.ai.shorter') }}</b>
        <small class="muted">{{ t('ad.nw.d.ai.before') }}</small><p class="small was">{{ got.shorter.before }}</p>
        <small class="muted">{{ t('ad.nw.d.ai.after') }}</small><p class="small now">{{ got.shorter.after }}</p>
        <button v-if="used.shorter" type="button" class="btn link sm" @click="undoShorter">{{ t('ad.nw.d.ai.used') }} · {{ t('ad.nw.d.ai.undo') }}</button>
        <button v-else type="button" class="btn sm" data-testid="nf-ai-use-shorter" @click="useShorter">{{ t('ad.nw.d.ai.use_this') }}</button>
      </div>
    </template>

    <div class="rules">
      <b>{{ t('ad.nw.d.ai.rules_h') }}</b>
      <ol><li>{{ t('ad.nw.d.ai.rule1') }}</li><li>{{ t('ad.nw.d.ai.rule2') }}</li><li>{{ t('ad.nw.d.ai.rule3') }}</li><li>{{ t('ad.nw.d.ai.rule4') }}</li></ol>
    </div>
  </div>
</template>

<style scoped>
.sai { display: grid; gap: 12px; }
.refs { display: grid; gap: 6px; font-size: 13px; }
.refs textarea { width: 100%; font: inherit; font-size: 13px; resize: vertical; }
.ask { font-size: 13px; }
.btns { display: flex; flex-wrap: wrap; gap: 6px; }
.btns .btn { color: #5b3fa0; border-color: #d9cdf3; background: #faf7ff; }
.res { display: grid; gap: 6px; padding: 10px 12px; border: 1px solid #e4dbf6; border-radius: 10px; background: #fbf9ff; font-size: 13px; }
.res p, .res ul { margin: 0; }
.res ul { padding-inline-start: 1.2em; }
.res .dek { color: #6f5a4b; }
.res .one { display: grid; grid-template-columns: 1fr auto; gap: 8px; align-items: center; padding: 4px 0; border-top: 1px dashed #e4dbf6; }
.res .was { color: #8a7767; text-decoration: line-through; text-decoration-color: #d7c9bb; }
.res .now { background: #efe7fb; border-radius: 6px; padding: 4px 6px; }
.res .btn { justify-self: start; }
.tick { display: grid; grid-template-columns: 18px 1fr; gap: 6px; align-items: start; }
.row { display: flex; gap: 6px; }
.rules { font-size: 12.5px; color: #6b5d50; background: #f7f3ee; border-radius: 10px; padding: 10px 12px; }
.rules ol { margin: 4px 0 0; padding-inline-start: 1.3em; display: grid; gap: 2px; }
.small { font-size: 12.5px; }
</style>
