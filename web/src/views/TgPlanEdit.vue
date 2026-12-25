<script setup lang="ts">
// 竞价推广 → 推广计划 (docs/MALL_ADS_DESIGN.md §10, mockup 04): a delivery
// brand's campaign. Where it shows (stores nearby for now; search and
// in-store services come in the third batch), the most it pays for a click
// beside the floor, a day's budget, the hours, and on the right what the
// customer sees, the quality's parts and how a click's price comes about.
// Only the owner starts and changes it (TG14); anyone who reads the page
// may turn it off. The server decides the floor, the least budget and
// every price: the page sends what the owner typed.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { ApiError, get, post, put } from '../api'
import { exactMinor } from '../amountText'
import { money, t } from '../i18n'
import { latest } from '../retry'
import { isOwner, session } from '../session'
import { type TgPlanInput, type TgPlansPage, hundredths, tgError } from '../tg'
import '../tgAd' // the customer's words for the preview (tg.ad.*)
import { clock, dayOf } from './staff/time'

const props = defineProps<{ brand?: number }>()
const emit = defineEmits<{ (e: 'go', tab: string, brand?: number): void }>()
const base = `/merchant/branches/${session.branchId!}/tg`
const page = ref<TgPlansPage | null>(null)
const error = ref(''), notice = ref(''), busy = ref(false)
const reads = latest()
async function load() {
  const fresh = reads.next()
  error.value = ''
  try {
    const p = await get<TgPlansPage>(`${base}/plans`)
    if (fresh()) { page.value = p; pick() }
  } catch (e) { if (fresh()) error.value = (e as Error).message }
}
onMounted(load)

const cur = computed(() => page.value?.currency ?? '')
const m = (v: number) => money(v, cur.value)
const owner = computed(() => isOwner())
const brandID = ref(0)
const brand = computed(() => page.value?.brands.find(b => b.brand_id === brandID.value) ?? null)
const plan = computed(() => brand.value?.plan ?? null)
const floor = computed(() => page.value?.floor ?? null)
const f = reactive({ bid: '', budget: '', active: true, own: false, spans: [] as { from: string; to: string }[], error: '' })
// the brand asked for, else the first with a campaign, else the first that may have one
function pick() {
  const bs = page.value?.brands ?? []
  const b = bs.find(x => x.brand_id === (props.brand ?? brandID.value)) ?? bs.find(x => x.plan && !x.chain) ?? bs.find(x => !x.chain) ?? bs[0]
  brandID.value = b?.brand_id ?? 0
  fill()
}
function fill() {
  const p = plan.value, fl = floor.value
  const major = (v: number) => (v / 100).toFixed(2)
  Object.assign(f, {
    bid: p ? major(p.nearby_bid) : fl ? major(fl.floor) : '',
    budget: p ? major(p.daily_budget) : fl ? major(fl.min_daily) : '',
    active: p ? p.active : true, own: !!p?.hours.length,
    spans: p?.hours.length ? p.hours.map(h => ({ from: h[0], to: h[1] })) : [{ from: '11:00', to: '14:00' }],
    error: '',
  })
}
watch(() => props.brand, b => { if (b && page.value) { brandID.value = b; fill() } })
function choose(id: number) { brandID.value = id; notice.value = ''; fill(); emit('go', 'plan', id) }

const clockRe = /^([01]\d|2[0-3]):[0-5]\d$/
async function save() {
  const b = brand.value
  if (!b || busy.value) return
  f.error = ''; notice.value = ''
  const bid = exactMinor(f.bid), budget = exactMinor(f.budget)
  if (!bid || !budget || bid > budget) { f.error = t('tg.pl.e_money'); return }
  const hours = f.own ? f.spans.map(s => [s.from, s.to]) : []
  if (hours.some(h => !clockRe.test(h[0]) || !clockRe.test(h[1]) || h[0] >= h[1])) { f.error = t('tg.pl.e_hours'); return }
  if (!confirm(t('tg.pl.confirm', { b: m(budget), v: m(bid) }))) return
  const body: TgPlanInput = { active: f.active, daily_budget: budget, nearby_bid: bid, hours }
  busy.value = true
  try {
    page.value = await put<TgPlansPage>(`${base}/plans/${b.brand_id}`, body)
    fill(); notice.value = t('tg.pl.saved')
  } catch (e) {
    const d = e instanceof ApiError ? e.details : undefined
    f.error = tgError(e, () => m(Number(d?.floor ?? d?.least ?? 0)))
  } finally { busy.value = false }
}
async function stop() {
  const b = brand.value
  if (!b || busy.value || !confirm(t('tg.o.stop_ask', { b: b.brand_name }))) return
  busy.value = true; error.value = ''
  try { page.value = await post<TgPlansPage>(`${base}/plans/${b.brand_id}/stop`); fill() } catch (e) { error.value = tgError(e); await load() } finally { busy.value = false }
}
const last = computed(() => plan.value ? `${dayOf(plan.value.updated_at, page.value!.timezone)} ${clock(plan.value.updated_at, page.value!.timezone)}` : '')
const stateText = computed(() => !plan.value ? t('tg.s.none') : !plan.value.active ? t('tg.s.off') : plan.value.paused ? t('tg.s.paused') : t('tg.s.on'))
</script>

