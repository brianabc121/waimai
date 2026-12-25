<script setup lang="ts">
// The side's "检查" tab (docs/NEWS_DESK_DESIGN.md §6.1): how far the story
// is from going out, in four groups — what the server checks by itself (a
// click goes to the place), the facts marked in the text one by one, the
// boxes only a person can tick, and notes that do not hold it up, the style
// notes with them. The marks listed here are the ones drawn in the text: a
// click opens the same card.
import { computed } from 'vue'
import { t } from '../../../i18n'
import { checksOf, type NewsCheck, type NewsIn } from './newsAdmin'
import type { BodyMark, CheckRow } from './paperText'

const props = defineProps<{
  f: NewsIn; rows: CheckRow[]; left: number; what: string; editable: boolean; notes: { k: string; sub?: string }[]
  marks: BodyMark[]; chk: NewsCheck | null; why: string; aiBusy: boolean; factSt: ('open' | 'bad' | 'ok' | 'gone')[]
}>()
const emit = defineEmits<{ jump: [string]; mark: [number]; 'ai-style': []; 'drop-fact': [number]; again: [] }>()
const boxes = computed(() => [...checksOf(props.f.kind), ...(props.f.used_ai ? ['ai'] : [])])
// each fact as it stands: to check, not in the material, checked, or no longer in the text
type FactRow = { i: number; x: string; st: 'open' | 'bad' | 'ok' | 'gone'; k: number }
const facts = computed<FactRow[]>(() => props.f.facts.map((x, i) => ({ i, x: x.x, st: props.factSt[i] ?? 'open', k: props.marks.find(m => m.fact === i)?.k ?? -1 })))
const factsLeft = computed(() => facts.value.filter(r => r.st === 'open' || r.st === 'bad').length)
const similar = computed(() => props.marks.filter(m => m.kind === 'similar'))
const style = computed(() => props.marks.filter(m => m.kind === 'style'))
const ruleName = (m: BodyMark) => t(m.rule === 'word' ? 'ad.nw.d.st.word' : 'ad.nw.d.st.' + (m.rule ?? ''))
function sub(r: CheckRow): string {
  if (r.ok) return ''
  switch (r.k) {
    case 'title_long': return t('ad.nw.d.r.title_sub')
    case 'body': return t('ad.nw.d.r.body_sub', { kind: t('ad.nw.k.' + props.f.kind), min: r.vars?.min ?? 0, max: r.vars?.max ?? 0 })
    case 'impact': return t('ad.nw.d.r.impact_sub')
    case 'similar': return t('ad.nw.d.r.similar_sub')
    case 'expires_past': return t('ad.nw.d.r.expires_sub')
  }
  return ''
}
</script>

