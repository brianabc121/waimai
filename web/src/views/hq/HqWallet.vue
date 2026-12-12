<script setup lang="ts">
// The chain's one wallet (docs/CHAIN_DESIGN.md §9.2, §24.17): per currency,
// whether the stores keep customers' balances apart or share one wallet.
// Putting them together moves every customer's balances into the shared
// wallet (B-S40) and cannot be split back; going back is only for a shared
// wallet nobody holds anything in.
import { computed, onMounted, ref } from 'vue'
import { get, newKey, post } from '../../api'
import { money, t } from '../../i18n'
import { currentHQ, hqCan, session } from '../../session'
import { hqErr } from '../../hqMenu'
import { mark, markColor } from '../../hq'
import type { HQWallet, HQWalletCurrency, HQWalletMove } from '../../hqWallet'
import '../../hqWallet'

const hq = computed(() => currentHQ()!)
const base = computed(() => `/hq/${hq.value.merchant_id}`)
const may = computed(() => hqCan('hq.wallet') && !session.user?.is_platform_admin)
const data = ref<HQWallet | null>(null)
const error = ref(''), notice = ref('')
async function load() {
  error.value = ''
  try { data.value = await get<HQWallet>(`${base.value}/wallet`) } catch (e) { error.value = hqErr(e) }
}
onMounted(load)

