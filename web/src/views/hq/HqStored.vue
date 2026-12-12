<script setup lang="ts">
// 市场营销 → 储值方案 (docs/CHAIN_DESIGN.md §9.2, §24.18; rule W52): for a
// currency whose stores share one wallet, the head office sets the top-up
// offers every store sells; the boss turns stored value on for the chain
// first. A currency whose stores keep their own wallets is told so.
import { computed, onMounted, ref } from 'vue'
import { get, post } from '../../api'
import { money, t } from '../../i18n'
import { currentHQ, hqCan, session } from '../../session'
import { hqErr } from '../../hqMenu'
import { mark, markColor } from '../../hq'
import { storedErr, type StoredCampaign } from '../../stored'
import type { HQStored, HQStoredCurrency } from '../../hqStored'
import '../../hqStored'
import '../../hqWallet'
import CampaignCard from '../marketing/CampaignCard.vue'
import CampaignEditor from '../marketing/CampaignEditor.vue'

const hq = computed(() => currentHQ()!)
const base = computed(() => `/hq/${hq.value.merchant_id}`)
const platform = computed(() => !!session.user?.is_platform_admin)
const may = computed(() => hqCan('hq.promos') && !platform.value)
const boss = computed(() => hq.value.role === 'boss' && !platform.value)
const data = ref<HQStored | null>(null)
const error = ref(''), notice = ref('')
// the head office's words first, then the stored value ones
const err = (e: unknown) => { const s = hqErr(e); return s === (e as Error).message ? storedErr(e) : s }
async function load() {
  error.value = ''
  try { data.value = await get<HQStored>(`${base.value}/stored`) } catch (e) { error.value = err(e) }
}
onMounted(load)

async function accept(c: HQStoredCurrency) {
  error.value = ''
  try { await post(`${base.value}/stored/terms`, { currency: c.currency }); await load() } catch (e) { error.value = err(e) }
}
async function toggle(c: StoredCampaign) {
  error.value = ''
  try { await post(`${base.value}/stored-campaigns/${c.id}/status`, { status: c.status === 'active' ? 'paused' : 'active' }); await load() }
  catch (e) { error.value = err(e) }
}
const editing = ref<{ cur: HQStoredCurrency; campaign: StoredCampaign | null } | null>(null)
function saved() { editing.value = null; notice.value = t('sv.m.saved'); void load() }
const writable = (c: HQStoredCurrency) => may.value && c.mode === 'chain' && c.enabled && !!c.terms_at
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page" data-testid="hq-stored">
    <div class="ox-head">
      <div><h1>{{ t('ls.hs.title') }}</h1><p class="ox-sub">{{ t('ls.hs.sub') }}</p></div>
    </div>
    <div v-if="error" class="banner bad" data-testid="hq-stored-error">{{ error }}</div>
    <div v-if="notice" class="banner ok" @click="notice = ''">{{ notice }}</div>

    <section v-for="c in data?.currencies ?? []" :key="c.currency" class="ox-panel flush" :data-currency="c.currency" data-testid="hq-stored-cur">
      <div class="ox-panel-h hs-h">
        <h2>{{ t('ls.hs.cur', { cur: c.currency, n: c.stores }) }}
          <span class="tag ox-pill" :class="c.mode === 'chain' ? 'ok' : ''" data-testid="hq-stored-mode">{{ t('ls.wl.mode.' + c.mode) }}</span></h2>
        <button v-if="writable(c)" class="btn primary small" data-testid="hq-stored-new" @click="editing = { cur: c, campaign: null }">＋ {{ t('ls.hs.new') }}</button>
      </div>
      <div class="hs-body">
        <template v-if="c.mode === 'store'">
          <p class="small" data-testid="hq-stored-store-mode">{{ t('ls.hs.store_mode') }}</p>
          <router-link v-if="hqCan('hq.wallet')" class="btn small" to="/hq/wallet">{{ t('ls.hs.to_wallet') }} ›</router-link>
        </template>
        <div v-else-if="!c.enabled" class="banner warn small">{{ t('sv.m.off') }}</div>
        <div v-else-if="!c.terms_at" class="ox-tip hs-terms" data-testid="hq-stored-terms">
          <b>{{ t('ls.hs.terms_t') }}</b>
          <p>{{ t('ls.hs.terms', { cap: money(c.cap, c.currency) }) }}</p>
          <button v-if="boss" class="btn primary" data-testid="hq-stored-terms-ok" @click="accept(c)">{{ t('ls.hs.terms_ok') }}</button>
          <span v-else class="small muted">{{ t('ls.hs.terms_boss') }}</span>
        </div>
        <div v-else-if="!c.campaigns.length" class="ox-empty" data-testid="hq-stored-none">{{ t('ls.hs.none') }}</div>

        <CampaignCard v-for="x in c.campaigns" :key="x.id" :campaign="x" :currency="c.currency" :timezone="c.timezone">
          <template v-if="may && c.mode === 'chain'">
            <button class="btn small" data-testid="hq-stored-edit" @click="editing = { cur: c, campaign: x }">{{ t('sv.m.edit') }}</button>
            <button v-if="x.state !== 'ended'" class="btn small" data-testid="hq-stored-toggle" @click="toggle(x)">{{ t(x.status === 'active' ? 'sv.m.pause' : 'sv.m.resume') }}</button>
          </template>
        </CampaignCard>
        <p v-if="c.mode === 'chain' && c.campaigns.length" class="small muted">{{ t('ls.hs.limits_all') }}</p>

        <template v-if="c.by_store.length">
          <h3 class="hs-sub">{{ t('ls.hs.by_store') }}</h3>
          <div class="ox-scroll">
            <table class="data" data-testid="hq-stored-by-store">
              <thead><tr><th>{{ t('ls.hs.c.store') }}</th><th class="num">{{ t('ls.hs.c.count') }}</th><th class="num">{{ t('ls.hs.c.paid') }}</th>
                <th class="num">{{ t('ls.hs.c.given') }}</th></tr></thead>
              <tbody>
                <tr v-for="s in c.by_store" :key="s.branch_id" :data-store="s.branch_id">
                  <td><span class="mk tiny" :style="{ background: markColor(s.branch_id) }">{{ mark(s.name) }}</span> {{ s.name }}</td>
                  <td class="num">{{ s.count }}</td><td class="num">{{ money(s.paid, c.currency) }}</td><td class="num">{{ money(s.given, c.currency) }}</td>
                </tr>
              </tbody>
            </table>
          </div>
        </template>
      </div>
    </section>
  </div>
  <CampaignEditor v-if="editing" :branch-id="0" :currency="editing.cur.currency" :timezone="editing.cur.timezone" :campaign="editing.campaign"
    :is-owner="false" :approve-over="0" :hq="{ mid: hq.merchant_id, err }" @saved="saved" @close="editing = null" />
  </div>
</template>

<style scoped>
.hs-h { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding: 14px 16px 0; margin-bottom: 0; }
.hs-h h2 { display: flex; align-items: center; gap: 8px; }
.hs-body { display: grid; gap: 10px; padding: 12px 16px 16px; }
.hs-body p { margin: 0; }
.hs-body > .btn { justify-self: start; }
.hs-terms { display: grid; gap: 8px; justify-items: start; }
.hs-terms p { line-height: 1.6; }
.hs-sub { margin: 6px 0 0; font-size: 14px; }
.mk.tiny { display: inline-grid; place-items: center; width: 20px; height: 20px; border-radius: 6px; color: #fff; font-size: 11px; vertical-align: middle; }
</style>