<template>
  <div class="sck" data-testid="side-check">
    <div class="sum" :class="{ ok: !left }">
      <b v-if="!left" data-testid="nf-ready">✓ {{ t('ad.nw.d.sum_ok', { what }) }}</b>
      <b v-else data-testid="nf-missing">{{ t('ad.nw.d.sum_bad', { n: left, what }) }}</b>
      <small>{{ t('ad.nw.d.sum_hint') }}</small>
    </div>
    <p v-if="why" class="badc fl" data-testid="nf-check-failed">{{ t('ad.nw.d.chk_failed', { why }) }}
      <button type="button" class="btn link sm" @click="emit('again')">{{ t('ad.nw.d.chk_again') }}</button></p>

    <section>
      <h4>{{ t('ad.nw.d.g.system') }} <small>{{ t('ad.nw.d.g.system_em') }}</small></h4>
      <button v-for="r in rows" :key="r.k" type="button" class="crow" :class="r.ok ? 'good' : 'bad'" :data-row="r.k" @click="emit('jump', r.jump)">
        <i>{{ r.ok ? '✓' : '!' }}</i>
        <span>{{ t('ad.nw.d.r.' + r.k, r.vars) }}<small v-if="sub(r)">{{ sub(r) }}</small></span>
        <em v-if="!r.ok">{{ t('ad.nw.d.go') }} ›</em>
      </button>
      <div v-if="similar.length" class="sim" data-testid="nf-similar">
        <button v-for="m in similar" :key="m.k" type="button" @click="emit('mark', m.k)">{{ m.text }}</button>
      </div>
    </section>

    <section v-if="f.facts.length" data-testid="nf-facts">
      <h4>{{ t('ad.nw.d.g.facts') }} <small>{{ t('ad.nw.d.g.facts_em') }}</small></h4>
      <p class="fl" :class="factsLeft ? 'badc' : 'goodc'">{{ factsLeft ? t('ad.nw.d.facts_left', { n: factsLeft }) : t('ad.nw.d.facts_ok', { n: facts.filter(r => r.st === 'ok').length }) }}</p>
      <div v-for="r in facts" :key="r.i" class="fact" :class="r.st">
        <button type="button" :disabled="r.k < 0" data-testid="nf-fact" :data-state="r.st" @click="emit('mark', r.k)">
          <i></i><span>{{ r.x }}</span><small>{{ t('ad.nw.d.fst.' + r.st) }}</small>
        </button>
        <button v-if="r.st === 'gone' && editable" type="button" class="btn link sm" data-testid="nf-fact-drop" @click="emit('drop-fact', r.i)">{{ t('ad.nw.d.fact_drop') }}</button>
      </div>
    </section>

    <section>
      <h4>{{ t('ad.nw.d.g.human') }} <small>{{ t('ad.nw.d.g.human_em') }}</small></h4>
      <label v-for="k in boxes" :key="k" class="tick" :class="{ open: !f.checks[k] }">
        <input v-model="f.checks[k]" type="checkbox" :disabled="!editable" :data-check="k" /> <span>{{ t('ad.nw.chk.' + k) }}</span></label>
    </section>

    <section v-if="notes.length || style.length || chk?.ai_style">
      <h4>{{ t('ad.nw.d.g.notes') }} <small>{{ t('ad.nw.d.g.notes_em') }}</small></h4>
      <p v-for="n in notes" :key="n.k" class="note" :data-note="n.k"><i>i</i><span>{{ t('ad.nw.d.n.' + n.k) }}<small v-if="n.sub">{{ n.sub }}</small></span></p>
      <p v-if="style.length" class="note" data-note="style"><i>i</i><span>{{ t('ad.nw.d.n.style', { n: style.length }) }}<small>{{ t('ad.nw.d.n.style_sub') }}</small></span></p>
      <div v-if="style.length" class="styl" data-testid="nf-style-list">
        <button v-for="m in style" :key="m.k" type="button" data-testid="nf-style" :data-rule="m.rule" @click="emit('mark', m.k)">
          <b>{{ m.text }}</b><small>{{ ruleName(m) }}</small></button>
      </div>
      <button v-if="chk?.ai_style && editable" type="button" class="btn sm aist" :disabled="aiBusy" data-testid="nf-ai-style" @click="emit('ai-style')">
        {{ aiBusy ? t('ad.nw.ai.busy') : t('ad.nw.d.ai_style') }}</button>
    </section>
  </div>
</template>

