<script setup lang="ts">
// The side's "检查" tab (docs/NEWS_DESK_DESIGN.md §6.1): how far the story
// is from going out, in four groups — what the page checks by itself (a
// click goes to the place), the facts the AI draft listed, the boxes only a
// person can tick, and notes that do not hold it up.
import { computed } from 'vue'
import { t } from '../../../i18n'
import { checksOf, type NewsIn } from './newsAdmin'
import type { CheckRow } from './paperText'

const props = defineProps<{ f: NewsIn; rows: CheckRow[]; left: number; what: string; editable: boolean; similar: string[]; notes: { k: string; sub?: string }[] }>()
const emit = defineEmits<{ jump: [string] }>()
const boxes = computed(() => [...checksOf(props.f.kind), ...(props.f.used_ai ? ['ai'] : [])])
const factsOpen = computed(() => props.f.facts.filter(x => !x.ok).length)
function sub(r: CheckRow): string {
  if (r.ok) return ''
  switch (r.k) {
    case 'title_long': return t('ad.nw.d.r.title_sub')
    case 'body': return t('ad.nw.d.r.body_sub', { kind: t('ad.nw.k.' + props.f.kind), min: r.vars?.min ?? 0, max: r.vars?.max ?? 0 })
    case 'impact': return t('ad.nw.d.r.impact_sub')
    case 'similar': return t('ad.nw.d.r.similar_sub')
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

    <section>
      <h4>{{ t('ad.nw.d.g.system') }} <small>{{ t('ad.nw.d.g.system_em') }}</small></h4>
      <button v-for="r in rows" :key="r.k" type="button" class="crow" :class="r.ok ? 'good' : 'bad'" :data-row="r.k" @click="emit('jump', r.jump)">
        <i>{{ r.ok ? '✓' : '!' }}</i>
        <span>{{ t('ad.nw.d.r.' + r.k, r.vars) }}<small v-if="sub(r)">{{ sub(r) }}</small></span>
        <em v-if="!r.ok">{{ t('ad.nw.d.go') }} ›</em>
      </button>
      <ul v-if="similar.length" class="sim" data-testid="nf-similar"><li v-for="(s, i) in similar" :key="i">{{ s }}</li></ul>
    </section>

    <section v-if="f.facts.length" data-testid="nf-facts">
      <h4>{{ t('ad.nw.d.g.facts') }} <small>{{ t('ad.nw.d.g.facts_em') }}</small></h4>
      <p class="fl" :class="factsOpen ? 'badc' : 'goodc'">{{ factsOpen ? t('ad.nw.d.facts_left', { n: factsOpen }) : t('ad.nw.d.facts_ok', { n: f.facts.length }) }}</p>
      <label v-for="(x, i) in f.facts" :key="i" class="tick"><input v-model="x.ok" type="checkbox" :disabled="!editable" data-testid="nf-fact" /> <span>{{ x.x }}</span></label>
    </section>

    <section>
      <h4>{{ t('ad.nw.d.g.human') }} <small>{{ t('ad.nw.d.g.human_em') }}</small></h4>
      <label v-for="k in boxes" :key="k" class="tick" :class="{ open: !f.checks[k] }">
        <input v-model="f.checks[k]" type="checkbox" :disabled="!editable" :data-check="k" /> <span>{{ t('ad.nw.chk.' + k) }}</span></label>
    </section>

    <section v-if="notes.length">
      <h4>{{ t('ad.nw.d.g.notes') }} <small>{{ t('ad.nw.d.g.notes_em') }}</small></h4>
      <p v-for="n in notes" :key="n.k" class="note" :data-note="n.k"><i>i</i><span>{{ t('ad.nw.d.n.' + n.k) }}<small v-if="n.sub">{{ n.sub }}</small></span></p>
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
.sim { margin: 0 0 0 36px; padding: 0; list-style: none; display: grid; gap: 4px; font-size: 12.5px; color: #9b1c1c; }
.sim li { background: #fff3f1; border-radius: 6px; padding: 4px 8px; }
.fl { margin: 0 0 2px; font-size: 12.5px; }
.badc { color: #9b1c1c; } .goodc { color: #2f6b2f; }
.tick { display: grid; grid-template-columns: 18px 1fr; gap: 8px; align-items: start; font-size: 13.5px; line-height: 1.5; padding: 4px 8px; border-radius: 8px; }
.tick input { margin-top: 3px; width: 16px; height: 16px; }
.tick.open { background: #fff8ec; }
.note { display: grid; grid-template-columns: 18px 1fr; gap: 8px; margin: 0; font-size: 13px; line-height: 1.5; padding: 4px 8px; color: #1f4f99; }
.note i { font-style: italic; font-weight: 700; display: inline-grid; place-items: center; width: 18px; height: 18px; border-radius: 50%; background: #e3edfb; font-size: 11px; margin-top: 1px; }
.note small { display: block; color: #6b7a90; font-size: 12px; }
</style>
