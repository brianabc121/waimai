<script setup lang="ts">
// 营销 → 营销活动 (docs/STORED_VALUE_DESIGN.md §4): the store's top-up
// offers, what customers hold, this month's top-ups, and the recent ones.
import { computed, onMounted, ref } from 'vue'
import { money, t, whenText } from '../../i18n'
import { can, currentRole, session } from '../../session'
import { featureOn } from '../../features'
import { stableKey } from '../../retry'
import '../../officeStrings'
import ApproveDialog from '../ApproveDialog.vue'
import SendTo from '../chat/SendTo.vue'
import type { CardRef } from '../../cards'
import '../../cardSends'
import '../../checkout'
import CampaignEditor from './CampaignEditor.vue'
import CampaignCard from './CampaignCard.vue'
import {
  acceptStoredTerms, branchTopups, revokeTopup, setCampaignStatus, storedErr, storedOverview, tierCoupon,
  type StoredCampaign, type StoredOverview, type Topup,
} from '../../stored'

const bid = session.branchId!
const data = ref<StoredOverview | null>(null)
const topups = ref<Topup[]>([])
const error = ref(''), notice = ref('')
const editing = ref<StoredCampaign | null | undefined>(undefined)
const revoking = ref<Topup | null>(null)
// "发给顾客" (docs/CARD_MESSAGE_DESIGN.md §7.1): a running top-up tier goes out as a card.
const sendRefs = ref<CardRef[] | null>(null)
const isOwner = computed(() => currentRole()?.role === 'owner')
const cur = computed(() => data.value?.currency ?? 'PHP')
const tz = computed(() => data.value?.timezone || 'UTC')
const m = (v: number) => money(v, cur.value)

async function load() {
  error.value = ''
  try {
    data.value = await storedOverview(bid)
    topups.value = await branchTopups(bid)
  } catch (e) { error.value = storedErr(e) }
}
onMounted(load)

