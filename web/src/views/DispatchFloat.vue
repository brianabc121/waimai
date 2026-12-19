<script setup lang="ts">
// A rider's change float (docs/CASH_CHANGE_DESIGN.md §5.4, mockup 05; PRICING_CHECK.md LQ8): giving one from the
// drawer, or, for the owner, how much a rider is given, how to make it up and when it comes back. Nothing here
// works out money: what the rider holds comes from the server.
import { computed, reactive, ref } from 'vue'
import { api, post } from '../api'
import { money, t, toMajor, toMinor } from '../i18n'
import { stableKey } from '../retry'
import { mixLine, whenBack } from '../riderFloat'
import type { FloatSettings, QueuedRider, RiderCash } from '../types'
import '../dispatch'

const props = defineProps<{ branchId: number; currency: string; settings: FloatSettings; rider?: Pick<QueuedRider, 'id' | 'display_name' | 'float_short'> }>()
const emit = defineEmits<{ close: []; done: [msg: string] }>()

const error = ref('')
const busy = ref(false)

// giving: the store's amount unless typed otherwise
const amount = ref(props.settings.default > 0 ? String(toMajor(props.settings.default)) : '')
const giveKey = stableKey()
async function give() {
  const r = props.rider
  if (!r || busy.value) return
  const s = amount.value.trim()
  if (s === '' || !isFinite(Number(s)) || Number(s) <= 0) { error.value = t('rf.g.bad'); return }
  const body = { amount: toMinor(s) }
  busy.value = true; error.value = ''
  try {
    await post<RiderCash>(`/merchant/branches/${props.branchId}/riders/${r.id}/float`, body, { 'Idempotency-Key': giveKey.for(body) })
    giveKey.done()
    emit('done', t('rf.g.done', { name: r.display_name, s: money(body.amount, props.currency) }))
  } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}

// the owner's settings: empty is the country's suggestion
const f = reactive({
  own: props.settings.own == null ? '' : String(toMajor(props.settings.own)),
  ret: props.settings.return,
  mix: props.settings.mix.map(p => ({ v: String(toMajor(p.v)), n: String(p.n) })),
})
const badMix = computed(() => f.mix.some(p => !(Number(p.v) > 0) || !Number.isInteger(Number(p.n)) || Number(p.n) < 1 || Number(p.n) > 1000))
async function save() {
  if (busy.value) return
  const own = f.own.trim()
  if ((own !== '' && (!isFinite(Number(own)) || Number(own) < 0)) || badMix.value) { error.value = t('rf.s.bad'); return }
  busy.value = true; error.value = ''
  try {
    await api('PUT', `/merchant/branches/${props.branchId}/dispatch/settings`, { float: {
      default: own === '' ? null : toMinor(own), return: f.ret, mix: f.mix.map(p => ({ v: toMinor(p.v), n: Number(p.n) })) } })
    emit('done', t('saved'))
  } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}
</script>

