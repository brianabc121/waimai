<script setup lang="ts">
// The store's page of store balances (docs/REFUND_BALANCE_DESIGN.md §8.2):
// what customers hold here, every change, the patterns worth a look, the
// owner's limits, and taking back a refund the store then paid in cash.
import { computed, onMounted, reactive, ref } from 'vue'
import { branchCredit, creditErr, revokeCredit, saveCreditLimits, type BranchCredit, type CreditAlert } from '../credit'
import { latest, stableKey } from '../retry'
import { amountMinor } from '../amountText'
import { money, t, toMajor, whenText } from '../i18n'
import { currentRole, session } from '../session'
import '../officeStrings'
import '../stored'
import StoredPanel from './marketing/StoredPanel.vue'
import WalletLedger from './WalletLedger.vue'
import WalletDays from './WalletDays.vue'
import '../walletLedger'
import '../hqWallet'
import '../deskCredit'
import '../voids'

const data = ref<BranchCredit | null>(null)
const error = ref('')
const notice = ref('')
const tab = ref<'entries' | 'holders' | 'stored' | 'ledger' | 'days'>('entries')
// Empty at first: the server picks the last 30 days in the store's time
// (the browser's UTC date would leave out the store's today after 4 PM UTC).
const f = reactive({ from: '', to: '' })
const lim = reactive({ over: '', daily: '', auto: '' })
const isOwner = computed(() => currentRole()?.role === 'owner')
const cur = computed(() => data.value?.currency)
const busy = ref(0)

// The limits' boxes are filled when the page opens and after they are
// saved; looking at other days, or taking a refund back, leaves what the
// owner is typing (review 5b80f72 F01-10: every load wrote the saved limits
// over it).
let limitsShown = false
const turn = latest()
async function load() {
  const mine = turn.next()
  error.value = ''
  try {
    const d = await branchCredit(session.branchId!, { from: f.from, to: f.to })
    if (!mine()) return
    data.value = d
    f.from = d.from; f.to = d.to
    if (!limitsShown) { lim.over = String(toMajor(d.approve_over)); lim.daily = String(toMajor(d.daily_limit)); lim.auto = String(toMajor(d.auto_max ?? 0)); limitsShown = true }
  } catch (e) { if (mine()) error.value = creditErr(e) }
}
onMounted(load)

