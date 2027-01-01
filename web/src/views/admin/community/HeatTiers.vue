<script setup lang="ts">
// A table of tiers (docs/PLAZA_RECO_DESIGN.md §7.4): who reads a post of
// each tier (nearby by so many km, the whole country, everywhere), the heat
// it starts at (worked out every night, or one the platform writes), how
// many people it asks for, and whether the platform lets it first. The
// platform's own table and each country's are this one; the rows are the
// page's and are changed in place.
import { t } from '../../../i18n'
import { HEAT_TIERS_MAX, type HeatScope, type HeatTier } from './heat'
import { autoPct, badTier, TIER_RANGE } from './heatForm'

const props = withDefaults(defineProps<{
  tiers: HeatTier[]
  // posts: how many of the last 30 days would reach each tier (after "试算");
  // undefined: the column is left out
  posts?: number[] | null
  // cuts: where each tier starts today, as the night worked it out
  cuts?: number[] | null
  tid?: string
}>(), { posts: undefined, cuts: undefined, tid: 'cyh-tier' })

const SCOPES: HeatScope[] = ['km', 'country', 'world']
const rank = (s: HeatScope) => SCOPES.indexOf(s)

// a new tier reaches further and asks for more than the last
function add() {
  if (props.tiers.length >= HEAT_TIERS_MAX) return
  const last = props.tiers[props.tiers.length - 1]
  if (!last) { props.tiers.push({ scope: 'km', km: 100, heat: 100, people: 10, gate: 'auto' }); return }
  const scope: HeatScope = last.scope === 'km' ? 'country' : 'world'
  // the night's share is half of the last one's; of 1% there is no half, and it starts at a heat
  const pct = Math.floor((last.pct ?? 2) / 2)
  const start = last.auto && pct >= 1 ? { auto: true, pct, floor: (last.floor ?? 50) * 2 }
    : { heat: ((last.auto ? last.floor : last.heat) ?? 50) * 2 }
  props.tiers.push({ scope, ...start, people: (last.people || 5) * 2, gate: 'review' })
}
function setScope(i: number, scope: HeatScope) {
  const x = props.tiers[i]
  x.scope = scope
  if (scope === 'km' && !x.km) x.km = (props.tiers[i - 1]?.km ?? 50) * 2
}
// from a heat to the night's numbers and back, keeping about where it starts
function setAuto(i: number, auto: boolean) {
  const x = props.tiers[i]
  if (!!x.auto === auto) return
  x.auto = auto
  if (auto) { x.floor = x.floor || x.heat || 30; x.pct = x.pct || autoPct(props.tiers, i) }
  else x.heat = x.heat || props.cuts?.[i] || x.floor || 100
}
// a tier reaches further than the one before: only another distance may
// follow a distance (the server refuses 全国 after 全国, review bea0966 F30b-21)
const shut = (i: number, scope: HeatScope) => i > 0 && (rank(scope) < rank(props.tiers[i - 1].scope) || (scope !== 'km' && scope === props.tiers[i - 1].scope))
// no share is left for it under the one above
const noAuto = (i: number) => !props.tiers[i].auto && autoPct(props.tiers, i) < 1
const lastWorld = () => props.tiers[props.tiers.length - 1]?.scope === 'world'
</script>

