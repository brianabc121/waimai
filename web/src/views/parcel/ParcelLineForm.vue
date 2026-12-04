<script setup lang="ts">
// A line and its prices (docs/PARCEL_DESIGN.md §5.2, effect picture 08), in
// five blocks: the basics, the goods it takes, how it charges (first weight
// and extra, price per kg by tier, or by volume), surcharges, limits and
// insurance. Beside it a trial: boxes typed in are priced by the server
// (pricing.Freight) on the prices as they stand, and a tier where a little
// more weight costs less is pointed out. Money is typed in the store's
// units and kept in cents; weights in kg and kept in grams.
import { computed, ref } from 'vue'
import { post, put } from '../../api'
import { money, t } from '../../i18n'
import { currentRole } from '../../session'
import { GOODS, MODES, cbm, emptyPlan, goodsText, kg, lineName, parcelBase, parcelErr, type FreightTrial, type ParcelLine, type ParcelWarehouse } from '../../parcel'

const props = defineProps<{ line: ParcelLine | null; warehouses: ParcelWarehouse[] }>()
const emit = defineEmits<{ saved: [l: ParcelLine]; close: [] }>()
const cur = computed(() => currentRole()?.currency ?? 'PHP')
const m = (v: number) => money(v, cur.value)
// cents ⇄ the units typed
const toUnits = (c: number) => c ? String(c / 100) : ''
const toCents = (s: string | number) => Math.round(Number(s || 0) * 100)
const toKg = (g: number) => g ? String(g / 1000) : ''
const toG = (s: string | number) => Math.round(Number(s || 0) * 1000)

const l0 = props.line
const p0 = l0?.plan ?? emptyPlan()
const f = ref({
  name: l0?.name ?? '', name_en: l0?.name_en ?? '', warehouse_id: l0?.warehouse_id ?? props.warehouses[0]?.id ?? 0, mode: l0?.mode ?? 'air',
  days_min: l0?.days_min ?? 7, days_max: l0?.days_max ?? 10, depart_days: [...(l0?.depart_days ?? [])], cutoff_days: l0?.cutoff_days ?? 1, cutoff_time: l0?.cutoff_time ?? '18:00',
  tax_included: l0?.tax_included ?? true, customs: l0?.customs ?? '', needs_id: l0?.needs_id ?? false, goods: [...(l0?.goods ?? ['general'])],
  calc: p0.calc || 'first_extra', divisor: p0.divisor, step_g: p0.step_g || 500, min_kg: toKg(p0.min_g),
  first_kg: toKg(p0.first_g), first_price: toUnits(p0.first_price), extra_kg: toKg(p0.extra_g), extra_price: toUnits(p0.extra_price),
  tiers: p0.tiers.map(x => ({ upto: toKg(x.upto_g), per: toUnits(x.per_kg) })),
  cbm_price: toUnits(p0.cbm_price), min_cbm: p0.min_cc ? String(p0.min_cc / 1_000_000) : '',
  over_kg: toKg(p0.over_g), over_cm: p0.over_cm ? String(p0.over_cm) : '', over_fee: toUnits(p0.over_fee), max_kg: toKg(p0.max_g), max_cm: p0.max_cm ? String(p0.max_cm) : '',
  fixed_name: l0?.fixed_name ?? '', fixed_fee: toUnits(l0?.fixed_fee ?? 0), insure_pct: l0?.insure_bp ? String(l0.insure_bp / 100) : '', insure_min: toUnits(l0?.insure_min ?? 0),
  lost_times: l0?.lost_times ?? 3, active: l0?.active ?? true, sort: l0?.sort ?? 0,
})
if (f.value.calc === 'tiers' && !f.value.tiers.length) f.value.tiers = [{ upto: '', per: '' }]
const toggle = (list: (string | number)[], v: string | number) => { const i = list.indexOf(v); i < 0 ? list.push(v) : list.splice(i, 1) }
function plan() {
  const x = f.value
  return {
    calc: x.calc, divisor: Number(x.divisor) || 0, step_g: Number(x.step_g) || 0, min_g: toG(x.min_kg),
    first_g: x.calc === 'first_extra' ? toG(x.first_kg) : 0, first_price: x.calc === 'first_extra' ? toCents(x.first_price) : 0,
    extra_g: x.calc === 'first_extra' ? toG(x.extra_kg) : 0, extra_price: x.calc === 'first_extra' ? toCents(x.extra_price) : 0,
    tiers: x.calc === 'tiers' ? x.tiers.map(r => ({ upto_g: toG(r.upto), per_kg: toCents(r.per) })) : [],
    cbm_price: x.calc === 'volume' ? toCents(x.cbm_price) : 0, min_cc: x.calc === 'volume' ? Math.round(Number(x.min_cbm || 0) * 1_000_000) : 0,
    over_g: toG(x.over_kg), over_cm: Number(x.over_cm) || 0, over_fee: toCents(x.over_fee), max_g: toG(x.max_kg), max_cm: Number(x.max_cm) || 0,
  }
}
const error = ref(''), busy = ref(false)
async function save() {
  const x = f.value
  const body = {
    name: x.name.trim(), name_en: x.name_en.trim(), warehouse_id: x.warehouse_id, mode: x.mode, days_min: Number(x.days_min), days_max: Number(x.days_max),
    depart_days: [...x.depart_days].sort(), cutoff_days: Number(x.cutoff_days), cutoff_time: x.cutoff_time, tax_included: x.tax_included, customs: x.customs.trim(),
    needs_id: x.needs_id, goods: x.goods, plan: plan(), fixed_fee: toCents(x.fixed_fee), fixed_name: x.fixed_name.trim(),
    insure_bp: Math.round(Number(x.insure_pct || 0) * 100), insure_min: toCents(x.insure_min), lost_times: Number(x.lost_times), active: x.active, sort: Number(x.sort) || 0,
  }
  busy.value = true; error.value = ''
  try {
    const out = l0 ? await put<ParcelLine>(`${parcelBase()}/lines/${l0.id}`, body) : await post<ParcelLine>(`${parcelBase()}/lines`, body)
    emit('saved', out)
  } catch (e) { error.value = parcelErr(e) }
  busy.value = false
}

