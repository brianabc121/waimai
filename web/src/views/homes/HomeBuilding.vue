<script setup lang="ts">
// A building's page, /homes/b/<8 位码> (docs/HOMES_DESIGN.md FY75–FY77,
// §23.8): a condominium or an office tower, a public place: its name (and
// the other one it goes by), where, how many homes are to rent and to sell
// in it, what each kind asks (asking prices, not what was paid; the middle
// from three on), its homes, and the buildings around. One merged into
// another goes to that one's page.
import { computed, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { customer, loadCustomer, loginRoute } from '../../customer'
import { t } from '../../i18n'
import { onBack } from '../../kept'
import { mapsKey } from '../../maps'
import { wide } from '../../wide'
import { favHouse, homesError, homesFresh, houseMadeSince, type HouseCard, type HouseDeal } from '../../homes'
import { houseBuilding, houseBuildingMore, kmText, mapError, rangeKind, rangeMonthly, rangeText, type HouseBuildingPage } from '../../homesMap'
import MapCanvas from '../MapCanvas.vue'
import PlazaPage from '../plaza/PlazaPage.vue'
import HomeCard from './HomeCard.vue'

const props = defineProps<{ code: string }>()
const router = useRouter()
const b = ref<HouseBuildingPage | null>(null)
const error = ref(''), note = ref(''), key = ref('')
const tab = ref<HouseDeal>('rent')

async function load() {
  error.value = ''
  try {
    const r = await houseBuilding(props.code)
    if (r.moved) { void router.replace(`/homes/b/${r.moved}`); return }
    b.value = r
    tab.value = r.rent ? 'rent' : r.sale ? 'sale' : r.biz ? 'biz' : 'rent'
  } catch (e) { error.value = mapError(e) }
}
onMounted(() => { void load(); void mapsKey().then(k => { key.value = k }) })
watch(() => props.code, () => { b.value = null; void load() })
// kept while one of its homes is looked at (App.vue): its tab stays, the hearts given there show
onBack(() => { if (b.value) b.value.homes = homesFresh(b.value.homes) }, () => void load(), houseMadeSince)

const tabs = computed(() => b.value ? (['rent', 'sale', 'biz'] as HouseDeal[]).filter(d => b.value![d] > 0 || b.value!.homes.some(h => h.deal === d)) : [])
const homes = computed(() => b.value?.homes.filter(h => h.deal === tab.value) ?? [])
// more of the tab's (each is read a page at a time)
const busy = ref(false)
async function moreHomes() {
  const x = b.value, d = tab.value
  if (!x || busy.value) return
  busy.value = true
  try {
    const r = await houseBuildingMore(x.code, d, x.homes.filter(h => h.deal === d).length)
    x.homes.push(...r.homes.filter(h => !x.homes.some(y => y.code === h.code)))
    if (!r.more) x.more = x.more.filter(k => k !== d)
  } catch (e) { note.value = homesError(e) }
  busy.value = false
}
const ranges = computed(() => b.value?.ranges ?? [])
const cur = computed(() => b.value?.currency ?? b.value?.homes[0]?.currency ?? '')
async function fav(h: HouseCard, on: boolean) {
  if (!customer.verified && !(await loadCustomer())) { void router.push(loginRoute('/homes/' + h.code)); return }
  h.fav = on
  try { await favHouse(h.code, on) } catch (e) { h.fav = !on; note.value = homesError(e) }
}
</script>

<template>
  <PlazaPage channel="homes" :title="b?.name ?? t('fy.b.title')" back="/homes" backed>
    <div v-if="error" class="banner bad" data-testid="building-error">{{ error }}</div>
    <div v-else-if="!b" class="muted">{{ t('loading') }}</div>
    <article v-else class="hb" :class="{ pc: wide }" data-testid="building-page" :data-code="b.code">
      <section class="card hb-head">
        <h1 data-testid="building-name">🏢 {{ b.name }}</h1>
        <p v-if="b.alias" class="alias" data-testid="building-alias">{{ b.alias }}</p>
        <p v-if="b.area || b.city" class="muted">📍 {{ [b.area, b.city].filter(Boolean).join(' · ') }}</p>
        <p class="counts">
          <span data-testid="building-rent">{{ t('fy.b.rent', { n: b.rent }) }}</span>
          <span data-testid="building-sale">{{ t('fy.b.sale', { n: b.sale }) }}</span>
          <span v-if="b.biz">{{ t('fy.b.biz', { n: b.biz }) }}</span>
        </p>
      </section>
      <div class="hb-cols">
        <div class="hb-main">
          <section class="card" data-testid="building-ranges">
            <h3>{{ t('fy.b.ranges') }}</h3>
            <p v-if="!ranges.length" class="muted small">{{ t('fy.b.ranges_none') }}</p>
            <table v-else class="rg">
              <tr v-for="(g, i) in ranges" :key="i" data-testid="building-range" :data-deal="g.deal" :data-beds="g.beds" :data-n="g.n">
                <th>{{ rangeKind(g) }}<small>{{ t('fy.map.n', { n: g.n }) }}</small></th>
                <td>{{ rangeText(g.min, g.max, cur) }}<template v-if="rangeMonthly(g)">{{ t('fy.map.month') }}</template>
                  <small v-if="g.median">{{ t('fy.b.median', { p: rangeText(g.median, g.median, cur) }) }}</small></td>
              </tr>
            </table>
            <small class="muted">{{ t('fy.b.ask_note') }}</small>
          </section>
          <section class="hb-homes">
            <h3>{{ t('fy.b.homes') }}</h3>
            <div v-if="tabs.length > 1" class="hb-tabs" role="tablist">
              <button v-for="d in tabs" :key="d" type="button" role="tab" :aria-selected="tab === d" :class="{ on: tab === d }" :data-tab="d" data-testid="building-tab" @click="tab = d">{{ t('fy.tab.' + d) }}</button>
            </div>
            <div v-if="!homes.length" class="card empty" data-testid="building-none">{{ t('fy.b.none') }}</div>
            <div class="hb-list" data-testid="building-homes">
              <HomeCard v-for="h in homes" :key="h.code" :h="h" :wide="wide" @fav="on => fav(h, on)" />
            </div>
            <button v-if="b.more.includes(tab)" type="button" class="btn block" :disabled="busy" data-testid="building-more" @click="moreHomes">{{ t('fy.more') }}</button>
          </section>
        </div>
        <aside class="hb-side">
          <div v-if="key" class="card hb-map">
            <MapCanvas :maps-key="key" :initial="{ center: [b.lat, b.lng], zoom: 15 }" class="hb-canvas" data-testid="building-map">
              <template #default="{ px }">
                <g :transform="`translate(${px([b.lat, b.lng]).x} ${px([b.lat, b.lng]).y})`">
                  <path d="M0 0C-4 -11 -15 -16 -15 -28A15 15 0 1 1 15 -28C15 -16 4 -11 0 0Z" fill="#c0392b" stroke="#fff" stroke-width="2" />
                  <text y="-22" text-anchor="middle" font-size="14">🏢</text>
                </g>
              </template>
            </MapCanvas>
          </div>
          <p class="small muted hb-point">{{ t('fy.b.point') }}</p>
          <section v-if="b.near.length" class="card" data-testid="building-near">
            <h3>{{ t('fy.b.near') }}</h3>
            <router-link v-for="n in b.near" :key="n.code" :to="`/homes/b/${n.code}`" class="near" data-testid="building-near-one" :data-code="n.code">
              <b>{{ n.name }}</b><small>{{ t('fy.b.near_line', { km: kmText(n.km), n: n.n }) }}</small></router-link>
          </section>
        </aside>
      </div>
    </article>
    <div v-if="note" class="banner" @click="note = ''">{{ note }}</div>
  </PlazaPage>
</template>

<style scoped>
.hb { display: grid; gap: 14px; }
.hb-head h1 { margin: 0; font-size: 20px; }
.hb-head p { margin: 4px 0 0; }
.alias { color: #6f5a4b; }
.counts { display: flex; flex-wrap: wrap; gap: 8px; }
.counts span { background: #fbeee9; color: var(--red); border-radius: 999px; padding: 3px 12px; font-size: 13.5px; font-weight: 600; }
.hb-cols { display: grid; gap: 14px; }
.pc .hb-cols { grid-template-columns: minmax(0, 1fr) 340px; align-items: start; }
.hb-main { display: grid; gap: 14px; min-width: 0; }
.hb-side { display: grid; gap: 10px; }
.pc .hb-side { position: sticky; top: 12px; }
h3 { margin: 0 0 8px; font-size: 16px; }
.rg { width: 100%; border-collapse: collapse; margin-bottom: 6px; }
.rg th, .rg td { text-align: start; padding: 7px 4px; border-bottom: 1px solid #f0e4d2; font-size: 14px; vertical-align: top; }
.rg th { font-weight: 600; white-space: nowrap; }
.rg small { display: block; font-size: 12px; color: var(--muted); font-weight: 400; }
.hb-tabs { display: flex; gap: 8px; margin-bottom: 10px; }
.hb-tabs button { border: 1px solid #e3d2bb; background: #fff; border-radius: 999px; min-height: 0; padding: 4px 14px; font: inherit; font-size: 14px; cursor: pointer; }
.hb-tabs button.on { border-color: var(--red); background: #fbeee9; color: var(--red); font-weight: 700; }
.hb-list { display: grid; gap: 14px; }
.empty { text-align: center; color: var(--muted); padding: 24px 12px; }
.hb-map { padding: 0; overflow: hidden; height: 220px; position: relative; }
.hb-canvas { position: absolute; inset: 0; }
.hb-point { margin: 0; }
.near { display: flex; justify-content: space-between; gap: 8px; padding: 8px 0; border-bottom: 1px solid #f0e4d2; text-decoration: none; color: var(--ink); }
.near:last-child { border-bottom: 0; }
.near small { color: var(--muted); white-space: nowrap; }
</style>
