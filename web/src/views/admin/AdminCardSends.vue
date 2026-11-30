<script setup lang="ts">
// "营销发送" (docs/CARD_MESSAGE_DESIGN.md §8.4, §8.5): the rules every
// store's offer cards keep to, each store's last 7 days with its brake, a
// pause the platform puts on a store or lifts, a store's own number a day,
// and the latest sendings with who got them.
import { onMounted, ref } from 'vue'
import { get, post, put } from '../../api'
import { money, t } from '../../i18n'
import { skipOrder, type CardSendRow, type CardSendTarget } from '../../cardSends'
import { fmtDate, fmtDateTime } from './util'
import './cardSendStrings'

interface Settings {
  window_hours: number; store_week: number; platform_day: number; store_day: number; new_day: number; reach_days: number
  quiet_from: number; quiet_to: number; brake_pct: number; brake_min: number; brake_days: number; updated_at?: string; updated_by?: string
}
interface Store {
  branch_id: number; store: string; merchant: string; sends: number; reached: number; opted_out: number; reported: number
  paused_until?: string; pause_by?: string; pause_note?: string; day?: number | null
}

const set = ref<Settings | null>(null), stores = ref<Store[]>([]), sends = ref<CardSendRow[]>([])
const error = ref(''), saved = ref(false), busy = ref(false)
const branch = ref(0)

async function load() {
  error.value = ''
  try {
    const out = await get<{ settings: Settings; stores: Store[]; sends: CardSendRow[] }>(`/admin/card-sends${branch.value ? '?branch=' + branch.value : ''}`)
    set.value = out.settings; stores.value = out.stores ?? []; sends.value = out.sends ?? []
  } catch (e) { error.value = (e as Error).message }
}
onMounted(load)

async function save() {
  if (!set.value || busy.value) return
  busy.value = true; saved.value = false; error.value = ''
  try { set.value = await put<Settings>('/admin/card-send-settings', set.value); saved.value = true } catch (e) { error.value = (e as Error).message }
  busy.value = false
}

// ---- a store: pause, lift, its own number a day ----
const pausing = ref<{ bid: number; days: number; note: string } | null>(null)
const daying = ref<{ bid: number; day: number | '' } | null>(null)
async function run(fn: () => Promise<unknown>) {
  busy.value = true; error.value = ''
  try { await fn(); pausing.value = null; daying.value = null; await load() } catch (e) { error.value = (e as Error).message }
  busy.value = false
}
const pause = () => pausing.value && run(() => post(`/admin/card-sends/branches/${pausing.value!.bid}/pause`, { days: Number(pausing.value!.days), note: pausing.value!.note }))
const lift = (s: Store) => run(() => post(`/admin/card-sends/branches/${s.branch_id}/pause`, { days: 0, note: '' }))
const setDay = () => daying.value && run(() => put(`/admin/card-sends/branches/${daying.value!.bid}/day`, { day: daying.value!.day === '' ? null : Number(daying.value!.day) }))
const rate = (s: Store) => s.reached ? Math.round(((s.opted_out + s.reported) * 1000) / s.reached) / 10 : 0
const hot = (s: Store) => !!set.value && s.reached > 0 && s.opted_out + s.reported >= set.value.brake_min && rate(s) > set.value.brake_pct
const only = (s: Store) => { branch.value = branch.value === s.branch_id ? 0 : s.branch_id; void load() }

// ---- one sending ----
const open = ref<{ send: CardSendRow; targets: CardSendTarget[] } | null>(null)
async function show(s: CardSendRow) {
  if (open.value?.send.id === s.id) { open.value = null; return }
  try { open.value = await get(`/admin/card-sends/${s.id}`) } catch (e) { error.value = (e as Error).message }
}
const skipN = (s: CardSendRow) => Object.values(s.skipped ?? {}).reduce((a, b) => a + b, 0)
const skipLines = (s: CardSendRow) => skipOrder.filter(k => s.skipped?.[k]).map(k => `${t('sd.why_' + k)}: ${s.skipped[k]}`)
</script>

