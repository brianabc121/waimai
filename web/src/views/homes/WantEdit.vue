<script setup lang="ts">
// Writing a 求租求购 and changing it, /homes/wanted/new and
// /homes/wanted/<码>/edit (docs/HOMES_DESIGN.md FY41): to rent or to buy,
// what kind (may be left), one to three areas or buildings, up to how much,
// and what else matters (bedrooms, when, how long, people, pets, furniture;
// for one to buy, a foreigner's name and how one pays), a line, and whether
// agents may answer. No numbers or links; one to rent and one to buy at a
// time, 30 days. The city is the one the channel is read in.
import { computed, onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { customer, loadCustomer, loginRoute } from '../../customer'
import { locale, t } from '../../i18n'
import { channelCity } from '../../plaza'
import { HOUSE_FURNISH } from '../../homes'
import { WANT_KINDS, createWant, editWant, houseWant, moreError, type HouseWantIn, type WantDeal } from '../../homesMore'
import { ApiError } from '../../api'
import PlazaPage from '../plaza/PlazaPage.vue'
import MeetupGate from '../meetups/MeetupGate.vue'

const props = defineProps<{ code?: string }>()
const router = useRouter()
const { city, init: initCity } = channelCity()
const f = reactive({
  deal: 'rent' as WantDeal, kinds: [] as string[], places: [''], budget: '', beds: '', move_in: '', months: '', people: '', pets: false,
  furnish: '', foreign_name: false, pay: '', note: '', agents_ok: true,
})
const plaza = ref(0), currency = ref(''), ready = ref(false), error = ref(''), busy = ref(false), past = ref(false)
const today = () => { const d = new Date(); return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}` }
// the community's first words (age, rules, a name) once, asked when it is
// first written; then it is sent again
const gate = ref(0)
async function begin() {
  error.value = ''
  if (!customer.verified && !(await loadCustomer())) { void router.replace(loginRoute(props.code ? `/homes/wanted/${props.code}/edit` : '/homes/wanted/new')); return }
  const c = await initCity()
  plaza.value = c?.id ?? 0
  if (props.code) {
    try {
      const w = await houseWant(props.code)
      // the day one meant to move in has gone by: it is asked again, not sent back as it was
      past.value = !!w.move_in && w.move_in.slice(0, 10) < today()
      Object.assign(f, {
        deal: w.deal, kinds: [...w.kinds], places: w.places.length ? [...w.places] : [''], budget: String(w.budget / 100),
        beds: w.beds != null ? String(w.beds) : '', move_in: w.move_in && !past.value ? w.move_in.slice(0, 10) : '', months: w.months ? String(w.months) : '',
        people: w.people ? String(w.people) : '', pets: w.pets === 'yes', furnish: w.furnish ?? '', foreign_name: !!w.foreign_name, pay: w.pay ?? '',
        note: w.note ?? '', agents_ok: w.agents_ok,
      })
      currency.value = w.currency
      if (w.plaza_id) plaza.value = w.plaza_id
    } catch (e) { error.value = moreError(e); return } // not read: no form, which would be saved over it empty
  }
  ready.value = true
}
onMounted(begin)
const toggleKind = (k: string) => { f.kinds = f.kinds.includes(k) ? f.kinds.filter(x => x !== k) : [...f.kinds, k] }
const setDeal = (d: WantDeal) => { if (f.deal !== d) { f.deal = d; f.kinds = [] } }
const places = computed(() => f.places.map(p => p.trim()).filter(Boolean))
const ok = computed(() => plaza.value > 0 && places.value.length > 0 && Number(f.budget) > 0)
// a number input's model is a number once typed in (Vue), a string before
const num = (s: string | number) => String(s).trim() === '' ? null : Math.round(Number(s))
async function save() {
  if (!ok.value || busy.value) return
  busy.value = true; error.value = ''
  const rent = f.deal === 'rent'
  const w: HouseWantIn = {
    deal: f.deal, kinds: f.kinds, places: places.value, plaza_id: plaza.value, budget: Math.round(Number(f.budget) * 100), beds: num(f.beds),
    move_in: f.move_in, months: rent ? num(f.months) : null, people: rent ? num(f.people) : null, pets: rent ? (f.pets ? 'yes' : '') : '',
    furnish: rent ? f.furnish : '', foreign_name: rent ? null : f.foreign_name, pay: rent ? '' : f.pay, note: f.note.trim(), lang: locale.value, agents_ok: f.agents_ok,
  }
  try {
    const r = props.code ? await editWant(props.code, w) : await createWant(w)
    void router.replace(`/homes/wanted/${r.code}`)
  } catch (e) {
    const need = e instanceof ApiError && e.code === 'COMMUNITY_GATE' ? (e.details?.need ?? []) as string[] : []
    if (need.some(n => ['age', 'rules', 'name'].includes(n))) gate.value = Number(e instanceof ApiError ? e.details?.age_min : 0) || 16
    else error.value = moreError(e)
  } finally { busy.value = false }
}
function joined() { gate.value = 0; void save() }
</script>

<template>
  <PlazaPage channel="homes" :title="t(code ? 'fy.wf.h_edit' : 'fy.wf.h_new')" :back="code ? `/homes/wanted/${code}` : '/homes/wanted'" narrow :open="false">
    <div v-if="!ready && error" class="banner bad" data-testid="wf-failed">{{ error }} <button type="button" class="btn small" data-testid="wf-retry" @click="begin">{{ t('retry') }}</button></div>
    <div v-else-if="!ready" class="muted">{{ t('loading') }}</div>
    <div v-else-if="gate" class="card"><MeetupGate :age-min="gate" @done="joined" /></div>
    <form v-else class="card wf" data-testid="want-form" @submit.prevent="save">
      <p v-if="!plaza" class="banner bad small">{{ t('fy.wf.no_city') }}</p>
      <p v-else-if="city && !code" class="small muted">{{ t('fy.wf.city') }}：{{ city.name }}</p>
      <section><h4>{{ t('fy.wf.deal') }}</h4>
        <div class="seg"><button v-for="d in (['rent', 'sale'] as const)" :key="d" type="button" :class="{ on: f.deal === d }" :data-deal="d" data-testid="wf-deal" @click="setDeal(d)">{{ t('fy.w.' + d) }}</button></div></section>
      <section><h4>{{ t('fy.wf.kinds') }}</h4>
        <div class="chips"><button v-for="k in WANT_KINDS[f.deal]" :key="k" type="button" :class="{ on: f.kinds.includes(k) }" :data-kind="k" data-testid="wf-kind" @click="toggleKind(k)">{{ t('fy.kind.' + k) }}</button></div></section>
      <section><h4>{{ t('fy.wf.places') }}</h4>
        <input v-for="(_, i) in f.places" :key="i" v-model="f.places[i]" maxlength="40" :placeholder="t('fy.wf.place_ph')" data-testid="wf-place" />
        <button v-if="f.places.length < 3" type="button" class="btn link small add" data-testid="wf-place-add" @click="f.places.push('')">＋ {{ t('fy.wf.add_place') }}</button></section>
      <section><h4>{{ t(f.deal === 'rent' ? 'fy.wf.budget_rent' : 'fy.wf.budget_sale') }}<small v-if="currency"> {{ currency }}</small></h4>
        <input v-model="f.budget" type="number" min="0" inputmode="decimal" required data-testid="wf-budget" /></section>
      <div class="two">
        <label><span>{{ t('fy.wf.beds') }}</span><input v-model="f.beds" type="number" min="0" max="20" data-testid="wf-beds" /></label>
        <label><span>{{ t('fy.wf.move') }}</span><input v-model="f.move_in" type="date" data-testid="wf-move" /></label>
      </div>
      <small v-if="past && !f.move_in" class="muted" data-testid="wf-move-past">{{ t('fy.wf.move_past') }}</small>
      <template v-if="f.deal === 'rent'">
        <div class="two">
          <label><span>{{ t('fy.wf.months') }}</span><input v-model="f.months" type="number" min="1" max="120" data-testid="wf-months" /></label>
          <label><span>{{ t('fy.wf.people') }}</span><input v-model="f.people" type="number" min="1" max="20" data-testid="wf-people" /></label>
        </div>
        <section><h4>{{ t('fy.wf.furnish') }}</h4>
          <div class="chips"><button v-for="x in ['', ...HOUSE_FURNISH]" :key="x" type="button" :class="{ on: f.furnish === x }" @click="f.furnish = x">{{ x ? t('fy.furnish.' + x) : t('fy.wf.furnish_any') }}</button></div></section>
        <label class="tg"><span>{{ t('fy.wf.pets') }}</span><input v-model="f.pets" type="checkbox" data-testid="wf-pets" /></label>
      </template>
      <template v-else>
        <section><h4>{{ t('fy.wf.pay') }}</h4>
          <div class="chips"><button v-for="x in ['', 'cash', 'loan']" :key="x" type="button" :class="{ on: f.pay === x }" @click="f.pay = x">{{ t('fy.wf.pay.' + (x || 'any')) }}</button></div></section>
        <label class="tg"><span>{{ t('fy.wf.foreign') }}</span><input v-model="f.foreign_name" type="checkbox" /></label>
      </template>
      <section><h4>{{ t('fy.wf.note') }}</h4>
        <textarea v-model="f.note" rows="2" maxlength="100" :placeholder="t('fy.wf.note_ph')" data-testid="wf-note"></textarea></section>
      <label class="tg"><span>{{ t('fy.wf.agents') }}</span><input v-model="f.agents_ok" type="checkbox" data-testid="wf-agents" /></label>
      <p class="small muted">{{ t('fy.wf.rules') }}</p>
      <div v-if="error" class="banner bad small" data-testid="wf-error">{{ error }}</div>
      <button class="btn primary block" :disabled="!ok || busy" data-testid="wf-save">{{ t('fy.wf.save') }}</button>
    </form>
  </PlazaPage>
</template>

<style scoped>
.wf { display: grid; gap: 14px; }
.wf section { display: grid; gap: 8px; }
.wf h4 { margin: 0; font-size: 14px; }
.wf h4 small { color: var(--muted); font-weight: 400; }
.wf input:not([type=checkbox]), .wf textarea { font: inherit; font-size: 14px; border: 1px solid var(--line); border-radius: 8px; padding: 8px 10px; width: 100%; box-sizing: border-box; }
.wf textarea { resize: none; }
.add { justify-self: start; color: var(--red); }
.two { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; }
.two label { display: grid; gap: 4px; font-size: 13px; color: var(--muted); }
.seg { display: grid; grid-auto-flow: column; grid-auto-columns: 1fr; border: 1px solid #e3d2bb; border-radius: 10px; overflow: hidden; }
.seg button { border: 0; border-inline-end: 1px solid #e3d2bb; background: #fff; min-height: 0; padding: 8px 4px; font: inherit; font-size: 14px; cursor: pointer; }
.seg button:last-child { border-inline-end: 0; }
.seg button.on { background: #fbeee9; color: var(--red); font-weight: 700; }
.chips { display: flex; flex-wrap: wrap; gap: 8px; }
.chips button { border: 1px solid #e3d2bb; background: #fff; border-radius: 999px; min-height: 0; padding: 5px 14px; font: inherit; font-size: 14px; cursor: pointer; }
.chips button.on { border-color: var(--red); background: #fbeee9; color: var(--red); }
.tg { display: flex; align-items: center; justify-content: space-between; gap: 10px; font-size: 14px; padding: 2px 0; }
.tg input { width: 20px; height: 20px; accent-color: var(--red); }
</style>