<style scoped>
.sck { display: grid; gap: 14px; }
.sum { display: grid; gap: 4px; padding: 12px 14px; border-radius: 10px; background: #fff3f1; border: 1px solid #f3c9c3; }
.sum b { color: #9b1c1c; font-size: 15px; }
.sum.ok { background: #eef7ee; border-color: #c4e0c4; }
.sum.ok b { color: #2f6b2f; }
.sum small { color: #7a6a5c; line-height: 1.5; }
section { display: grid; gap: 4px; }
h4 { margin: 0 0 2px; font-size: 13px; color: #3d3027; }
h4 small { font-weight: 400; color: #9a8b7d; margin-inline-start: 4px; }
.crow { display: grid; grid-template-columns: 20px 1fr auto; gap: 8px; align-items: start; text-align: start; border: 0; background: none; padding: 6px 8px; border-radius: 8px; cursor: pointer; font: inherit; font-size: 13.5px; color: var(--ink); line-height: 1.5; }
.crow:hover { background: #f6f1ea; }
.crow i { font-style: normal; font-weight: 700; display: inline-grid; place-items: center; width: 18px; height: 18px; border-radius: 50%; font-size: 11px; margin-top: 2px; }
.crow.good i { background: #e3f1e3; color: #2f6b2f; }
.crow.bad i { background: #9b1c1c; color: #fff; }
.crow.bad span { color: #9b1c1c; font-weight: 600; }
.crow small { display: block; font-weight: 400; color: #8a7767; font-size: 12px; }
.crow em { font-style: normal; color: #9b1c1c; font-size: 12px; white-space: nowrap; margin-top: 2px; }
.sim { margin: 0 0 0 36px; display: grid; gap: 4px; }
.sim button { text-align: start; border: 0; font: inherit; font-size: 12.5px; color: #9b1c1c; background: #fff3f1; border-radius: 6px; padding: 4px 8px; cursor: pointer; }
.fl { margin: 0 0 2px; font-size: 12.5px; }
.badc { color: #9b1c1c; } .goodc { color: #2f6b2f; }
.fact { display: flex; align-items: center; gap: 4px; }
.fact > button:first-child { flex: 1; display: grid; grid-template-columns: 12px 1fr auto; gap: 8px; align-items: center; text-align: start; border: 0; background: none;
  padding: 5px 8px; border-radius: 8px; cursor: pointer; font: inherit; font-size: 13.5px; color: var(--ink); }
.fact > button:first-child:hover:not(:disabled) { background: #f6f1ea; }
.fact > button:disabled { cursor: default; }
.fact i { width: 10px; height: 10px; border-radius: 3px; }
.fact small { font-size: 12px; color: #8a7767; white-space: nowrap; }
.fact.open i { background: #f5c800; } .fact.open small { color: #8a6d00; }
.fact.bad i { background: #c62828; } .fact.bad span, .fact.bad small { color: #9b1c1c; }
.fact.ok i { background: #3f9a4a; } .fact.ok small { color: #2f6b2f; }
.fact.gone i { background: #cfc5b8; } .fact.gone span { color: #9a8b7d; text-decoration: line-through; }
.tick { display: grid; grid-template-columns: 18px 1fr; gap: 8px; align-items: start; font-size: 13.5px; line-height: 1.5; padding: 4px 8px; border-radius: 8px; }
.tick input { margin-top: 3px; width: 16px; height: 16px; }
.tick.open { background: #fff8ec; }
.note { display: grid; grid-template-columns: 18px 1fr; gap: 8px; margin: 0; font-size: 13px; line-height: 1.5; padding: 4px 8px; color: #1f4f99; }
.note i { font-style: italic; font-weight: 700; display: inline-grid; place-items: center; width: 18px; height: 18px; border-radius: 50%; background: #e3edfb; font-size: 11px; margin-top: 1px; }
.note small { display: block; color: #6b7a90; font-size: 12px; }
.styl { display: grid; gap: 2px; margin-inline-start: 34px; }
.styl button { display: flex; gap: 8px; align-items: baseline; text-align: start; border: 0; background: none; padding: 3px 6px; border-radius: 6px; cursor: pointer; font: inherit; font-size: 13px; }
.styl button:hover { background: #eef3fc; }
.styl b { font-weight: 500; color: #1f3f7a; text-decoration: underline wavy #2f6fdf 1px; text-underline-offset: 3px; }
.styl small { color: #6b7a90; font-size: 12px; }
.aist { justify-self: start; margin-inline-start: 34px; }
</style>
