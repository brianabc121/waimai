<script setup lang="ts">
// The fields of a perk (docs/CUSTOMER_GROUP_DESIGN.md §10.2–10.4, mockup
// 08): a group coupon like the store page's coupons, a rush that opens some
// minutes after it is sent, a poll of 2 to 6 answers (words, or the brand's
// products), or one of the brand's 商家拼单 still taking orders
// (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ10). The perks page sends it now; the
// calendar sends it later (a group order only now).
import { computed, ref, watch } from 'vue'
import { money, t } from '../../i18n'
import { featureOn } from '../../features'
import { GIFT_KINDS, type PerkKind, type PerkRun } from '../../groups'
import { listRuns, runTitle, runWhen, type GroupRun } from '../../groupRuns'
import type { CardRef, CardView } from '../../cards'
import CardPicker from '../chat/CardPicker.vue'
import type { PerkDraft } from './perkDraft'
import './perkWords'

// tz: the store's time zone; the times here are on its clock (review 5b80f72 F10b-13)
// wantRun: the group order to pick to start with (a run's share sheet sent here)
const props = defineProps<{ kind: PerkKind; bid: number; brand: number; maxPolls?: number; tz?: string; wantRun?: number }>()
const f = defineModel<PerkDraft>({ required: true })

const STARTS = [5, 10, 15, 30, 60, 120, 180, 360, 720, 1440]
const HOURS = [1, 3, 6, 12, 24, 48, 72, 168]
const span = (m: number) => m < 60 ? t('grpd.pk.mins', { n: m }) : t('grpd.pk.hours', { n: m / 60 })
function opensAt() {
  const at = new Date(Date.now() + f.value.starts_in * 60_000), o: Intl.DateTimeFormatOptions = { month: 'numeric', day: 'numeric', weekday: 'short', hour: '2-digit', minute: '2-digit' }
  try { return at.toLocaleString(undefined, { ...o, timeZone: props.tz || undefined }) } catch { return at.toLocaleString(undefined, o) }
}

// a product as an answer
const picking = ref(-1)
function picked(refs: CardRef[], _note: string, views: CardView[]) {
  const i = picking.value
  picking.value = -1
  const r = refs.find(x => x.k === 'item'), v = views.find(x => x.k === 'item')
  if (i < 0 || !r || !f.value.options[i]) return
  f.value.options[i] = { text: v?.name ?? f.value.options[i].text, item_id: r.id }
}
// ---- a 商家拼单: one of the brand's still taking orders (wanted: ?run= of the page that sent here) ----
const runs = ref<GroupRun[] | null>(null)
const openRuns = computed(() => (runs.value ?? []).filter(r => r.status === 'open' && r.brand_id === props.brand && Date.parse(r.closes_at) > Date.now()))
// what its card shows: the pictures and what is left come with the sent card
const asCard = (r: GroupRun): PerkRun => ({ id: r.id, code: r.code, mode: r.mode, place_name: r.place_name, serve_at: r.serve_at, closes_at: r.closes_at, fee: r.fee,
  min_order: r.min_order, currency: r.currency, timezone: r.timezone, orders: r.orders, counted: r.counted, max_orders: r.max_orders ?? undefined,
  need_orders: r.need_orders ?? undefined, pay: r.pay, status: r.status, note: r.note, pic: r.logo, goods: r.items.map(i => i.name) })
function pickRun(r: GroupRun) { f.value.run = asCard(r) }
async function loadRuns() {
  if (props.kind !== 'run' || runs.value) return
  try { runs.value = await listRuns(props.bid) } catch { runs.value = [] }
  const want = props.wantRun ? openRuns.value.find(r => r.id === props.wantRun) : null
  if (want) pickRun(want)
}
watch(() => props.kind, () => void loadRuns(), { immediate: true })
// another brand: its own group orders
watch(() => props.brand, () => { if (f.value.run && !openRuns.value.some(r => r.id === f.value.run?.id)) f.value.run = null })
const runLine = (r: GroupRun) => `${t('gr.closes', { t: runWhen(r.closes_at, r.timezone) })} · ${t('grpd.run.orders', { n: r.orders })}`
    + (r.mode === 'drop' ? ` · ${t('gr.fee_each', { s: money(r.fee, r.currency) })}` : '')