// one key per refund until it is changed: a retry after a lost answer is the same change
const revokeKeys = stableKey()
async function revoke(refundID: number) {
  if (!confirm(t('sc.p.revoke_ask'))) return
  busy.value = refundID; error.value = ''
  try {
    await revokeCredit(refundID, revokeKeys.for({ refund: refundID })); revokeKeys.done()
    notice.value = t('sc.p.revoked_ok'); await load()
  } catch (e) { error.value = creditErr(e) }
  busy.value = 0
}
async function saveLimits() {
  error.value = ''; notice.value = ''
  // "5oo" is no limit to save: it went out as null, and the server took it for 0
  const over = amountMinor(lim.over), daily = amountMinor(lim.daily), auto = amountMinor(lim.auto)
  if (over === null || daily === null || auto === null) { error.value = t('sc.p.limit_bad'); return }
  try {
    await saveCreditLimits(session.branchId!, over, daily, auto)
    lim.over = String(toMajor(over)); lim.daily = String(toMajor(daily)); lim.auto = String(toMajor(auto))
    if (data.value) { data.value.approve_over = over; data.value.daily_limit = daily; data.value.auto_max = auto }
    notice.value = t('sc.p.saved')
  } catch (e) { error.value = creditErr(e) }
}
function alertText(a: CreditAlert) {
  return t('sc.p.a.' + a.kind, { p: a.phone ?? '', n: a.count ?? 0, no: a.public_no ?? '', by: a.by ?? '', s: money(a.amount ?? 0, cur.value) })
}
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page" data-testid="credit-page">
    <div class="ox-head">
      <div><h1>{{ t('sc.p.title') }}</h1><p class="ox-sub">{{ t('sc.p.hint') }}</p></div>
      <div class="ox-acts">
        <label class="field inline"><span>{{ t('sc.p.from') }}</span><input v-model="f.from" type="date" @change="load" /></label>
        <label class="field inline"><span>{{ t('sc.p.to') }}</span><input v-model="f.to" type="date" @change="load" /></label>
      </div>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="notice" class="banner ok" @click="notice = ''">{{ notice }}</div>
    <div v-if="data?.chain" class="banner info" data-testid="credit-chain">{{ t('ls.wl.banner', { chain: data.chain.name, n: data.chain.stores }) }}</div>

    <div v-if="data" class="ox-stats">
      <div class="ox-stat"><span class="l">{{ t('sc.p.owed') }}</span><b class="v" data-testid="credit-owed">{{ money(data.owed, cur) }}</b>
        <span class="s">{{ t('sc.p.customers', { n: data.customers }) }}</span></div>
      <div class="ox-stat"><span class="l">{{ t('sc.p.in') }}</span><b class="v">{{ money(data.in, cur) }}</b></div>
      <div class="ox-stat"><span class="l">{{ t('sc.p.used') }}</span><b class="v">{{ money(data.used, cur) }}</b></div>
      <div class="ox-stat"><span class="l">{{ t('sc.p.revoked') }}</span><b class="v">{{ money(data.revoked, cur) }}</b></div>
    </div>

    <div v-if="data?.alerts.length" class="banner warn" data-testid="credit-alerts">
      <b>{{ t('sc.p.alerts') }}</b>
      <div v-for="(a, i) in data.alerts" :key="i" class="small">· {{ alertText(a) }}</div>
    </div>

    <div v-if="data" class="ox-body">
      <aside class="ox-rail">
        <div class="ox-rail-list">
          <button class="ox-cat" :class="{ on: tab === 'entries' }" @click="tab = 'entries'"><span class="nm">{{ t('sc.p.entries') }}</span><span class="n">{{ data.entries.length }}</span></button>
          <button class="ox-cat" :class="{ on: tab === 'holders' }" @click="tab = 'holders'"><span class="nm">{{ t('sc.p.holders') }}</span><span class="n">{{ data.holders.length }}</span></button>
          <button class="ox-cat" :class="{ on: tab === 'stored' }" data-testid="credit-tab-stored" @click="tab = 'stored'"><span class="nm">{{ t('sv.p.tab') }}</span></button>
          <button class="ox-cat" :class="{ on: tab === 'ledger' }" data-testid="credit-tab-ledger" @click="tab = 'ledger'"><span class="nm">{{ t('wl.tab') }}</span></button>
          <button class="ox-cat" :class="{ on: tab === 'days' }" data-testid="credit-tab-days" @click="tab = 'days'"><span class="nm">{{ t('wl.days') }}</span></button>
        </div>
        <div class="limits">
          <div class="ox-rail-h">{{ t('sc.p.limits') }}</div>
          <label class="field"><span>{{ t('sc.p.approve_over') }}</span><input v-model="lim.over" inputmode="decimal" :disabled="!isOwner" data-testid="credit-over" /></label>
          <label class="field"><span>{{ t('sc.p.daily_limit') }}</span><input v-model="lim.daily" inputmode="decimal" :disabled="!isOwner" data-testid="credit-daily" /></label>
          <label class="field"><span>{{ t('bf.p.auto_max') }}</span><input v-model="lim.auto" inputmode="decimal" :disabled="!isOwner" data-testid="credit-auto-max" />
            <small class="muted">{{ t('bf.p.auto_max_hint') }}</small></label>
          <button v-if="isOwner" class="btn primary" data-testid="credit-limits-save" @click="saveLimits">{{ t('sc.p.save') }}</button>
        </div>
      </aside>
      <section class="ox-panel">
        <template v-if="tab === 'entries'">
          <div v-if="!data.entries.length" class="ox-empty">{{ t('sc.p.none') }}</div>
          <div v-else class="ox-scroll">
            <table class="data">
              <thead><tr><th></th><th>{{ t('sc.p.customer') }}</th><th>{{ t('order_no') }}</th><th>{{ t('sc.p.staff') }}</th><th class="num">{{ t('vd.r.amount') }}</th><th class="num">{{ t('sc.p.balance') }}</th><th></th></tr></thead>
              <tbody>
                <tr v-for="e in data.entries" :key="e.id" data-testid="credit-row">
                  <td><b>{{ t('sc.k.' + e.kind) }}</b><div class="muted small">{{ whenText(e.at) }}</div></td>
                  <td>{{ e.phone }}</td>
                  <td><span class="ox-code">{{ e.public_no }}</span><div v-if="e.brand_name" class="muted small">{{ e.brand_name }}</div></td>
                  <td>{{ e.by }}<div v-if="e.note" class="muted small">{{ e.note }}</div></td>
                  <td class="num"><span class="ox-money" :class="e.amount > 0 ? 'in' : 'out'">{{ e.amount > 0 ? '+' : '−' }}{{ money(Math.abs(e.amount), cur) }}</span></td>
                  <td class="num"><span class="ox-money">{{ money(e.balance, cur) }}</span></td>
                  <td class="right"><button v-if="e.revocable" class="btn small" :disabled="busy === e.refund_id" data-testid="credit-revoke" @click="revoke(e.refund_id)">{{ t('sc.p.revoke') }}</button></td>
                </tr>
              </tbody>
            </table>
          </div>
        </template>
        <StoredPanel v-else-if="tab === 'stored'" />
        <WalletLedger v-else-if="tab === 'ledger'" :branch="session.branchId" />
        <WalletDays v-else-if="tab === 'days'" :branch="session.branchId" />
        <template v-else>
          <div v-if="!data.holders.length" class="ox-empty">{{ t('sc.p.none') }}</div>
          <div v-else class="ox-scroll">
            <table class="data">
              <thead><tr><th>{{ t('sc.p.customer') }}</th><th class="num">{{ t('sc.p.balance') }}</th><th></th></tr></thead>
              <tbody>
                <tr v-for="h in data.holders" :key="h.customer_id" data-testid="credit-holder">
                  <td>{{ h.phone }}<div class="muted small">{{ whenText(h.since) }}</div></td>
                  <td class="num"><span class="ox-money">{{ money(h.balance, cur) }}</span></td>
                  <td class="right"><span v-if="h.frozen" class="tag">{{ t('sc.p.frozen') }}</span></td>
                </tr>
              </tbody>
            </table>
          </div>
        </template>
      </section>
    </div>
  </div>
  </div>
</template>

<style scoped>
.limits { display: flex; flex-direction: column; gap: 8px; margin-top: 14px; padding: 0 4px; }
.field.inline { display: inline-flex; align-items: center; gap: 6px; margin: 0; }
.ox-money.in { color: var(--brand-dark, #0a7); }
</style>