<template>
  <div class="cols" data-testid="tg-plan">
    <div class="stack">
      <div v-if="error" class="banner bad">{{ error }}</div>
      <div v-if="page && !floor" class="banner warn" data-testid="tg-plan-not-here">{{ t('tg.n.not_here') }}</div>
      <div v-else-if="page && !page.on" class="banner warn">{{ t('tg.n.country_off') }}</div>
      <div v-if="page && !owner" class="banner warn" data-testid="tg-plan-owner">{{ t('tg.pl.owner') }}</div>
      <form v-if="page && brand" class="ox-panel stack" @submit.prevent="save">
        <div class="ox-panel-h row between">
          <h2>{{ t('tg.pl.title', { b: brand.brand_name }) }} <span class="tag" :class="{ ok: plan?.active && !plan.paused, bad: plan?.paused }" data-testid="tg-plan-state">{{ stateText }}</span></h2>
          <small v-if="last" class="muted">{{ t('tg.pl.last', { d: last }) }}</small>
        </div>
        <div v-if="plan?.paused" class="banner bad">{{ t('tg.n.paused', { b: brand.brand_name, s: plan.pause_note }) }}</div>
        <fieldset :disabled="!owner || busy" class="steps">
          <section>
            <h3><i>1</i>{{ t('tg.pl.brand') }}</h3>
            <div class="row" style="gap:10px;flex-wrap:wrap">
              <select :value="brandID" data-testid="tg-plan-brand" @change="choose(Number(($event.target as HTMLSelectElement).value))">
                <option v-for="b in page.brands" :key="b.brand_id" :value="b.brand_id" :disabled="b.chain">{{ b.brand_name }}{{ b.chain ? ' · ' + t('tg.o.chain') : '' }}</option>
              </select>
              <span class="s">{{ t('tg.o.plans_hint') }}</span>
            </div>
          </section>
          <section>
            <h3><i>2</i>{{ t('tg.pl.where') }}</h3>
            <label class="check"><input type="checkbox" checked disabled /> <b>{{ t('tg.pl.nearby') }}</b> <span class="s">{{ t('tg.pl.nearby_hint') }}</span></label>
            <div class="row in" style="gap:10px;flex-wrap:wrap">
              <label class="money">{{ cur }}<input v-model="f.bid" inputmode="decimal" data-testid="tg-plan-bid" /></label>
              <span v-if="floor" class="s">{{ t('tg.pl.floor', { v: m(floor.floor) }) }}</span>
            </div>
            <p class="s later">{{ t('tg.pl.later') }}</p>
          </section>
          <section>
            <h3><i>3</i>{{ t('tg.pl.budget') }}</h3>
            <div class="row" style="gap:10px;flex-wrap:wrap">
              <label class="money">{{ cur }}<input v-model="f.budget" inputmode="decimal" data-testid="tg-plan-budget" /></label>
              <span v-if="floor" class="s">{{ t('tg.pl.budget_hint', { v: m(floor.min_daily) }) }}</span>
            </div>
          </section>
          <section>
            <h3><i>4</i>{{ t('tg.pl.when') }}</h3>
            <div class="row" style="gap:14px;flex-wrap:wrap;align-items:center">
              <label class="check"><input v-model="f.own" type="radio" :value="false" data-testid="tg-plan-open-hours" /> {{ t('tg.pl.all_hours') }}</label>
              <label class="check"><input v-model="f.own" type="radio" :value="true" data-testid="tg-plan-own-hours" /> {{ t('tg.pl.own_hours') }}</label>
              <template v-if="f.own">
                <span v-for="(s, i) in f.spans" :key="i" class="span" data-testid="tg-plan-span">
                  <input v-model="s.from" type="time" step="60" /> – <input v-model="s.to" type="time" step="60" />
                  <button v-if="f.spans.length > 1" type="button" class="x" @click="f.spans.splice(i, 1)">×</button>
                </span>
                <button v-if="f.spans.length < 3" type="button" class="btn small" @click="f.spans.push({ from: '17:00', to: '21:00' })">+ {{ t('tg.pl.add_span') }}</button>
              </template>
            </div>
            <p class="s">{{ t('tg.pl.hours_hint') }}</p>
          </section>
          <section>
            <h3><i>5</i>{{ t('tg.pl.save') }}</h3>
            <label class="check"><input v-model="f.active" type="checkbox" data-testid="tg-plan-active" /> {{ t('tg.pl.active') }}</label>
          </section>
        </fieldset>
        <div v-if="f.error" class="banner bad" data-testid="tg-plan-error">{{ f.error }}</div>
        <div v-if="notice" class="banner ok" data-testid="tg-plan-notice">{{ notice }}</div>
        <div class="row" style="gap:8px">
          <button class="btn primary" :disabled="!owner || busy || !floor" data-testid="tg-plan-save">{{ t('tg.pl.save') }}</button>
          <button v-if="plan?.active" type="button" class="btn" :disabled="busy" data-testid="tg-plan-stop" @click="stop">{{ t('tg.o.stop') }}</button>
        </div>
      </form>
    </div>

    <aside v-if="page && brand" class="stack">
      <div class="ox-panel stack">
        <div class="ox-panel-h"><h2>{{ t('tg.pl.preview') }}</h2></div>
        <div class="preview" data-testid="tg-plan-preview">
          <div class="ph"></div>
          <div><b><span class="ad">{{ t('tg.ad.label') }}<i>i</i></span>{{ brand.brand_name }}</b>
            <div class="s"><span v-if="brand.rating != null && !brand.rating_made" class="rate">★ {{ brand.rating.toFixed(1) }}</span></div></div>
        </div>
        <p class="s" style="margin:0">{{ t('tg.pl.preview_hint') }}</p>
      </div>
      <div class="ox-panel stack">
        <div class="ox-panel-h"><h2>{{ t('tg.pl.quality') }}</h2></div>
        <dl class="q" data-testid="tg-plan-quality">
          <dt>{{ t('tg.pl.q_e') }}</dt><dd><b>{{ brand.e ? hundredths(brand.e) : '—' }}</b> <span class="s">{{ brand.rating_made ? t('tg.pl.q_e_made')
            : brand.e ? t('tg.pl.q_e_hint', { v: brand.rating?.toFixed(1) ?? '—', e: hundredths(brand.e) }) : t('tg.pl.q_e_low') }}</span></dd>
          <dt>{{ t('tg.pl.q_c') }}</dt><dd><b>1.00</b> <span class="s">{{ t('tg.pl.q_c_hint') }}</span></dd>
          <dt>{{ t('tg.pl.q_r') }}</dt><dd><b>0.90–1.10</b> <span class="s">{{ t('tg.pl.q_r_hint') }}</span></dd>
        </dl>
      </div>
      <div class="ox-panel stack">
        <div class="ox-panel-h"><h2>{{ t('tg.pl.how') }}</h2></div>
        <p class="how">{{ t('tg.pl.how_1') }}</p>
        <p class="how">{{ t('tg.pl.how_2') }}</p>
        <p class="s" style="margin:0">{{ t('tg.pl.how_3') }}</p>
      </div>
    </aside>
  </div>