function addOption() { if (f.value.options.length < 6) f.value.options.push({ text: '' }) }
function dropOption(i: number) { if (f.value.options.length > 2) f.value.options.splice(i, 1) }
</script>

<template>
  <div class="pkf" :data-kind="props.kind">
    <template v-if="kind === 'coupon' || kind === 'rush'">
      <span class="l">{{ t('grpd.pk.kind') }}</span>
      <div class="pkf-kinds">
        <button v-for="k in GIFT_KINDS" :key="k" type="button" :class="{ on: f.kind === k }" :data-testid="'pkf-kind-' + k" @click="f.kind = k">{{ t('cp.kind.' + k) }}</button>
      </div>
      <span class="l">{{ t('grpd.pk.value') }}</span>
      <div><input v-model.number="f.value" type="number" min="0" step="0.01" required data-testid="pkf-value" /></div>
      <template v-if="f.kind !== 'store_free'">
        <span class="l">{{ t('grpd.pk.threshold') }}</span>
        <div><input v-model.number="f.threshold" type="number" min="0" step="0.01" data-testid="pkf-threshold" /> <span class="h">{{ t('grpd.pk.threshold_h') }}</span></div>
      </template>
      <span class="l">{{ t('grpd.pk.total') }}</span>
      <div><input v-model="f.total" type="number" min="1" :required="kind === 'rush'" data-testid="pkf-total" />
        <span class="h">{{ kind === 'rush' ? t('grpd.pk.total_rush') : t('grpd.pk.total_h') }}</span></div>
      <template v-if="kind === 'coupon'">
        <span class="l">{{ t('grpd.pk.per') }}</span>
        <div><input v-model="f.per" type="number" min="1" max="10" placeholder="1" data-testid="pkf-per" /></div>
      </template>
      <span class="l">{{ t('grpd.pk.days') }}</span>
      <div><input v-model.number="f.days" type="number" min="1" max="90" required data-testid="pkf-days" /></div>
      <template v-if="kind === 'rush'">
        <span class="l">{{ t('grpd.pk.starts_in') }}</span>
        <div><select v-model.number="f.starts_in" data-testid="pkf-starts"><option v-for="m in STARTS" :key="m" :value="m">{{ span(m) }}</option></select>
          <span class="h">{{ t('grpd.pk.opens_at', { t: opensAt() }) }}</span>
          <div class="h">{{ t('grpd.pk.starts_h') }}</div></div>
      </template>
      <span class="l">{{ t('grpd.pk.name') }}</span>
      <div><input v-model="f.name" maxlength="30" data-testid="pkf-name" /></div>
    </template>

    <template v-else-if="kind === 'run'">
      <span class="l">{{ t('grpd.run.pick') }}</span>
      <div class="pkf-runs" data-testid="pkf-runs">
        <span v-if="runs && !openRuns.length" class="h" data-testid="pkf-runs-none">{{ t('grpd.run.none') }}</span>
        <label v-for="r in openRuns" :key="r.id" class="pkf-run" :class="{ on: f.run?.id === r.id }" data-testid="pkf-run" :data-id="r.id">
          <input type="radio" name="pkf-run" :checked="f.run?.id === r.id" @change="pickRun(r)" />
          <span><b>{{ runTitle(r) }}</b><small>{{ runLine(r) }}</small></span>
        </label>
        <div v-if="featureOn('group_runs')"><router-link class="btn small" to="/merchant/group-runs/new" data-testid="pkf-run-new">＋ {{ t('grpd.run.new') }}</router-link></div>
      </div>
    </template>

    <template v-else>
      <span class="l">{{ t('grpd.pk.question') }}</span>
      <div><input v-model="f.question" maxlength="100" required data-testid="pkf-question" /></div>
      <span class="l">{{ t('grpd.pk.options') }}</span>
      <div class="pkf-opts">
        <div v-for="(o, i) in f.options" :key="i" class="pkf-opt">
          <input v-model="o.text" maxlength="40" required :placeholder="t('grpd.pk.option_ph', { n: i + 1 })" data-testid="pkf-option" @input="o.item_id = undefined" />
          <button type="button" class="btn link small" :class="{ on: !!o.item_id }" @click="picking = i">{{ o.item_id ? '✓ ' : '' }}{{ t('grpd.pk.pick_item') }}</button>
          <button v-if="f.options.length > 2" type="button" class="btn link small" :aria-label="t('close')" @click="dropOption(i)">×</button>
        </div>
        <button v-if="f.options.length < 6" type="button" class="btn link small" data-testid="pkf-add-option" @click="addOption">{{ t('grpd.pk.add_option') }}</button>
      </div>
      <span class="l"></span>
      <label class="chk"><input v-model="f.multi" type="checkbox" data-testid="pkf-multi" /> {{ t('grpd.pk.multi_ok') }}</label>
      <span class="l">{{ t('grpd.pk.poll_hours') }}</span>
      <div><select v-model.number="f.hours" data-testid="pkf-hours"><option v-for="h in HOURS" :key="h" :value="h">{{ span(h * 60) }}</option></select></div>
      <span class="l"></span>
      <div class="h">{{ t('grpd.pk.poll_rules', { n: maxPolls ?? 3 }) }}</div>
    </template>

    <span class="l">{{ t('grpd.pk.note') }}</span>
    <div><textarea v-model="f.note" rows="2" maxlength="500" data-testid="pkf-note"></textarea></div>
    <CardPicker v-if="picking !== -1" mode="desk" :bid="bid" :brand="brand" post tab="item" @send="picked" @close="picking = -1" />
  </div>