<template>
  <div class="page stack" data-testid="admin-card-sends">
    <p class="muted small" style="margin:0">{{ t('ad.cs.intro') }}</p>
    <div v-if="error" class="banner bad" data-testid="acs-error">{{ error }}</div>

    <form v-if="set" class="card acs-form" data-testid="acs-settings" @submit.prevent="save">
      <h2>{{ t('ad.cs.settings') }}</h2>
      <div class="acs-row"><span>{{ t('ad.cs.window') }}</span><label><input v-model.number="set.window_hours" type="number" min="1" max="720" required data-testid="acs-window" /> {{ t('ad.cs.hours') }}</label></div>
      <div class="acs-row"><span>{{ t('ad.cs.store_week') }}</span><label><input v-model.number="set.store_week" type="number" min="0" max="50" required data-testid="acs-store-week" /> {{ t('ad.cs.times') }}</label></div>
      <div class="acs-row"><span>{{ t('ad.cs.platform_day') }}</span><label><input v-model.number="set.platform_day" type="number" min="0" max="50" required /> {{ t('ad.cs.times') }}</label></div>
      <div class="acs-row"><span>{{ t('ad.cs.store_day') }}</span><label><input v-model.number="set.store_day" type="number" min="0" max="100000" required data-testid="acs-store-day" /> {{ t('ad.cs.people') }}</label></div>
      <div class="acs-row"><span>{{ t('ad.cs.new_day') }}</span><label><input v-model.number="set.new_day" type="number" min="0" max="100000" required /> {{ t('ad.cs.people') }}</label></div>
      <div class="acs-row"><span>{{ t('ad.cs.reach_days') }}</span><label><input v-model.number="set.reach_days" type="number" min="1" max="365" required /> {{ t('ad.cs.days') }}</label></div>
      <div class="acs-row"><span>{{ t('ad.cs.quiet') }}</span><label><input v-model.number="set.quiet_from" type="number" min="0" max="23" required />:00 {{ t('ad.cs.to') }}
        <input v-model.number="set.quiet_to" type="number" min="0" max="23" required />:00</label></div>
      <div class="acs-row"><span>{{ t('ad.cs.brake') }}</span><label><input v-model.number="set.brake_pct" type="number" min="1" max="100" required data-testid="acs-brake-pct" /> %
        {{ t('ad.cs.brake_min') }} <input v-model.number="set.brake_min" type="number" min="1" max="10000" required /> {{ t('ad.cs.people') }}</label></div>
      <div class="acs-row"><span>{{ t('ad.cs.brake_days') }}</span><label><input v-model.number="set.brake_days" type="number" min="1" max="90" required /> {{ t('ad.cs.days') }}</label></div>
      <div class="acs-foot">
        <button class="btn primary" :disabled="busy" data-testid="acs-save">{{ t('ad.cs.save') }}</button>
        <span v-if="saved" class="small" style="color:var(--ok)" data-testid="acs-saved">✓ {{ t('ad.cs.saved') }}</span>
        <span v-else-if="set.updated_at" class="small muted">{{ t('ad.cs.updated', { who: set.updated_by || '—', at: fmtDateTime(set.updated_at) }) }}</span>
      </div>
    </form>

    <div class="card">
      <h2>{{ t('ad.cs.stores') }}</h2>
      <p class="small muted" style="margin:0 0 8px">{{ t('ad.cs.stores_hint') }}</p>
      <div v-if="!stores.length" class="muted small">{{ t('ad.cs.no_stores') }}</div>
      <div v-else class="scroll-x">
        <table class="data">
          <thead><tr><th>{{ t('ad.cs.store') }}</th><th class="num">{{ t('ad.cs.sends') }}</th><th class="num">{{ t('ad.cs.reached') }}</th>
            <th class="num">{{ t('ad.cs.optout') }}</th><th class="num">{{ t('ad.cs.reported') }}</th><th class="num">{{ t('ad.cs.rate') }}</th>
            <th>{{ t('ad.cs.state') }}</th><th class="num">{{ t('ad.cs.day') }}</th><th class="right">{{ t('ad.cs.ops') }}</th></tr></thead>
          <tbody>
            <template v-for="s in stores" :key="s.branch_id">
              <tr data-testid="acs-store" :data-branch="s.branch_id">
                <td><b>{{ s.store }}</b><div class="small muted">{{ s.merchant }}</div></td>
                <td class="num">{{ s.sends }}</td><td class="num">{{ s.reached }}</td>
                <td class="num">{{ s.opted_out }}</td><td class="num">{{ s.reported }}</td>
                <td class="num" :style="hot(s) ? 'color:var(--bad);font-weight:700' : ''">{{ rate(s) }}%</td>
                <td><span v-if="s.paused_until" class="tag warn" data-testid="acs-paused">{{ t('ad.cs.paused_until', { day: fmtDate(s.paused_until) }) }} · {{ s.pause_by === 'brake' ? t('ad.cs.by_brake') : t('ad.cs.by_platform') }}</span>
                  <span v-else class="tag ok">{{ t('ad.cs.ok') }}</span>
                  <div v-if="s.paused_until && s.pause_note" class="small muted">{{ s.pause_note }}</div></td>
                <td class="num">{{ s.day ?? t('ad.cs.default_day') }}</td>
                <td class="right acs-ops">
                  <button v-if="s.paused_until" class="btn small" :disabled="busy" data-testid="acs-lift" @click="lift(s)">{{ t('ad.cs.lift') }}</button>
                  <button v-else class="btn small" data-testid="acs-pause" @click="pausing = { bid: s.branch_id, days: 7, note: '' }; daying = null">{{ t('ad.cs.pause') }}</button>
                  <button class="btn small" data-testid="acs-set-day" @click="daying = { bid: s.branch_id, day: s.day ?? '' }; pausing = null">{{ t('ad.cs.set_day') }}</button>
                  <button class="btn small" :class="{ primary: branch === s.branch_id }" @click="only(s)">{{ t('ad.cs.recent') }}</button>
                </td>
              </tr>
              <tr v-if="pausing?.bid === s.branch_id"><td colspan="9">
                <form class="acs-inline" @submit.prevent="pause">
                  <label>{{ t('ad.cs.pause_days') }} <input v-model.number="pausing.days" type="number" min="1" max="365" required data-testid="acs-pause-days" /></label>
                  <input v-model="pausing.note" maxlength="200" :placeholder="t('ad.cs.pause_note')" class="grow" data-testid="acs-pause-note" />
                  <button class="btn primary small" :disabled="busy" data-testid="acs-pause-ok">{{ t('ad.cs.ok_btn') }}</button>
                  <button type="button" class="btn small" @click="pausing = null">{{ t('ad.cs.cancel') }}</button>
                </form></td></tr>
              <tr v-if="daying?.bid === s.branch_id"><td colspan="9">
                <form class="acs-inline" @submit.prevent="setDay">
                  <label>{{ t('ad.cs.day') }} <input v-model="daying.day" type="number" min="0" max="100000" :placeholder="t('ad.cs.day_ph')" data-testid="acs-day" /></label>
                  <button class="btn primary small" :disabled="busy" data-testid="acs-day-ok">{{ t('ad.cs.ok_btn') }}</button>
                  <button type="button" class="btn small" @click="daying = null">{{ t('ad.cs.cancel') }}</button>
                </form></td></tr>
            </template>
          </tbody>
        </table>
      </div>
    </div>

    <div class="card">
      <h2>{{ t('ad.cs.recent') }}<template v-if="branch"> · {{ stores.find(s => s.branch_id === branch)?.store }}
        <button class="btn link small" @click="branch = 0; load()">{{ t('ad.cs.all_stores') }}</button></template></h2>
      <div v-if="!sends.length" class="muted small">{{ t('ad.cs.no_sends') }}</div>
      <div v-else class="scroll-x">
        <table class="data">
          <thead><tr><th>{{ t('ad.cs.time') }}</th><th>{{ t('ad.cs.store') }}</th><th>{{ t('ad.cs.card') }}</th><th>{{ t('ad.cs.mode') }}</th><th>{{ t('ad.cs.state') }}</th>
            <th class="num">{{ t('ad.cs.counts') }}</th><th class="num">{{ t('ad.cs.optout') }} / {{ t('ad.cs.reported') }}</th><th></th></tr></thead>
          <tbody>
            <template v-for="s in sends" :key="s.id">
              <tr data-testid="acs-send" :data-id="s.id">
                <td class="small">{{ fmtDateTime(s.created_at) }}</td>
                <td>{{ s.store }}<div v-if="s.by" class="small muted">{{ s.by }}</div></td>
                <td>{{ s.preview }}<div v-if="s.note" class="small muted">“{{ s.note }}”</div></td>
                <td>{{ t(s.mode === 'pick' ? 'sd.mode_pick' : 'sd.mode_target') }}</td>
                <td>{{ t('sd.st_' + s.status) }}</td>
                <td class="num" :title="skipLines(s).join('\n')">{{ s.sent }} / {{ skipN(s) }} / {{ s.opened }} / {{ s.orders }}<div v-if="s.orders" class="small muted">{{ money(s.order_total, s.currency) }}</div></td>
                <td class="num">{{ s.opted_out }} / {{ s.reported }}</td>
                <td class="right"><button class="btn small" data-testid="acs-detail" @click="show(s)">{{ t('ad.cs.detail') }}</button></td>
              </tr>
              <tr v-if="open?.send.id === s.id"><td colspan="8">
                <table class="data acs-targets" data-testid="acs-targets">
                  <tbody><tr v-for="x in open.targets" :key="x.customer_id">
                    <td>{{ x.name || '—' }}<span v-if="x.phone_tail" class="muted small"> · {{ x.phone_tail }}</span></td>
                    <td>{{ t('sd.t_' + x.status) }}<span v-if="x.reason" class="muted small"> {{ t('sd.why_' + x.reason) }}</span></td>
                    <td class="small muted">{{ x.sent_at ? fmtDateTime(x.sent_at) : '' }}<template v-if="x.opened"> · {{ t('sd.c_opened') }}</template></td>
                  </tr></tbody>
                </table></td></tr>
            </template>
          </tbody>
        </table>
      </div>
    </div>
  </div>
</template>

<style scoped>
.acs-form h2 { margin: 0 0 4px; }
.acs-row { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 6px 16px; align-items: center; padding: 9px 0; border-bottom: 1px solid var(--line); }
.acs-row label { display: inline-flex; align-items: center; gap: 6px; white-space: nowrap; }
.acs-row input { width: 76px; }
.acs-foot { display: flex; align-items: center; gap: 12px; padding-top: 12px; }
.acs-ops { white-space: nowrap; } .acs-ops .btn { margin-inline-start: 4px; }
.acs-inline { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
.acs-inline label { display: inline-flex; align-items: center; gap: 6px; } .acs-inline input[type=number] { width: 90px; }
.acs-inline .grow { flex: 1 1 200px; min-width: 0; }
.acs-targets { background: #fafbfc; }
.scroll-x { overflow-x: auto; }
@media (max-width: 767px) { .acs-row { grid-template-columns: 1fr; } }
</style>
