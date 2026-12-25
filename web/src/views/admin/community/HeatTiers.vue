<script setup lang="ts">
// A table of tiers (docs/PLAZA_HEAT_DESIGN.md §9.1): at what heat a post is
// read how much further, and whether the platform lets it first. The
// platform's own table and each country's (§6.5) are this one; the rows are
// the page's and are changed in place.
import { t } from '../../../i18n'
import { HEAT_TIERS_MAX, type HeatTier } from './heat'
import { blank } from './heatForm'

const props = withDefaults(defineProps<{
  tiers: HeatTier[]
  // posts: how many of the last 30 days would reach each tier (after "试算");
  // undefined: the column is left out
  posts?: number[] | null
  tid?: string
}>(), { posts: undefined, tid: 'cyh-tier' })

function add() {
  if (props.tiers.length >= HEAT_TIERS_MAX) return
  const last = props.tiers[props.tiers.length - 1]
  props.tiers.push(last && !last.all ? { heat: last.heat * 2, km: last.km * 2, gate: 'review' } : { heat: 100, km: 100, gate: 'auto' })
}
function setAll(i: number, all: boolean) {
  const x = props.tiers[i]
  x.all = all
  if (!all && !x.km) x.km = (props.tiers[i - 1]?.km ?? 50) * 2
}
</script>

<template>
  <div class="scroll">
    <table class="tbl tiers" :data-testid="tid + 's'">
      <thead><tr><th></th><th>{{ t('cy.ht.t_heat') }}</th><th>{{ t('cy.ht.t_km') }}</th><th>{{ t('cy.ht.t_gate') }}</th><th v-if="posts !== undefined">{{ t('cy.ht.t_posts') }}</th><th></th></tr></thead>
      <tbody>
        <tr v-for="(x, i) in tiers" :key="i" :data-testid="tid">
          <td><span class="tag brand">{{ t('cy.ht.tier', { n: i + 1 }) }}</span></td>
          <td><input v-model.number="x.heat" type="number" :class="{ blank: blank(x.heat) }" min="1" max="1000000" :data-testid="`${tid}-heat-${i}`" /></td>
          <td class="km">
            <input v-if="!x.all" v-model.number="x.km" type="number" :class="{ blank: blank(x.km) }" min="1" max="5000" :data-testid="`${tid}-km-${i}`" />
            <span v-if="!x.all">{{ t('cy.ht.km') }}</span>
            <label v-if="i === tiers.length - 1" class="chk"><input type="checkbox" :checked="!!x.all" :data-testid="`${tid}-all-${i}`" @change="setAll(i, ($event.target as HTMLInputElement).checked)" /> {{ t('cy.ht.all') }}</label>
          </td>
          <td><select v-model="x.gate" :data-testid="`${tid}-gate-${i}`"><option value="auto">{{ t('cy.ht.gate.auto') }}</option><option value="review">{{ t('cy.ht.gate.review') }}</option></select></td>
          <td v-if="posts !== undefined" class="muted">{{ posts ? t('cy.ht.n_posts', { n: posts[i] ?? 0 }) : t('cy.ht.try_first') }}</td>
          <td><button type="button" class="btn link" :title="t('cy.ht.drop_tier')" :data-testid="`${tid}-drop-${i}`" @click="tiers.splice(i, 1)">✕</button></td>
        </tr>
      </tbody>
    </table>
  </div>
  <div class="row wrap">
    <button type="button" class="btn link" :disabled="tiers.length >= HEAT_TIERS_MAX || !!tiers[tiers.length - 1]?.all" :data-testid="tid + '-add'" @click="add">{{ t('cy.ht.add_tier') }}</button>
    <span class="muted small">{{ t('cy.ht.tiers_max') }}</span>
  </div>
</template>

<style scoped>
.scroll { overflow-x: auto; }
.tbl { width: 100%; border-collapse: collapse; font-size: 14px; font-variant-numeric: tabular-nums; }
.tbl th, .tbl td { text-align: start; padding: 7px 5px; border-bottom: 1px solid var(--line); white-space: nowrap; vertical-align: middle; }
.tbl th { font-weight: 500; color: var(--muted); font-size: 12px; }
input[type='number'], select { font: inherit; padding: 5px 8px; border: 1px solid var(--line); border-radius: 6px; box-sizing: border-box; background: #fff; }
input[type='number'] { width: 76px; }
select { width: auto; }
input.blank { border-color: #c0392b; outline: 1px solid #c0392b; }
td.km { display: flex; gap: 6px; align-items: center; }
.chk { display: inline-flex; gap: 6px; align-items: center; white-space: nowrap; }
</style>
