<script setup lang="ts">
// The store's payment methods and discount reasons (docs/CHECKOUT_DISCOUNT_DESIGN.md §6.1).
import { onMounted, reactive, ref } from 'vue'
import { ApiError, get, once, put } from '../../api'
import { money, t } from '../../i18n'
import '../../cash'
import '../../change'
import { channelName } from '../../checkout'
import type { PayOptions } from '../../types'
import type { StoreHQSettings } from '../../hqSettings'
import '../../hqSettings'
import { featureLink } from '../../features'
import { isOwner } from '../../session'
import '../../officeNav'

const props = defineProps<{ branchId: number }>()
const opts = ref<PayOptions | null>(null)
const f = reactive({ cash: true, card: true, off: [] as number[], reasons: '', round: true })
const error = ref('')
const saved = ref(false)
function load(o: PayOptions) {
  opts.value = o
  Object.assign(f, { cash: o.cash, card: o.card, off: [...o.off], reasons: (o.reasons ?? []).join('\n'), round: o.cash_rounding ?? true })
}
onMounted(async () => { try { load(await get<PayOptions>(`/merchant/branches/${props.branchId}/pay-options`)) } catch (e) { error.value = (e as Error).message } })
// the head office may lock the payment methods (docs/CHAIN_DESIGN.md §13); the reasons stay the store's
const locked = ref(false)
onMounted(() => { void once<StoreHQSettings>(`/merchant/branches/${props.branchId}/hq-settings`).then(x => { locked.value = !!x.locks.pay }).catch(() => null) })
function toggle(id: number) { f.off = f.off.includes(id) ? f.off.filter(x => x !== id) : [...f.off, id] }
async function save() {
  error.value = ''; saved.value = false
  const reasons = f.reasons.split('\n').map(x => x.trim()).filter(Boolean).slice(0, 12)
  try {
    load(await put<PayOptions>(`/merchant/branches/${props.branchId}/pay-settings`, { cash: f.cash, card: f.card, off: f.off, reasons, cash_rounding: f.round }))
    saved.value = true
  } catch (e) {
    error.value = e instanceof ApiError && e.code === 'HQ_SETTING' ? t('ls.e.HQ_SETTING')
      : e instanceof ApiError && e.code === 'PAY_NONE' ? t('ck.e_pay_none') : (e as Error).message
  }
}
</script>

<template>
  <form class="card stack" data-testid="pay-settings" @submit.prevent="save">
    <h2>{{ t('ck.set_title') }} <span v-if="locked" class="hq-mark lock" data-hq="pay" :title="t('ls.st.locked_hint')">{{ t('ls.st.locked') }}</span></h2>
    <p class="muted small" style="margin:0">{{ t('ck.pay_set_hint') }}</p>
    <template v-if="opts">
      <fieldset :disabled="locked" class="pay-fs">
      <div class="row wrap" style="gap:16px" data-help="pay-basic">
        <label class="check"><input v-model="f.cash" type="checkbox" data-testid="pay-set-cash" />{{ t('ck.set_cash') }}</label>
        <label class="check"><input v-model="f.card" type="checkbox" data-testid="pay-set-card" />{{ t('ck.set_card') }}</label>
      </div>
      <div v-if="f.cash" class="stack" style="gap:4px" data-testid="pay-set-round-box">
        <template v-if="opts.cash_unit">
          <label class="check"><input v-model="f.round" type="checkbox" data-testid="pay-set-round" />{{ t('cc.set_round') }}</label>
          <div class="muted small">{{ t('cc.set_round_hint', { unit: money(opts.cash_unit, opts.currency ?? ''), mode: t('cc.mode.' + opts.cash_mode) }) }}</div>
        </template>
        <div v-else class="muted small" data-testid="pay-set-round-none">{{ t('cc.set_round_none') }}</div>
      </div>
      <!-- change of a delivery kept as the customer's balance (docs/CHANGE_TO_BALANCE_DESIGN.md §4.11) -->
      <div v-if="f.cash" class="stack" style="gap:4px" data-testid="pay-set-change-box">
        <template v-if="opts.change_on">
          <!-- switched with 退款和找零存店铺余额 (docs/MERCHANT_FEATURES_DESIGN.md F20) -->
          <p class="row between" style="margin:0"><span data-testid="pay-set-change" :data-on="opts.change_credit ? 'true' : 'false'">{{ t('zl.set') }} · {{ t(opts.change_credit ? 'gj.is_on' : 'gj.is_off') }}</span>
            <router-link v-if="isOwner()" :to="featureLink('store_credit')" class="small" data-testid="pay-set-change-feature">{{ t('gj.moved') }} ›</router-link></p>
          <div class="muted small">{{ t('zl.set_hint', { s: money(opts.change_cap ?? 0, opts.currency ?? '') }) }}</div>
        </template>
        <div v-else class="muted small" data-testid="pay-set-change-none">{{ t('zl.set_none') }}</div>
      </div>
      <div class="muted small">{{ t('ck.set_online', { country: opts.country }) }}</div>
      <div class="row wrap" style="gap:8px 16px" data-help="pay-online">
        <label v-for="c in opts.all" :key="c.id" class="check" data-testid="pay-set-channel">
          <input type="checkbox" :checked="!f.off.includes(c.id)" @change="toggle(c.id)" />{{ channelName(c) }}</label>
      </div>
      </fieldset>
      <label class="field"><span>{{ t('ck.set_reasons') }}</span>
        <textarea v-model="f.reasons" rows="4" :placeholder="t('ck.set_reasons_hint')" data-testid="pay-set-reasons"></textarea></label>
    </template>
    <div v-if="error" class="banner bad small">{{ error }}</div>
    <div class="row" style="gap:10px;align-items:center">
      <button class="btn primary" :disabled="!opts" data-testid="pay-set-save" data-help="pay-save">{{ t('ck.save') }}</button>
      <span v-if="saved" class="tag ok" data-testid="pay-set-saved">{{ t('ck.saved') }}</span>
    </div>
  </form>
</template>

<style scoped>
.pay-fs { border: 0; margin: 0; padding: 0; display: grid; gap: 10px; min-width: 0; }
.hq-mark { display: inline-block; margin-inline-start: 6px; padding: 0 6px; border-radius: 6px; font-size: 11px; font-weight: 500; vertical-align: middle; }
.hq-mark.lock { background: #8b1e1e; color: #fff; }
</style>