// ---- the trial ----
const tbox = ref([{ kg: '2', l: '40', w: '30', h: '20' }])
const trial = ref<FreightTrial | null>(null), trialErr = ref('')
async function runTrial() {
  trialErr.value = ''
  try {
    trial.value = await post<FreightTrial>(`${parcelBase()}/trial`, {
      plan: plan(), boxes: tbox.value.map(b => ({ weight_g: toG(b.kg), l: Math.ceil(Number(b.l)), w: Math.ceil(Number(b.w)), h: Math.ceil(Number(b.h)) })),
    })
  } catch (e) { trial.value = null; trialErr.value = (e as Error).message }
}
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <div class="sheet center lf" data-testid="line-form">
      <div class="sheet-head row between"><b>{{ l0 ? lineName(l0) : t('jy.s.l_new') }}</b>
        <span v-if="l0" class="muted small">{{ t('jy.s.version', { n: l0.version }) }}</span></div>
      <div class="sheet-body cols">
        <div>
          <h3>{{ t('jy.s.l_basic') }}</h3>
          <div class="g2">
            <label class="field"><span>{{ t('jy.s.l_name') }}</span><input v-model="f.name" maxlength="30" data-testid="lf-name" /></label>
            <label class="field"><span>{{ t('jy.s.l_name_en') }}</span><input v-model="f.name_en" maxlength="60" /></label>
            <label class="field"><span>{{ t('jy.s.l_from') }}</span><select v-model.number="f.warehouse_id"><option v-for="w in warehouses" :key="w.id" :value="w.id">{{ w.name }}</option></select></label>
            <label class="field"><span>{{ t('jy.s.l_mode') }}</span><select v-model="f.mode"><option v-for="x in MODES" :key="x" :value="x">{{ t('jy.m.' + x) }}</option></select></label>
            <label class="field"><span>{{ t('jy.s.l_days') }}</span><div class="row"><input v-model.number="f.days_min" type="number" min="1" max="120" /><i>–</i><input v-model.number="f.days_max" type="number" min="1" max="180" /></div></label>
            <label class="field"><span>{{ t('jy.s.l_cutoff') }}</span><div class="row"><input v-model.number="f.cutoff_days" type="number" min="0" max="7" /><input v-model="f.cutoff_time" type="time" /></div></label>
          </div>
          <div class="field"><span class="lbl">{{ t('jy.s.l_depart') }}</span><div class="chips">
            <button v-for="d in [1, 2, 3, 4, 5, 6, 0]" :key="d" type="button" class="opt" :class="{ on: f.depart_days.includes(d) }" @click="toggle(f.depart_days, d)">{{ t('jy.wd.' + d) }}</button></div></div>
          <label class="field"><span>{{ t('jy.s.l_customs') }}</span><input v-model="f.customs" maxlength="100" data-testid="lf-customs" /></label>
          <div class="row wrap"><label class="check"><input v-model="f.tax_included" type="checkbox" />{{ t('jy.tax_in') }}</label>
            <label class="check"><input v-model="f.needs_id" type="checkbox" />{{ t('jy.needs_id') }}</label>
            <label class="check"><input v-model="f.active" type="checkbox" />{{ t('jy.s.active') }}</label></div>
          <h3>{{ t('jy.s.l_goods') }}</h3>
          <div class="chips"><button v-for="g in GOODS" :key="g" type="button" class="opt" :class="{ on: f.goods.includes(g) }" @click="toggle(f.goods, g)">{{ goodsText(g) }}</button></div>

          <h3>{{ t('jy.s.l_calc') }}</h3>
          <div class="chips"><button v-for="c in ['first_extra', 'tiers', 'volume'] as const" :key="c" type="button" class="opt radio" :class="{ on: f.calc === c }" :data-calc="c"
            @click="f.calc = c; if (c === 'tiers' && !f.tiers.length) f.tiers.push({ upto: '', per: '' })">{{ t('jy.s.c.' + c) }}</button></div>
          <div v-if="f.calc === 'first_extra'" class="g2">
            <label class="field"><span>{{ t('jy.s.first_g') }} (kg)</span><input v-model="f.first_kg" type="number" min="0" step="0.1" data-testid="lf-first-kg" /></label>
            <label class="field"><span>{{ t('jy.s.first_price') }}</span><input v-model="f.first_price" type="number" min="0" step="0.01" data-testid="lf-first-price" /></label>
            <label class="field"><span>{{ t('jy.s.extra_g') }} (kg)</span><input v-model="f.extra_kg" type="number" min="0" step="0.1" data-testid="lf-extra-kg" /></label>
            <label class="field"><span>{{ t('jy.s.extra_price') }}</span><input v-model="f.extra_price" type="number" min="0" step="0.01" data-testid="lf-extra-price" /></label>
          </div>
          <div v-else-if="f.calc === 'tiers'">
            <div v-for="(r, i) in f.tiers" :key="i" class="row tier">
              <input v-model="r.upto" type="number" min="0" step="0.1" :placeholder="t('jy.s.tier_upto')" />
              <input v-model="r.per" type="number" min="0" step="0.01" :placeholder="t('jy.s.tier_price')" />
              <button type="button" class="btn link" :aria-label="t('delete')" @click="f.tiers.splice(i, 1)">×</button></div>
            <button type="button" class="btn small" @click="f.tiers.push({ upto: '', per: '' })">+ {{ t('jy.s.add_tier') }}</button>
          </div>
          <div v-else class="g2">
            <label class="field"><span>{{ t('jy.s.cbm_price') }}</span><input v-model="f.cbm_price" type="number" min="0" step="0.01" /></label>
            <label class="field"><span>{{ t('jy.s.min_cbm') }}</span><input v-model="f.min_cbm" type="number" min="0" step="0.01" /></label>
          </div>
          <div v-if="f.calc !== 'volume'" class="g2">
            <label class="field"><span>{{ t('jy.s.divisor') }}</span><select v-model.number="f.divisor"><option :value="0">{{ t('jy.s.no_divisor') }}</option>
              <option v-for="d in [5000, 6000, 7000, 8000]" :key="d" :value="d">{{ d }}</option></select></label>
            <label class="field"><span>{{ t('jy.s.step') }}</span><select v-model.number="f.step_g"><option v-for="s in [100, 500, 1000]" :key="s" :value="s">{{ kg(s) }}</option></select></label>
            <label class="field"><span>{{ t('jy.s.min_kg_charge') }}</span><input v-model="f.min_kg" type="number" min="0" step="0.1" /></label>
          </div>

          <h3>{{ t('jy.s.l_extra') }}</h3>
          <div class="g3">
            <label class="field"><span>{{ t('jy.s.over_kg') }}</span><input v-model="f.over_kg" type="number" min="0" step="0.1" /></label>
            <label class="field"><span>{{ t('jy.s.over_cm') }}</span><input v-model="f.over_cm" type="number" min="0" /></label>
            <label class="field"><span>{{ t('jy.s.over_fee') }}</span><input v-model="f.over_fee" type="number" min="0" step="0.01" /></label>
            <label class="field"><span>{{ t('jy.s.fixed_name') }}</span><input v-model="f.fixed_name" maxlength="30" /></label>
            <label class="field"><span>{{ t('jy.s.fixed_fee') }}</span><input v-model="f.fixed_fee" type="number" min="0" step="0.01" /></label>
          </div>
          <h3>{{ t('jy.s.l_limits') }}</h3>
          <div class="g3">
            <label class="field"><span>{{ t('jy.s.max_kg') }}</span><input v-model="f.max_kg" type="number" min="0" step="0.1" /></label>
            <label class="field"><span>{{ t('jy.s.max_cm') }}</span><input v-model="f.max_cm" type="number" min="0" /></label>
            <label class="field"><span>{{ t('jy.s.insure_pct') }}</span><input v-model="f.insure_pct" type="number" min="0" max="30" step="0.1" /></label>
            <label class="field"><span>{{ t('jy.s.insure_min') }}</span><input v-model="f.insure_min" type="number" min="0" step="0.01" /></label>
            <label class="field"><span>{{ t('jy.s.lost_times') }}</span><input v-model.number="f.lost_times" type="number" min="0" max="20" /></label>
            <label class="field"><span>{{ t('jy.s.sort') }}</span><input v-model.number="f.sort" type="number" /></label>
          </div>
        </div>

        <aside class="trial" data-testid="line-trial">
          <h3>{{ t('jy.s.trial') }}</h3>
          <p class="muted small">{{ t('jy.s.trial_hint') }}</p>
          <div v-for="(b, i) in tbox" :key="i" class="tb"><input v-model="b.kg" type="number" min="0" step="0.1" placeholder="kg" />
            <input v-model="b.l" type="number" placeholder="L" /><input v-model="b.w" type="number" placeholder="W" /><input v-model="b.h" type="number" placeholder="H" />
            <button v-if="tbox.length > 1" type="button" class="btn link" @click="tbox.splice(i, 1)">×</button></div>
          <div class="row"><button type="button" class="btn small" @click="tbox.push({ kg: '', l: '', w: '', h: '' })">+ {{ t('jy.o.add_box') }}</button>
            <button type="button" class="btn small primary" data-testid="trial-run" @click="runTrial">{{ t('jy.s.trial_run') }}</button></div>
          <div v-if="trialErr" class="banner bad">{{ trialErr }}</div>
          <template v-if="trial">
            <div class="out" data-testid="trial-out">{{ t('jy.s.trial_out', { w: f.calc === 'volume' ? cbm(trial.cc) : kg(trial.charge_g), f: m(trial.freight) }) }}</div>
            <div v-for="(b, i) in trial.boxes" :key="i" class="small muted">{{ t('jy.o.box_n', { n: i + 1 }) }}: {{ t('jy.volume_g') }} {{ kg(b.volume_g) }} · {{ t('jy.charge_g') }} {{ kg(b.charge_g) }}
              <b v-if="b.over">· {{ t('jy.over') }}</b><b v-if="b.too_big" class="bad-t"> · {{ t('jy.too_big') }}</b></div>
            <div v-if="trial.over_boxes" class="small">{{ t('jy.s.trial_over', { n: trial.over_boxes, fee: m(trial.surcharge) }) }}</div>
            <div v-for="d in trial.dips" :key="d" class="banner warn small" data-testid="trial-dip">{{ t('jy.s.dips', { kg: kg(d) }) }}</div>
          </template>
        </aside>
      </div>
      <div v-if="error" class="banner bad" style="margin: 0 16px" data-testid="lf-error">{{ error }}</div>
      <div class="sheet-foot row"><button class="btn" @click="emit('close')">{{ t('jy.s.cancel') }}</button><span class="grow"></span>
        <button class="btn primary" :disabled="busy" data-testid="lf-save" @click="save">{{ t('jy.s.save') }}</button></div>
    </div>
  </div>