</template>

<style>
.pkf { display: grid; grid-template-columns: 150px 1fr; gap: 10px 14px; align-items: center; }
.pkf .l { color: var(--muted); font-size: 14px; }
.pkf .h { color: #9a6a3a; font-size: 12.5px; margin-inline-start: 6px; }
.pkf div > .h:first-child { margin-inline-start: 0; }
.pkf input:not([type=checkbox]), .pkf select, .pkf textarea { max-width: 320px; width: 100%; }
.pkf input[type=number] { max-width: 160px; }
.pkf-kinds { display: flex; flex-wrap: wrap; gap: 6px; }
.pkf-kinds button { border: 1px solid var(--line); background: #fff; border-radius: 8px; padding: 6px 12px; font: inherit; cursor: pointer; }
.pkf-kinds button.on { border-color: var(--brand); color: var(--brand); background: var(--pink, #fde8e4); }
.pkf-opts { display: grid; gap: 6px; }
.pkf-runs { display: grid; gap: 6px; }
.pkf-run { display: flex; gap: 8px; align-items: flex-start; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; cursor: pointer; max-width: 460px; }
.pkf-run.on { border-color: var(--brand); background: var(--pink, #fde8e4); }
.pkf .pkf-run input[type=radio] { width: auto; max-width: none; flex: none; margin: 3px 0 0; }
.pkf-run > span { display: grid; gap: 2px; min-width: 0; }
.pkf-run b { overflow-wrap: anywhere; }
.pkf-run small { color: var(--muted); }
.pkf-opt { display: flex; gap: 6px; align-items: center; }
.pkf-opt .on { color: var(--brand); }
.pkf-good img { width: 32px; height: 32px; border-radius: 6px; object-fit: cover; }
.pkf-good span { flex: 1; min-width: 0; }
@media (max-width: 640px) { .pkf { grid-template-columns: 1fr; gap: 4px; } .pkf .l { margin-top: 6px; } }
</style>
