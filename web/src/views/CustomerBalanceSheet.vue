<script setup lang="ts">
// 余额记录: what a customer topped up, spent and was refunded into their balance at the store, newest first,
// in a dialog of its own over the order details (brian 2026-12-29).
import { computed, nextTick, onMounted, ref } from 'vue'
import { money, t, whenText } from '../i18n'
import '../hqWallet'
import { creditErr } from '../credit'
import { balanceTabs, customerBalance, kindLabel, tabOf, type BalanceHistory, type BalanceTab } from '../custBalance'
import type { DeskBalance } from '../deskCredit'

const props = defineProps<{ bid: number; balance: DeskBalance; currency: string; timezone: string }>()
const emit = defineEmits<{ close: [] }>()
const box = ref<HTMLElement | null>(null)
const got = ref<BalanceHistory | null>(null)
const error = ref('')
const tab = ref<BalanceTab>('all')
async function load() {
  error.value = ''
  try { got.value = await customerBalance(props.bid, props.balance.customer_id ?? 0) } catch (e) { error.value = creditErr(e) }
}
onMounted(() => { void load(); void nextTick(() => requestAnimationFrame(() => box.value?.focus({ preventScroll: true }))) })

const shown = computed(() => (got.value?.rows ?? []).filter(r => tab.value === 'all' || tabOf(r.kind) === tab.value))
const tabText = (k: BalanceTab) => t(k === 'topup' ? 'sv.k.topup' : 'cb.' + k)
const m = (v: number) => money(v, props.currency)
const signed = (v: number) => (v > 0 ? '+' : v < 0 ? '−' : '') + m(Math.abs(v))
</script>

<template>
  <div class="cbs-mask" @click.self="emit('close')" @keydown.esc.stop="emit('close')">
    <section ref="box" class="cbs" role="dialog" aria-modal="true" aria-labelledby="cbs-title" tabindex="-1" data-testid="cust-balance">
      <header class="cbs-head">
        <div><h2 id="cbs-title">{{ t('cb.title') }}</h2><p>{{ balance.phone }}</p></div>
        <button type="button" class="cbs-x" :aria-label="t('close')" data-testid="cust-balance-close" @click="emit('close')">×</button>
      </header>
      <div class="cbs-sum">
        <span>{{ t('sc.p.balance') }}</span><b data-testid="cust-balance-total">{{ m(balance.balance) }}</b>
        <small v-if="balance.balance > 0">{{ t('bf.parts', { cash: m(balance.balance - balance.bonus), bonus: m(balance.bonus) }) }}</small>
      </div>
      <p v-if="balance.chain" class="cbs-note">{{ t('cb.chain', { chain: balance.chain.name }) }}</p>
      <div class="cbs-tabs" role="group" :aria-label="t('cb.title')">
        <button v-for="k in balanceTabs" :key="k" type="button" :class="{ on: tab === k }" :aria-pressed="tab === k" :data-testid="'cust-balance-' + k" @click="tab = k">{{ tabText(k) }}</button>
      </div>
      <div class="cbs-body">
        <div v-if="error" class="banner bad">{{ error }} <button type="button" class="btn small" @click="load">{{ t('retry') }}</button></div>
        <p v-else-if="!got" class="cbs-none">{{ t('loading') }}</p>
        <p v-else-if="!shown.length" class="cbs-none" data-testid="cust-balance-none">{{ t('cb.none') }}</p>
        <ul v-else>
          <li v-for="r in shown" :key="r.key" data-testid="cust-balance-row" :data-kind="r.kind">
            <div class="cbs-what">
              <b>{{ kindLabel(r.kind) }}</b><span v-if="r.no" class="cbs-no">{{ r.no }}</span>
              <small>{{ whenText(r.at, timezone) }}<template v-if="r.by"> · {{ r.by }}</template></small>
              <small v-if="r.note">{{ r.note }}</small>
            </div>
            <div class="cbs-amt" :class="{ in: r.cash + r.bonus > 0 }">
              <b>{{ signed(r.cash + r.bonus) }}</b>
              <small v-if="r.bonus">{{ t('bf.parts', { cash: signed(r.cash), bonus: signed(r.bonus) }) }}</small>
            </div>
          </li>
        </ul>
        <p v-if="got?.rows.length" class="cbs-foot">{{ got.capped ? t('cb.recent_n', { n: got.rows.length }) : t('cb.recent') }}</p>
      </div>
    </section>
  </div>
