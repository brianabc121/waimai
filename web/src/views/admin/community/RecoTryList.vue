<script setup lang="ts">
// A first page of "推荐" as the platform is shown it (docs/PLAZA_RECO_DESIGN.md
// §12.3, §12.5): each post with how it came there, the four factors of its
// score and which rule of the mixing gave it its place. `other`: the page
// it is held against; a post that stands elsewhere there (or is not in it)
// is marked.
import { t } from '../../../i18n'
import './recoRules'
import type { RecoTryPage } from './recoRules'

// `tight`: two lists stand side by side, so the four factors go under the
// post in a line of their own and the table keeps three columns
const props = defineProps<{ page: RecoTryPage; other?: RecoTryPage | null; name: string; tight?: boolean }>()
const num = (v: number) => v.toFixed(2)
// where the post stands in the other page: the same place, another (↑ ↓), or not there
function moved(id: number, i: number): '' | 'up' | 'down' | 'new' {
  if (!props.other) return ''
  const j = props.other.rows.findIndex(r => r.id === id)
  return j === i ? '' : j < 0 ? 'new' : j > i ? 'up' : 'down'
}
</script>

<template>
  <div class="rtl" :data-testid="'rtl-' + name" :data-n="page.rows.length" :data-found="page.found">
    <p v-if="!page.rows.length" class="muted small none" :data-testid="'rtl-none-' + name">{{ t('cy.ry.none') }}</p>
    <div v-else class="scroll">
      <table class="tbl">
        <thead><tr><th></th><th>{{ t('cy.ry.h_post') }}</th><th>{{ t('cy.ry.h_src') }}</th>
          <template v-if="!tight"><th class="num">{{ t('cy.ry.h_q') }}</th><th class="num">{{ t('cy.ry.h_like') }}</th><th class="num">{{ t('cy.ry.h_fresh') }}</th><th class="num">{{ t('cy.ry.h_dist') }}</th></template>
          <th class="num" :title="t('cy.ry.h_rule')">{{ t('cy.ry.h_score') }}</th></tr></thead>
        <tbody>
          <tr v-for="(r, i) in page.rows" :key="r.id" :class="moved(r.id, i)" data-testid="rtl-row" :data-id="r.id" :data-src="r.src" :data-rule="r.rule" :data-score="r.score" :data-like="r.like" :data-moved="moved(r.id, i) || undefined">
            <td class="pos">{{ i + 1 }}<i v-if="moved(r.id, i) === 'up'" aria-hidden="true">↑</i><i v-else-if="moved(r.id, i) === 'down'" aria-hidden="true">↓</i><i v-else-if="moved(r.id, i) === 'new'" aria-hidden="true">＋</i></td>
            <td class="post"><b>#{{ r.id }} {{ r.body || '—' }}</b>
              <small class="muted">{{ r.author }}<template v-if="r.city"> · {{ r.city }}</template><template v-if="r.tags.length"> · {{ r.tags.join(' / ') }}</template> · {{ t('cy.ry.views', { n: r.views }) }}<template v-if="r.new"> · {{ t('cy.ry.new') }}</template></small>
              <small v-if="tight" class="how" data-testid="rtl-how">{{ t('cy.ry.how', { q: num(r.q), l: num(r.like), f: num(r.fresh), d: num(r.dist) }) }}<template v-if="r.fit > 0"> · {{ t('cy.ry.fit', { n: num(r.fit) }) }}</template><template v-if="r.soon !== 1"> · {{ t('cy.ry.soon', { n: r.soon }) }}</template></small></td>
            <td class="src">{{ t('cy.ry.s.' + r.src) }}<small class="muted">{{ t('cy.ry.g.' + r.ring) }}</small></td>
            <template v-if="!tight">
              <td class="num">{{ num(r.q) }}</td>
              <td class="num">{{ num(r.like) }}<small v-if="r.fit > 0" class="muted">{{ t('cy.ry.fit', { n: num(r.fit) }) }}</small></td>
              <td class="num">{{ num(r.fresh) }}</td>
              <td class="num">{{ num(r.dist) }}<small v-if="r.soon !== 1" class="muted">{{ t('cy.ry.soon', { n: r.soon }) }}</small></td>
            </template>
            <td class="num"><b>{{ r.score.toFixed(3) }}</b><small class="rule" data-testid="rtl-rule">{{ t('cy.ry.u.' + r.rule) }}</small></td>
          </tr>
        </tbody>
      </table>
    </div>
    <p class="muted small foot" :data-testid="'rtl-found-' + name">{{ t('cy.ry.found', { n: page.found }) }}<template v-for="(n, k) in page.sources" :key="k"> · {{ t('cy.ry.s.' + k) }} {{ n }}</template></p>
  </div>
</template>

<style scoped>
.rtl { display: grid; gap: 6px; min-width: 0; }
.scroll { overflow-x: auto; }
.tbl { width: 100%; border-collapse: collapse; font-size: 13px; font-variant-numeric: tabular-nums; }
.tbl th, .tbl td { text-align: start; padding: 6px 8px; border-bottom: 1px solid var(--line); vertical-align: top; }
.tbl th { font-size: 12px; color: var(--muted); font-weight: 600; white-space: nowrap; }
.tbl .num { text-align: end; white-space: nowrap; }
.tbl small { display: block; font-size: 12px; }
.pos { white-space: nowrap; color: var(--muted); }
.pos i { font-style: normal; margin-inline-start: 3px; color: #c0561b; }
/* the post takes what the other columns leave and is cut with "…", so that
   two lists side by side show every number without scrolling */
.post { width: 100%; min-width: 160px; max-width: 0; }
.src { white-space: nowrap; }
.post b { display: block; font-weight: 500; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.rule, .how { color: #5d4a3c; }
tr.up td, tr.down td, tr.new td { background: #fff8e8; }
.none { text-align: center; padding: 18px 0; margin: 0; }
.foot { margin: 0; }
</style>