async function accept() {
  try { await acceptStoredTerms(bid); await load() } catch (e) { error.value = storedErr(e) }
}
async function toggle(c: StoredCampaign) {
  error.value = ''
  try { await setCampaignStatus(bid, c.id, c.status === 'active' ? 'paused' : 'active'); await load() } catch (e) { error.value = storedErr(e) }
}
// One key for undoing one top-up: asked again after a lost answer, or with
// the manager's approval, it is the same undoing, and the server answers
// with what the first try did (review 5b80f72 F03-17, B04-8).
const revokeKey = stableKey()
async function revoke(x: Topup, headers?: Record<string, string>) {
  if (!headers && !confirm(t('sv.revoke_ask'))) return
  if (!headers && !can('stored.cashout')) { revoking.value = x; return }
  error.value = ''
  try {
    await revokeTopup(bid, x.id, '', { ...headers, 'Idempotency-Key': revokeKey.for({ topup: x.id }) }); revokeKey.done()
    notice.value = t('sv.revoked'); await load()
  } catch (e) { error.value = storedErr(e) }
}
function approved(tok: string) { const x = revoking.value!; revoking.value = null; void revoke(x, { 'X-Approval': tok }) }
function saved() { editing.value = undefined; notice.value = t('sv.m.saved'); void load() }
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page" data-testid="marketing-page">
    <div class="ox-head">
      <div><h1>{{ t('mk.campaigns') }}</h1><p class="ox-sub">{{ t('sv.m.hint') }}</p></div>
      <div class="ox-acts">
        <router-link v-if="can('promo') && featureOn('promos')" class="btn" to="/merchant/promos">{{ t('promos') }} ›</router-link>
        <button data-help="mk-new" v-if="data?.enabled && data.terms_at && !data.hq && can('promo') && featureOn('stored')" class="btn primary" data-testid="mk-new" @click="editing = null">＋ {{ t('sv.m.new') }}</button>
      </div>
    </div>
    <div v-if="error" class="banner bad" data-testid="mk-error">{{ error }}</div>
    <div v-if="notice" class="banner ok" @click="notice = ''">{{ notice }}</div>

    <template v-if="data">
      <div v-if="!data.enabled" class="banner warn" data-testid="mk-off">{{ t('sv.m.off') }}</div>
      <div v-else-if="data.hq" class="ox-tip terms" data-testid="mk-hq-note"><b>{{ t('sv.m.hq_t') }}</b><p>{{ t('sv.m.hq') }}</p></div>
      <div v-else-if="!data.terms_at" class="ox-tip terms" data-testid="mk-terms">
        <b>{{ t('sv.m.terms_t') }}</b>
        <p>{{ t('sv.m.terms', { cap: m(data.cap) }) }}</p>
        <button data-help="mk-terms" v-if="isOwner" class="btn primary" data-testid="mk-terms-ok" @click="accept">{{ t('sv.m.terms_ok') }}</button>
        <span v-else class="small">{{ t('sv.m.terms_owner') }}</span>
      </div>

      <div class="ox-stats">
        <div class="ox-stat"><span class="l">{{ t('sv.m.owed') }}</span><b class="v" data-testid="mk-owed">{{ m(data.principal + data.bonus) }}</b>
          <small class="s">{{ t('sv.m.parts', { p: m(data.principal), b: m(data.bonus) }) }} · {{ t('sv.m.holders', { n: data.holders }) }}</small></div>
        <div class="ox-stat"><span class="l">{{ t('sv.m.month_in') }}</span><b class="v">{{ m(data.month_paid) }}</b>
          <small class="s">{{ t('sv.m.month_n', { n: data.month_count, b: m(data.month_given) }) }}</small></div>
        <div class="ox-stat"><span class="l">{{ t('sv.m.month_spent') }}</span><b class="v">{{ m(data.month_spent_principal + data.month_spent_bonus) }}</b>
          <small class="s">{{ t('sv.m.month_spent_s', { b: m(data.month_spent_bonus) }) }}</small></div>
      </div>

      <!-- the stores share one wallet: the head office's offers, sold here (CHAIN_DESIGN §24.18) -->
      <section v-if="data.hq" class="ox-panel" data-testid="mk-hq">
        <div class="ox-panel-h"><h2 class="grow">{{ t('sv.m.hq_campaigns') }}</h2>
          <span class="small muted">{{ t('sv.m.approve_over') }}: {{ m(data.approve_over) }}</span></div>
        <div v-if="!data.terms_at" class="ox-empty" data-testid="mk-hq-terms">{{ t('sv.m.hq_terms') }}</div>
        <div v-else-if="!data.hq_campaigns.length" class="ox-empty">{{ t('sv.m.none') }}</div>
        <CampaignCard v-for="c in data.hq_campaigns" :key="c.id" :campaign="c" :currency="cur" :timezone="tz" />
      </section>

      <section class="ox-panel">
        <div class="ox-panel-h"><h2 class="grow">{{ t(data.hq ? 'sv.m.own' : 'sv.m.campaigns') }}</h2>
          <span v-if="!data.hq" class="small muted">{{ t('sv.m.approve_over') }}: {{ m(data.approve_over) }}</span></div>
        <div v-if="!data.campaigns.length" class="ox-empty">{{ t('sv.m.none') }}</div>
        <CampaignCard v-for="c in data.campaigns" :key="c.id" :campaign="c" :currency="cur" :timezone="tz" :send="!data.hq && can('chat.reply')"
          @send="id => sendRefs = [{ k: 'tier', id }]">
          <template v-if="can('promo') && !data.hq">
            <button v-if="featureOn('stored')" class="btn small" data-testid="mk-edit" @click="editing = c">{{ t('sv.m.edit') }}</button>
            <button v-if="c.state !== 'ended' && (c.status === 'active' || featureOn('stored'))" class="btn small" data-testid="mk-toggle" @click="toggle(c)">{{ t(c.status === 'active' ? 'sv.m.pause' : 'sv.m.resume') }}</button>
          </template>
        </CampaignCard>
        <p class="small muted" style="margin:10px 0 0">{{ t('sv.m.promos') }}</p>
      </section>

      <section class="ox-panel">
        <div class="ox-panel-h"><h2 class="grow">{{ t('sv.m.topups') }}</h2>
          <router-link v-if="can('stored.topup')" class="btn small" to="/merchant/order/topup">{{ t('sv.desk') }} ›</router-link></div>
        <div v-if="!topups.length" class="ox-empty">—</div>
        <div v-else class="ox-scroll">
          <table class="data">
            <thead><tr><th>{{ t('sv.c.time') }}</th><th>{{ t('sv.c.customer') }}</th><th class="num">{{ t('sv.c.pay') }}</th><th class="num">{{ t('sv.c.bonus') }}</th>
              <th>{{ t('sv.c.way') }}</th><th>{{ t('sv.c.by') }}</th><th>{{ t('sv.c.status') }}</th><th></th></tr></thead>
            <tbody>
              <tr v-for="x in topups" :key="x.id" data-testid="mk-topup">
                <td class="small">{{ whenText(x.paid_at ?? x.created_at) }}</td>
                <td>{{ x.phone }}<div v-if="x.brand_name" class="small muted">{{ x.brand_name }}</div></td>
                <td class="num"><span class="ox-money">{{ m(x.pay) }}</span></td>
                <td class="num">{{ m(x.bonus) }}<div v-if="x.coupon_qty" class="small muted">{{ tierCoupon(x, cur) }}</div></td>
                <td>{{ x.pay_type ? (x.pay_type === 'online' ? x.pay_method : t('ck.pt.' + x.pay_type)) : '' }}</td>
                <td>{{ x.received_by }}</td>
                <td><span class="tag" :class="x.status === 'paid' ? 'ok' : x.status === 'pending' ? 'gold' : 'off'">{{ t('sv.ts.' + x.status) }}</span></td>
                <td class="right"><button v-if="x.revocable" class="btn small" data-testid="mk-revoke" @click="revoke(x)">{{ !can('stored.cashout') ? '🔒 ' : '' }}{{ t('sv.revoke') }}</button></td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>
    </template>
  </div>
  <CampaignEditor v-if="editing !== undefined && data" :branch-id="bid" :currency="cur" :timezone="tz" :campaign="editing" :is-owner="isOwner"
    :approve-over="data.approve_over" @saved="saved" @close="editing = undefined" />
  <SendTo v-if="sendRefs" :bid="bid" :refs="sendRefs" @close="sendRefs = null" />
  <ApproveDialog v-if="revoking" :branch-id="bid" perm="stored.cashout" :what="t('sv.revoke_what')" @approved="approved" @close="revoking = null" />
  </div>
</template>

<style scoped>
.terms { display: grid; gap: 8px; justify-items: start; }
.terms p { margin: 0; line-height: 1.6; }
.tag.ok { background: #e3f4ea; color: #18794e; } .tag.gold { background: #fbe7b3; color: #7a3e00; } .tag.off { background: #eee; color: #666; }
</style>