<template>
  <div class="scroll">
    <table class="tbl tiers" :data-testid="tid + 's'">
      <thead><tr><th></th><th>{{ t('cy.ht.t_scope') }}</th><th>{{ t('cy.ht.t_start') }}</th><th>{{ t('cy.ht.t_people') }}</th><th>{{ t('cy.ht.t_gate') }}</th><th v-if="posts !== undefined">{{ t('cy.ht.t_posts') }}</th><th></th></tr></thead>
      <tbody>
        <tr v-for="(x, i) in tiers" :key="i" :data-testid="tid" :data-scope="x.scope">
          <td><span class="tag brand">{{ t('cy.ht.tier', { n: i + 1 }) }}</span></td>
          <td>
            <div class="cell">
              <select :value="x.scope" :data-testid="`${tid}-scope-${i}`" @change="setScope(i, ($event.target as HTMLSelectElement).value as HeatScope)">
                <option v-for="sc in SCOPES" :key="sc" :value="sc" :disabled="shut(i, sc)">{{ t('cy.ht.sc.' + sc) }}</option>
              </select>
              <template v-if="x.scope === 'km'">
                <input v-model.number="x.km" type="number" :class="{ blank: badTier(x, 'km') }" :min="TIER_RANGE.km[0]" :max="TIER_RANGE.km[1]" :data-testid="`${tid}-km-${i}`" /><span>{{ t('cy.ht.km') }}</span>
              </template>
            </div>
          </td>
          <td>
            <div class="cell">
              <select :value="x.auto ? 'auto' : 'fixed'" :data-testid="`${tid}-start-${i}`" @change="setAuto(i, ($event.target as HTMLSelectElement).value === 'auto')">
                <option value="auto" :disabled="noAuto(i)">{{ noAuto(i) ? t('cy.ht.st.auto_none') : t('cy.ht.st.auto') }}</option><option value="fixed">{{ t('cy.ht.st.fixed') }}</option>
              </select>
              <template v-if="x.auto">
                <span>{{ t('cy.ht.t_pct') }}</span><input v-model.number="x.pct" type="number" class="narrow" :class="{ blank: badTier(x, 'pct') }" :min="TIER_RANGE.pct[0]" :max="TIER_RANGE.pct[1]" :data-testid="`${tid}-pct-${i}`" /><span>%</span>
                <span>{{ t('cy.ht.t_floor') }}</span><input v-model.number="x.floor" type="number" :class="{ blank: badTier(x, 'floor') }" :min="TIER_RANGE.floor[0]" :max="TIER_RANGE.floor[1]" :data-testid="`${tid}-floor-${i}`" />
                <small v-if="cuts?.[i]" class="cut" :data-testid="`${tid}-cut-${i}`">{{ t('cy.ht.t_cut', { n: cuts[i] }) }}</small>
              </template>
              <input v-else v-model.number="x.heat" type="number" :class="{ blank: badTier(x, 'heat') }" :min="TIER_RANGE.heat[0]" :max="TIER_RANGE.heat[1]" :data-testid="`${tid}-heat-${i}`" />
            </div>
          </td>
          <td><div class="cell"><input v-model.number="x.people" type="number" class="narrow" :class="{ blank: badTier(x, 'people') }" :min="TIER_RANGE.people[0]" :max="TIER_RANGE.people[1]" :data-testid="`${tid}-people-${i}`" /><span>{{ t('cy.ht.persons') }}</span></div></td>
          <td><select v-model="x.gate" :data-testid="`${tid}-gate-${i}`"><option value="auto">{{ t('cy.ht.gate.auto') }}</option><option value="review">{{ t('cy.ht.gate.review') }}</option></select></td>
          <td v-if="posts !== undefined" class="muted">{{ posts ? t('cy.ht.n_posts', { n: posts[i] ?? 0 }) : t('cy.ht.try_first') }}</td>
          <td><button type="button" class="btn link" :title="t('cy.ht.drop_tier')" :data-testid="`${tid}-drop-${i}`" @click="tiers.splice(i, 1)">✕</button></td>
        </tr>
      </tbody>
    </table>
  </div>
  <div class="row wrap">
    <button type="button" class="btn link" :disabled="tiers.length >= HEAT_TIERS_MAX || lastWorld()" :data-testid="tid + '-add'" @click="add">{{ t('cy.ht.add_tier') }}</button>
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
input.narrow { width: 60px; }
select { width: auto; }
input.blank { border-color: #c0392b; outline: 1px solid #c0392b; }
.cell { display: flex; gap: 6px; align-items: center; }
.cut { color: #c0561b; font-size: 12px; }
</style>