</template>

<style scoped>
.cols { display: grid; grid-template-columns: minmax(0, 1fr) 340px; gap: 16px; align-items: start; }
@media (max-width: 1000px) { .cols { grid-template-columns: 1fr; } }
.steps { border: 0; padding: 0; margin: 0; display: grid; gap: 0; min-width: 0; }
.steps section { padding: 12px 0; border-top: 1px dashed var(--line); display: grid; gap: 8px; }
.steps section:first-child { border-top: 0; padding-top: 0; }
.steps h3 { font-size: 15.5px; margin: 0; display: flex; align-items: center; gap: 8px; }
.steps h3 i { font-style: normal; width: 22px; height: 22px; border-radius: 50%; background: #9a2a1c; color: #fff; font-size: 12.5px; display: inline-grid; place-items: center; }
.s { color: var(--muted); font-size: 12.5px; }
.later { margin: 0; }
.check { display: inline-flex; gap: 6px; align-items: center; font-size: 14px; }
.money { display: inline-flex; align-items: center; gap: 6px; border: 1px solid var(--line); border-radius: 8px; padding: 0 0 0 10px; font-size: 13px; color: var(--muted); background: #fff; }
.money input { border: 0; width: 110px; height: 36px; font-size: 15px; outline: none; background: transparent; }
.span { display: inline-flex; align-items: center; gap: 4px; padding: 2px 6px; border: 1px solid #e3b4a4; border-radius: 16px; background: #fdf1ec; }
.span input { border: 0; background: transparent; font: inherit; }
.span .x { border: 0; background: none; cursor: pointer; color: #8a1f17; font-size: 15px; }
.preview { display: grid; grid-template-columns: 64px 1fr; gap: 10px; align-items: center; border: 1px solid var(--line); border-radius: 12px; padding: 10px; box-shadow: inset 4px 0 0 #9a2a1c; }
.preview .ph { width: 64px; height: 64px; border-radius: 10px; background: #efe5d6; }
.preview .ad { display: inline-flex; align-items: center; gap: 3px; font-size: 11px; font-weight: 600; padding: 0 4px 0 6px; margin-inline-end: 6px; border: 1px solid #c9b29a; border-radius: 5px; color: #7a6352; vertical-align: 2px; }
.preview .ad i { font-style: normal; font-size: 9px; width: 11px; height: 11px; line-height: 9px; border: 1px solid currentColor; border-radius: 50%; display: inline-grid; place-items: center; }
.preview .rate { color: #9a2a1c; font-weight: 700; }
.q { display: grid; grid-template-columns: auto 1fr; gap: 6px 12px; margin: 0; font-size: 13.5px; }
.q dt { color: #5b4636; } .q dd { margin: 0; }
.how { margin: 0; font-size: 13.5px; line-height: 1.55; }
</style>