</template>

<style scoped>
/* the order details' colours, as OrderLogSheet */
.cbs-mask { position: fixed; inset: 0; z-index: 60; display: grid; place-items: center; padding: 16px; background: rgba(30, 20, 14, .45); }
.cbs { width: min(480px, 100%); height: min(620px, calc(100vh - 32px)); display: flex; flex-direction: column; box-sizing: border-box; overflow: hidden;
  background: #fffdf9; border: 1px solid #ebe2d7; border-radius: 16px; box-shadow: 0 24px 60px rgba(40, 20, 10, .28), 0 2px 8px rgba(40, 20, 10, .08); }
.cbs:focus { outline: none; }
.cbs-head { flex: none; display: flex; align-items: flex-start; gap: 12px; padding: 18px 20px 12px; }
.cbs-head > div { flex: 1; min-width: 0; }
.cbs-head h2 { margin: 0; font-size: 18px; font-weight: 800; line-height: 1.3; }
.cbs-head p { margin: 3px 0 0; color: #7a6c62; font-size: 13px; font-variant-numeric: tabular-nums; }
.cbs-x { flex: none; width: 36px; height: 36px; border: 1px solid #ebe2d7; border-radius: 9px; background: #fff; color: var(--ink); font: inherit; font-size: 20px; line-height: 1; cursor: pointer; }
.cbs-x:focus-visible, .cbs-tabs button:focus-visible { outline: 2px solid #963c25; outline-offset: 2px; }
.cbs-sum { flex: none; display: flex; flex-wrap: wrap; align-items: baseline; gap: 2px 10px; margin: 0 20px; padding: 12px 14px; border: 1px solid #c9e6d5; border-radius: 12px;
  background: #eef8f2; color: #166345; font-size: 13px; font-weight: 650; }
.cbs-sum b { margin-inline-start: auto; font-size: 24px; font-weight: 850; line-height: 1.2; letter-spacing: -.02em; font-variant-numeric: tabular-nums; }
.cbs-sum small { flex-basis: 100%; text-align: end; font-size: 12px; font-weight: 500; }
.cbs-note { flex: none; margin: 8px 20px 0; color: #7a6c62; font-size: 12px; line-height: 1.45; }
.cbs-tabs { flex: none; display: flex; flex-wrap: wrap; gap: 6px; padding: 12px 20px 10px; border-block-end: 1px solid #f1ebe3; }
.cbs-tabs button { padding: 4px 12px; border: 1px solid #ebe2d7; border-radius: 999px; background: #fff; color: #5b4e45; font: inherit; font-size: 13px; font-weight: 600; cursor: pointer; }
.cbs-tabs button.on { border-color: #953c27; background: #953c27; color: #fff8f2; }
.cbs-body { flex: 1; min-height: 0; padding: 0 20px 20px; overflow-y: auto; overscroll-behavior: contain; }
.cbs-body .banner { margin-block-start: 14px; }
.cbs-body ul { margin: 0; padding: 0; list-style: none; }
.cbs-body li { display: flex; align-items: flex-start; gap: 14px; padding: 11px 0; border-block-end: 1px solid #f1ebe3; }
.cbs-what { flex: 1; min-width: 0; font-size: 14px; overflow-wrap: anywhere; }
.cbs-no { margin-inline-start: 8px; color: #7a6c62; font-size: 12.5px; font-variant-numeric: tabular-nums; }
.cbs-body small { display: block; margin-block-start: 2px; color: #7a6c62; font-size: 12px; line-height: 1.45; }
.cbs-amt { flex: none; max-width: 50%; text-align: end; font-variant-numeric: tabular-nums; }
.cbs-amt b { font-size: 15px; font-weight: 800; white-space: nowrap; }
.cbs-amt.in b { color: #24734a; }
.cbs-none { margin: 0; padding: 48px 0; text-align: center; color: #a3958a; font-size: 14px; }
.cbs-foot { margin: 14px 0 0; text-align: center; color: #a3958a; font-size: 12px; }
@media (max-width: 575px) {
  .cbs-mask { place-items: end stretch; padding: 0; }
  .cbs { width: 100%; height: 88dvh; border-radius: 16px 16px 0 0; border-inline: 0; border-block-end: 0; }
  .cbs-body { padding-block-end: calc(20px + env(safe-area-inset-bottom)); }
}
</style>
