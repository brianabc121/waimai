<script setup lang="ts">
// Paying a person or taking money back from them (docs/STAFF_REQUEST_DESIGN.md
// §7.4, effect picture 07): how much (at most what is left), from the
// drawer, by transfer or out of the owner's pocket, a reference. One
// Idempotency-Key per content: pressing again, or a lost answer, pays once.
// The store paying a purchase's supplier (§7.3) is the same sheet with the
// supplier's name: it does not go through the person's account.
import { computed, ref } from 'vue'
import { post } from '../../api'
import { currencySymbol, money, t } from '../../i18n'
import { rqError, type MoneyWay, type StaffMove, type SupplierPay } from '../../requests'
import { stableKey } from '../../retry'
import './moneyStrings'

// actionId: a bonus paid, or a fine handed in (§8.3, §8.4)
const props = defineProps<{ base: string; mode: 'pay' | 'receive' | 'supplier'; name: string; userId: number; requestId?: number; max: number; currency: string
  vendor?: string; actionId?: number; note?: string }>()
const emit = defineEmits<{ done: [move: StaffMove | SupplierPay]; close: [] }>()
const vendor = ref(props.vendor ?? '')
const amount = ref(props.max)
const way = ref<MoneyWay>('cash')
const ref_ = ref(''), note = ref(props.note ?? '')
const busy = ref(false), error = ref('')
const key = stableKey()
const major = (v: number) => v ? String(v / 100) : ''
const minor = (s: string) => Math.max(0, Math.round(Number(s || 0) * 100))
const ok = computed(() => amount.value > 0 && amount.value <= props.max)
async function go() {
  const body = props.mode === 'supplier'
    ? { request_id: props.requestId ?? 0, amount: amount.value, way: way.value, vendor: vendor.value.trim(), ref: ref_.value.trim(), note: note.value.trim() }
    : { user_id: props.userId, request_id: props.requestId ?? 0, action_id: props.actionId ?? 0, amount: amount.value, way: way.value, ref: ref_.value.trim(),
        note: note.value.trim() }
  busy.value = true; error.value = ''
  try {
    const m = await post<StaffMove | SupplierPay>(`${props.base}/staff-money/${props.mode}`, body, { 'Idempotency-Key': key.for(body) })
    key.done()
    emit('done', m)
  } catch (e) { error.value = rqError(e, props.currency) }
  busy.value = false
}
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <div class="sheet ox-sheet" data-testid="pay-sheet" :data-mode="mode">
      <div class="sheet-head row between"><h2>{{ t('jc.p.title_' + mode, { name }) }}</h2>
        <button class="btn link" :aria-label="t('close')" @click="emit('close')">×</button></div>
      <div class="sheet-body stack">
        <div v-if="error" class="banner bad small" data-testid="pay-error">{{ error }}</div>
        <label class="ps-l">{{ t('jc.f.amount') }}
          <span class="ps-amt"><span>{{ currencySymbol(currency) }}</span>
            <input :value="major(amount)" type="number" min="0" step="0.01" inputmode="decimal" data-testid="pay-amount"
              @input="amount = minor(($event.target as HTMLInputElement).value)" /></span>
          <span class="small" :class="amount > max ? 'bad' : 'muted'">{{ t('jc.p.max', { n: money(max, currency) }) }}</span></label>
        <label v-if="mode === 'supplier'" class="ps-l">{{ t('jc.c.supplier') }}<input v-model="vendor" maxlength="60" data-testid="pay-vendor" /></label>
        <div class="ps-l">{{ t(mode === 'receive' ? 'jc.p.way_in' : 'jc.p.way') }}
          <div class="ox-chips"><button v-for="w in (['cash', 'bank', 'owner'] as const)" :key="w" type="button" :class="{ on: way === w }" :data-way="w" @click="way = w">{{ t('jc.way.' + w) }}</button></div></div>
        <label v-if="way === 'bank'" class="ps-l">{{ t('jc.p.ref') }}<input v-model="ref_" maxlength="60" data-testid="pay-ref" /></label>
        <label class="ps-l">{{ t('jc.p.note') }}<input v-model="note" maxlength="200" data-testid="pay-note" /></label>
        <p class="small muted">{{ t('jc.p.hint_' + mode) }}</p>
        <button class="btn primary block" :disabled="busy || !ok" data-testid="pay-go" @click="go">{{ t(mode === 'receive' ? 'jc.p.go_receive' : 'jc.p.go_pay') }} {{ money(amount, currency) }}</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.ps-l { display: grid; gap: 4px; font-size: 13px; color: var(--muted); }
.ps-l input { color: var(--ink); }
.ps-amt { display: flex; align-items: center; gap: 6px; color: var(--ink); font-size: 20px; font-weight: 700; }
.ps-amt input { flex: 1; min-width: 0; font-size: 20px; }
.bad { color: var(--bad); }
</style>