</template>

<style scoped>
.lf { max-width: 1000px; width: calc(100% - 28px); max-height: 92vh; }
.cols { display: grid; grid-template-columns: minmax(0, 1.6fr) minmax(0, 1fr); gap: 18px; }
h3 { font-size: 15px; margin: 14px 0 6px; }
.g2 { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 0 10px; }
.g3 { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 0 10px; }
.field .lbl { display: block; font-size: 13px; color: var(--muted); margin-bottom: 4px; }
.chips { display: flex; flex-wrap: wrap; gap: 6px; margin-bottom: 8px; }
.opt { border: 1px solid var(--line); background: #fff; border-radius: 999px; padding: 5px 12px; font: inherit; font-size: 13.5px; cursor: pointer; }
.opt.on { border-color: var(--brand); background: var(--pink); color: var(--brand); font-weight: 700; }
.tier { margin-bottom: 6px; }
.trial { background: #fffaf3; border: 1px solid var(--line); border-radius: 10px; padding: 10px 12px; align-self: start; display: grid; gap: 8px; position: sticky; top: 0; }
.tb { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)) 24px; gap: 4px; }
.out { font-size: 16px; font-weight: 700; }
.bad-t { color: #b42318; }
@media (max-width: 860px) { .cols, .g3 { grid-template-columns: 1fr; } }
</style>