// what the stores' own books hold, before they are put together
const held = (c: HQWalletCurrency) => ({ n: c.holders, amt: c.stores.reduce((a, s) => a + s.credit + s.principal + s.bonus, 0) })
const dateTime = (iso: string) => new Date(iso).toLocaleString(undefined, { year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' })

// the change being confirmed, and its key: asked again after a lost answer it is the same change
const asking = ref<{ c: HQWalletCurrency; mode: 'store' | 'chain'; key: string } | null>(null)
const busy = ref(false)
function ask(c: HQWalletCurrency, mode: 'store' | 'chain') { asking.value = { c, mode, key: newKey() } }
async function confirm() {
  const a = asking.value
  if (!a) return
  busy.value = true
  error.value = ''; notice.value = ''
  try {
    const m = await post<HQWalletMove>(`${base.value}/wallet`, { currency: a.c.currency, mode: a.mode }, { 'Idempotency-Key': a.key })
    notice.value = a.mode === 'chain' ? t('ls.wl.done_chain', { n: m.customers, amt: money(m.moved, a.c.currency) }) : t('ls.wl.done_store')
    asking.value = null
    await load()
  } catch (e) { error.value = hqErr(e) } finally { busy.value = false }
}
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page" data-testid="hq-wallet">
    <div class="ox-head">
      <div><h1>{{ t('ls.wl.title') }}</h1><p class="ox-sub">{{ t('ls.wl.sub') }}</p></div>
    </div>
    <div v-if="error" class="banner bad" data-testid="hq-wallet-error">{{ error }}</div>
    <div v-if="notice" class="banner ok" data-testid="hq-wallet-notice">{{ notice }}</div>

    <section v-for="c in data?.currencies ?? []" :key="c.currency" class="ox-panel flush" :data-currency="c.currency" data-testid="hq-wallet-cur">
      <div class="ox-panel-h wl-h">
        <h2>{{ t('ls.wl.cur', { cur: c.currency, n: c.stores.length }) }}
          <span class="tag ox-pill" :class="c.mode === 'chain' ? 'ok' : ''" data-testid="hq-wallet-mode">{{ t('ls.wl.mode.' + c.mode) }}</span></h2>
        <template v-if="may">
          <button v-if="c.mode === 'store'" class="btn primary small" data-testid="hq-wallet-to-chain" :disabled="!!c.blocked || c.stores.length < 2"
            @click="ask(c, 'chain')">{{ t('ls.wl.to_chain') }}</button>
          <button v-else class="btn small" data-testid="hq-wallet-to-store" :disabled="!!c.blocked" @click="ask(c, 'store')">{{ t('ls.wl.to_store') }}</button>
        </template>
      </div>
      <div class="wl-body">
        <p class="small">{{ t(c.mode === 'chain' ? 'ls.wl.chain_hint' : 'ls.wl.store_hint') }}</p>
        <p v-if="c.blocked" class="banner warn small" data-testid="hq-wallet-blocked">{{ t('ls.wl.b.' + c.blocked) }}</p>
        <p v-if="!may" class="muted small">{{ t('ls.wl.boss_only') }}</p>

        <div v-if="c.mode === 'chain'" class="wl-tiles" data-testid="hq-wallet-shared">
          <div><small>{{ t('ls.wl.c.customers') }}</small><b>{{ c.customers }}</b></div>
          <div><small>{{ t('ls.wl.c.credit') }}</small><b>{{ money(c.credit, c.currency) }}</b></div>
          <div><small>{{ t('ls.wl.c.principal') }}</small><b>{{ money(c.principal, c.currency) }}</b></div>
          <div><small>{{ t('ls.wl.c.bonus') }}</small><b class="gold">{{ money(c.bonus, c.currency) }}</b></div>
        </div>
        <div v-else class="ox-scroll">
          <table class="data" data-testid="hq-wallet-stores">
            <thead><tr><th>{{ t('ls.wl.c.store') }}</th><th class="num">{{ t('ls.wl.c.customers') }}</th><th class="num">{{ t('ls.wl.c.credit') }}</th>
              <th class="num">{{ t('ls.wl.c.principal') }}</th><th class="num">{{ t('ls.wl.c.bonus') }}</th></tr></thead>
            <tbody>
              <tr v-for="s in c.stores" :key="s.branch_id" :data-store="s.branch_id">
                <td><span class="mk tiny" :style="{ background: markColor(s.branch_id) }">{{ mark(s.name) }}</span> {{ s.name }}
                  <span v-if="s.parcel" class="ox-tag">{{ t('ls.wl.parcel') }}</span><span v-if="s.frozen" class="ox-tag bad">{{ t('ls.wl.frozen') }}</span></td>
                <td class="num">{{ s.customers }}</td><td class="num">{{ money(s.credit, c.currency) }}</td>
                <td class="num">{{ money(s.principal, c.currency) }}</td><td class="num">{{ money(s.bonus, c.currency) }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <p class="muted small">{{ t('ls.wl.packs_note') }}</p>

        <h3 class="wl-sub">{{ t('ls.wl.moves') }}</h3>
        <div class="ox-scroll">
          <table class="data" data-testid="hq-wallet-moves">
            <thead><tr><th>{{ t('ls.wl.m.at') }}</th><th>{{ t('ls.wl.m.mode') }}</th><th class="num">{{ t('ls.wl.m.customers') }}</th>
              <th class="num">{{ t('ls.wl.m.moved') }}</th><th>{{ t('ls.wl.m.by') }}</th></tr></thead>
            <tbody>
              <tr v-if="!c.moves.length"><td colspan="5" class="ox-empty">{{ t('ls.wl.m.none') }}</td></tr>
              <tr v-for="m in c.moves" :key="m.id"><td class="nowrap small">{{ dateTime(m.at) }}</td><td>{{ t('ls.wl.mode.' + m.mode) }}</td>
                <td class="num">{{ m.mode === 'chain' ? m.customers : '—' }}</td><td class="num">{{ m.mode === 'chain' ? money(m.moved, c.currency) : '—' }}</td>
                <td>{{ m.by }}</td></tr>
            </tbody>
          </table>
        </div>
      </div>
    </section>

    <div v-if="asking" class="ckdesk-mask" data-testid="hq-wallet-confirm" @click.self="asking = null">
      <aside class="ckdesk hq-drawer">
        <div class="row between ckdesk-h"><b>{{ t(asking.mode === 'chain' ? 'ls.wl.confirm_chain' : 'ls.wl.to_store') }}</b>
          <button class="btn link" :aria-label="t('close')" @click="asking = null">×</button></div>
        <div class="stack hq-form">
          <ol v-if="asking.mode === 'chain'" class="wl-ol small">
            <li>{{ t('ls.wl.confirm_chain_1', { n: held(asking.c).n, amt: money(held(asking.c).amt, asking.c.currency) }) }}</li>
            <li>{{ t('ls.wl.confirm_chain_2', { cur: asking.c.currency }) }}</li>
            <li><b>{{ t('ls.wl.confirm_chain_3') }}</b></li>
          </ol>
          <p v-else class="small">{{ t('ls.wl.confirm_store') }}</p>
          <div class="row between">
            <button class="btn" @click="asking = null">{{ t('cancel') }}</button>
            <button class="btn primary" data-testid="hq-wallet-confirm-go" :disabled="busy" @click="confirm">
              {{ t(asking.mode === 'chain' ? 'ls.wl.do_chain' : 'ls.wl.do_store') }}</button>
          </div>
        </div>
      </aside>
    </div>
  </div>
  </div>
</template>

<style scoped>
.wl-h { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding: 14px 16px 0; margin-bottom: 0; }
.wl-h h2 { display: flex; align-items: center; gap: 8px; }
.wl-body { display: grid; gap: 10px; padding: 12px 16px 16px; }
.wl-body p { margin: 0; }
.wl-tiles { display: grid; grid-template-columns: repeat(auto-fit, minmax(140px, 1fr)); gap: 8px; }
.wl-tiles div { display: grid; gap: 2px; padding: 10px 12px; border-radius: 10px; background: #faf5ec; }
.wl-tiles small { color: var(--muted); font-size: 12px; }
.wl-tiles b { font-size: 18px; font-weight: 600; font-variant-numeric: tabular-nums; }
.gold { color: #a86a12; }
.wl-sub { margin: 6px 0 0; font-size: 14px; }
.mk.tiny { display: inline-grid; place-items: center; width: 20px; height: 20px; border-radius: 6px; color: #fff; font-size: 11px; vertical-align: middle; }
.wl-ol { margin: 0; padding-inline-start: 18px; display: grid; gap: 8px; }
</style>