<template>
  <div class="d-mask" @click.self="emit('close')">
    <div v-if="rider" class="d-dlg" data-testid="dp-float-sheet">
      <h3>{{ t('rf.g.title', { name: rider.display_name }) }}</h3>
      <div v-if="error" class="banner bad">{{ error }}</div>
      <div v-if="rider.float_short" class="d-alert warn" data-testid="dp-float-short">{{ t('rf.g.short', { name: rider.display_name, s: money(rider.float_short, currency) }) }}</div>
      <label class="fl-amt"><span>{{ t('rf.g.amount') }}<small v-if="settings.default" class="muted"> · {{ t('rf.g.default', { s: money(settings.default, currency) }) }}</small></span>
        <input v-model="amount" class="input" inputmode="decimal" data-testid="dp-float-amount" @keydown.enter="give"></label>
      <template v-if="settings.mix.length">
        <div class="muted small">{{ t('rf.g.mix') }}</div>
        <div class="fl-mix"><span v-for="(p, i) in settings.mix" :key="i">{{ mixLine(p, currency) }}</span></div>
      </template>
      <p class="muted small" style="margin:0">{{ t('rf.g.from_drawer') }} {{ t(settings.return === 'trip' ? 'rf.g.back_trip' : 'rf.g.back_shift') }}</p>
      <div class="row"><span class="sp"></span><button type="button" class="btn" @click="emit('close')">{{ t('dsp.cancel') }}</button>
        <button type="button" class="btn primary" :disabled="busy || !amount.trim()" data-testid="dp-float-go" @click="give">{{ t('rf.g.go') }}</button></div>
    </div>

    <div v-else class="d-dlg" data-testid="dp-float-settings">
      <h3>{{ t('rf.s.title') }}</h3>
      <div v-if="error" class="banner bad">{{ error }}</div>
      <label class="fl-amt"><span>{{ t('rf.s.default') }}</span>
        <input v-model="f.own" class="input" inputmode="decimal" :placeholder="settings.suggest ? String(toMajor(settings.suggest)) : ''" data-testid="dp-float-default"></label>
      <p class="muted small" style="margin:0">{{ settings.suggest ? t('rf.s.country', { s: money(settings.suggest, currency) }) : t('rf.s.country_none') }} · {{ t('rf.s.zero') }}</p>
      <div class="muted small">{{ t('rf.s.return') }}</div>
      <div class="seg">
        <button v-for="w in (['shift', 'trip'] as const)" :key="w" type="button" :class="{ on: f.ret === w }" :data-return="w" @click="f.ret = w">{{ whenBack(w) }}</button>
      </div>
      <div class="muted small">{{ t('rf.s.mix') }}</div>
      <div v-for="(p, i) in f.mix" :key="i" class="fl-row">
        <input v-model="p.v" class="input" inputmode="decimal" :placeholder="t('rf.s.value')">
        <span>×</span>
        <input v-model="p.n" class="input" inputmode="numeric" :placeholder="t('rf.s.count')">
        <button type="button" class="d-ib" :aria-label="'−'" @click="f.mix.splice(i, 1)">−</button>
      </div>
      <button type="button" class="lnk" :disabled="f.mix.length >= 20" @click="f.mix.push({ v: '', n: '' })">+ {{ t('rf.s.add') }}</button>
      <div class="row"><span class="sp"></span><button type="button" class="btn" @click="emit('close')">{{ t('dsp.cancel') }}</button>
        <button type="button" class="btn primary" :disabled="busy" data-testid="dp-float-save" @click="save">{{ t('rf.s.save') }}</button></div>
    </div>
  </div>
</template>

<style scoped>
.d-mask { position: fixed; inset: 0; background: rgba(30, 20, 14, .45); z-index: 50; display: grid; place-items: center; padding: 16px; }
.d-dlg { background: var(--card); border-radius: 14px; padding: 16px; width: min(420px, 100%); display: grid; gap: 8px; max-height: calc(100vh - 32px); overflow: auto; }
.d-dlg h3 { margin: 0; font-size: 17px; }
.row { display: flex; gap: 8px; margin-top: 4px; align-items: center; }
.sp { flex: 1; }
.fl-amt { display: grid; gap: 4px; font-size: 13.5px; }
.fl-amt .input { width: 160px; }
.fl-mix { display: flex; flex-wrap: wrap; gap: 6px; }
.fl-mix span { font-size: 12.5px; background: #f6eedf; border-radius: 7px; padding: 2px 8px; font-variant-numeric: tabular-nums; }
.fl-row { display: flex; align-items: center; gap: 6px; }
.fl-row .input { width: 110px; }
.seg { display: flex; gap: 6px; }
.seg button { font: inherit; font-size: 13px; padding: 4px 10px; border-radius: 8px; border: 1px solid var(--line); background: var(--card); color: inherit; cursor: pointer; }
.seg button.on { border-color: var(--brand); background: #fbeae6; color: var(--brand); font-weight: 700; }
.d-ib { font: inherit; width: 26px; height: 26px; border-radius: 7px; border: 1px solid var(--line); background: var(--card); cursor: pointer; }
.lnk { justify-self: start; background: none; border: 0; padding: 0; color: var(--d-blue, #2f5f8a); font: inherit; font-size: 12.5px; cursor: pointer; }
.d-alert.warn { margin: 0; background: #fff4d6; color: #7a5200; border-radius: 8px; padding: 6px 9px; font-size: 12.5px; }
</style>
