<script setup lang="ts">
// 发福利 (docs/CUSTOMER_GROUP_DESIGN.md §10, mockup 08): the joining gift of
// the brand, a group coupon, a rush, a poll and a pre-order relay, each a tab; which groups it
// goes to, each with the offers it may still get today; a check before it
// goes (every group must be able to take it); what customers will see on the
// right; and every perk below with how it went, a relay with its orders.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { brandsHere, multiBrand, useBrandPick } from '../../brands'
import { clientId, deskGroups, deskPerks, endGroupPerk, groupError, groupGift, postPollResult, relayOrders, saveGroupGift, sendGroupPerk, GIFT_KINDS,
  type GroupDesk, type GroupGift, type PerkCheck, type PerkView, type RelayLine } from '../../groups'
import { ApiError } from '../../api'
import { money, t, toMajor, toMinor } from '../../i18n'
import { session } from '../../session'
import '../../officeStrings'
import BrandSeg from '../brands/BrandSeg.vue'
import PerkCard from './PerkCard.vue'
import PerkForm from './PerkForm.vue'
import { newDraft, perkIn, preview } from './perkDraft'
import { checkLine, offerLine, perkLine, whyNot } from './perkWords'
import './deskStrings'

const route = useRoute(), router = useRouter()
const bid = session.branchId!
type Tab = 'gift' | 'coupon' | 'rush' | 'poll' | 'relay'
const TABS: Tab[] = ['gift', 'coupon', 'rush', 'poll', 'relay']
const tab = ref<Tab>(TABS.includes(route.query.tab as Tab) ? route.query.tab as Tab : 'coupon')
watch(tab, v => { checks.value = []; void router.replace({ query: { ...route.query, tab: v } }) })
const { pick: brand } = useBrandPick('groups-perks', brandsHere)
const error = ref(''), note = ref('')

// ---- the groups and the brand's gift ----
const desk = ref<GroupDesk | null>(null)
const groups = computed(() => (desk.value?.groups ?? []).filter(g => g.status === 'active' && (!brand.value || g.brand_id === brand.value)))
const chosen = ref<number[]>([])
const gift = ref<GroupGift | null>(null)
const cur = computed(() => gift.value?.currency ?? '')
async function load() {
  error.value = ''
  try {
    desk.value = await deskGroups(bid)
    const g = Number(route.query.g) || 0, from = desk.value.groups.find(x => x.id === g)
    if (from && from.brand_id !== brand.value && brandsHere().some(b => b.id === from.brand_id)) brand.value = from.brand_id
    chosen.value = toStart()
    await Promise.all([loadGift(), loadPerks()])
  } catch (e) { error.value = groupError(e) }
}
// The groups ticked to start with: the one group this page was opened for
// (?g=), when it is one of the brand shown; else all of the brand's that can
// still be sent something today. The same on opening the page and on changing
// the brand: opened for a group of another brand, the brand changes to that
// group's, which used to tick every group of the brand, the ones that cannot
// take another perk today too (review 5b80f72 F10b-2).
function toStart(): number[] {
  const from = groups.value.find(x => x.id === (Number(route.query.g) || 0))
  return from ? [from.id] : groups.value.filter(x => !x.offers?.why).map(x => x.id)
}
onMounted(load)
watch(brand, () => { chosen.value = toStart(); void loadGift(); void loadPerks() })

// ---- the joining gift (§10.1) ----
const gf = reactive({ on: false, kind: 'store_free' as GroupGift['kind'], value: 20, threshold: 0, days: 7, total: '' as number | '' })
// A gift saved with a value of 0 is free delivery (store_delivery, 0): it
// reads 0, not the 20 an unset gift starts with (review 5b80f72 F10b-3: it
// came back as 20, and the next save made it "20 off the delivery fee").
async function loadGift() {
  try {
    const g = gift.value = await groupGift(bid, brand.value)
    Object.assign(gf, { on: g.on, kind: g.kind || 'store_free', value: g.kind ? toMajor(g.value) : 20, threshold: toMajor(g.threshold), days: g.valid_days || 7, total: g.total ?? '' })
  } catch (e) { error.value = groupError(e) }
}
async function saveGift() {
  note.value = ''; error.value = ''
  try {
    await saveGroupGift(bid, { brand_id: brand.value, on: gf.on, kind: gf.kind, value: toMinor(gf.value), threshold: gf.kind === 'store_free' ? 0 : toMinor(gf.threshold),
      valid_days: Number(gf.days), total: gf.total === '' ? null : Number(gf.total) })
    note.value = t('grpd.pk.gift_saved')
    await loadGift()
  } catch (e) { error.value = groupError(e) }
}

// ---- a perk ----
// the relay's times are on the store's clock (review 5b80f72 F10b-13): the
// two the form starts with move to it once the store's time zone is known
const tz = computed(() => desk.value?.timezone || undefined)
const f = ref(newDraft())
watch(tz, (now, was) => {
  const before = newDraft(was)
  if (f.value.ends === before.ends && f.value.serve === before.serve) { const d = newDraft(now); f.value.ends = d.ends; f.value.serve = d.serve }
})
const kind = computed(() => tab.value === 'gift' ? 'coupon' : tab.value)
const checks = ref<PerkCheck[]>([])
const busy = ref(false)
let key = clientId()
const input = () => perkIn(kind.value, f.value, brand.value, chosen.value, tz.value)
function refusal(e: unknown) {
  if (e instanceof ApiError && e.code === 'GROUP_PERK_BLOCKED') {
    checks.value = ((e.details ?? {}) as { checks?: PerkCheck[] }).checks ?? []
    return t('grpd.pk.blocked')
  }
  return groupError(e)
}
async function check() {
  error.value = ''; note.value = ''
  try { checks.value = (await sendGroupPerk(bid, { ...input(), dry_run: true })).checks } catch (e) { error.value = refusal(e) }
}
async function send() {
  if (busy.value || !chosen.value.length) return
  error.value = ''; note.value = ''; busy.value = true
  try {
    const out = await sendGroupPerk(bid, input(), key)
    checks.value = out.checks ?? []
    note.value = t('grpd.pk.sent', { n: out.sent.length })
    key = clientId(); f.value = newDraft(tz.value)
    await Promise.all([loadPerks(), deskGroups(bid).then(d => { desk.value = d })])
  } catch (e) { error.value = refusal(e) } finally { busy.value = false }
}
const allOk = computed(() => checks.value.length > 0 && checks.value.every(c => c.ok))
// a check is of what was checked: another brand, other groups or another
// field and it is gone (the send's own answer stays: review 5b80f72 F10b-15)
watch([brand, chosen, f], () => { if (!busy.value) checks.value = [] }, { deep: true })
function schedule() {
  try { sessionStorage.setItem('group-perk-draft', JSON.stringify({ kind: kind.value, draft: f.value, groups: chosen.value, brand: brand.value })) } catch { /* private window */ }
  void router.push({ path: '/merchant/groups/plan', query: { new: 'perk' } })
}
const shown = computed(() => preview(kind.value, f.value, cur.value, tz.value))
const giftShown = computed<PerkView>(() => ({ ...preview('coupon', { ...newDraft(), kind: gf.kind, value: gf.value, threshold: gf.threshold, days: gf.days }, cur.value), name: t('grpd.pk.t_gift') }))

// ---- the perks so far ----
const perks = ref<PerkView[]>([])
async function loadPerks() { perks.value = (await deskPerks(bid, brand.value).catch(() => ({ perks: [] as PerkView[] }))).perks }
const groupNames = (ids?: number[]) => {
  const all = groups.value.map(g => g.id)
  if (ids && all.length > 1 && all.every(x => ids.includes(x))) return t('grpd.pk.all_groups')
  return (ids ?? []).map(id => desk.value?.groups.find(g => g.id === id)?.name ?? '#' + id).join('、')
}
async function perkAct(p: PerkView, what: 'end' | 'result') {
  if (what === 'end' && !window.confirm(t('grpd.pk.end_confirm'))) return
  error.value = ''; note.value = ''
  try {
    await (what === 'end' ? endGroupPerk(bid, p.id) : postPollResult(bid, p.id))
    note.value = t(what === 'end' ? 'grpd.pk.ended' : 'grpd.pk.result_sent')
    await loadPerks()
  } catch (e) { error.value = groupError(e) }
}
const statePill: Record<string, string> = { ok: 'ok', early: 'info', gone: 'warn', ended: 'plain' }
const stateWord = (p: PerkView) => t(p.kind === 'relay' && p.state === 'gone' ? 'grp.rl.full' : 'grpd.pk.st.' + p.state)

// ---- a relay's orders: each its own scheduled order, opened on the orders desk (§10.5) ----
const opened = ref(0)
const relayLines = ref<RelayLine[]>([])
async function toggleOrders(p: PerkView) {
  if (opened.value === p.id) { opened.value = 0; return }
  error.value = ''
  try { relayLines.value = (await relayOrders(bid, p.id)).orders; opened.value = p.id } catch (e) { error.value = groupError(e) }
}
// the order's state: accepted or not, then how far it has gone
const statusWord = (st?: string) => !st ? '' : t('s.' + st) !== 's.' + st ? t('s.' + st) : t('a.' + st)
const claimsCell = (p: PerkView) => p.kind === 'poll' ? t('grp.pk.voters', { n: p.voters ?? 0 })
  : p.kind === 'relay' ? t('grpd.rl.taken', { n: p.taken ?? 0 }) + (p.cap ? ' / ' + p.cap : '')
  : (p.claims ?? 0) + (p.total ? ' / ' + p.total : '')
</script>

<template>
  <div class="page ox-page gpk" data-testid="group-perks">
    <div class="ox-head">
      <div><h1>{{ t('grpd.pk.title') }}</h1><p class="ox-sub">{{ t('grpd.pk.hint') }}</p></div>
      <div class="ox-acts">
        <router-link class="btn" to="/merchant/groups">‹ {{ t('grpd.nav') }}</router-link>
        <router-link class="btn" to="/merchant/groups/plan" data-testid="gpk-plan">{{ t('grpd.pk.plan') }} ›</router-link>
      </div>
    </div>
    <BrandSeg v-if="multiBrand()" v-model="brand" :brands="brandsHere()" />
    <div class="ox-tabs">
      <button v-for="k in TABS" :key="k" type="button" :class="{ on: tab === k }" :data-testid="'gpk-t-' + k" @click="tab = k">{{ t('grpd.pk.t_' + k) }}</button>
    </div>
    <div v-if="error" class="banner bad" data-testid="gpk-error">{{ error }}</div>
    <div v-if="note" class="banner ok" data-testid="gpk-note" @click="note = ''">{{ note }}</div>

    <div class="gpk-cols">
      <!-- the joining gift -->
      <form v-if="tab === 'gift'" class="ox-panel gpk-form" data-testid="gpk-gift" @submit.prevent="saveGift">
        <label class="chk"><input v-model="gf.on" type="checkbox" data-testid="gpk-gift-on" /> <b>{{ t('grpd.pk.gift_on') }}</b></label>
        <p class="small muted">{{ t('grpd.pk.gift_h') }}</p>
        <div class="pkf">
          <span class="l">{{ t('grpd.pk.kind') }}</span>
          <div class="pkf-kinds"><button v-for="k in GIFT_KINDS" :key="k" type="button" :class="{ on: gf.kind === k }" @click="gf.kind = k">{{ t('cp.kind.' + k) }}</button></div>
          <span class="l">{{ t('grpd.pk.value') }}</span><div><input v-model.number="gf.value" type="number" min="0" step="0.01" data-testid="gpk-gift-value" /></div>
          <template v-if="gf.kind !== 'store_free'"><span class="l">{{ t('grpd.pk.threshold') }}</span><div><input v-model.number="gf.threshold" type="number" min="0" step="0.01" /></div></template>
          <span class="l">{{ t('grpd.pk.days') }}</span><div><input v-model.number="gf.days" type="number" min="1" max="90" /></div>
          <span class="l">{{ t('grpd.pk.gift_budget') }}</span><div><input v-model="gf.total" type="number" min="1" /></div>
        </div>
        <p v-if="gift && gift.given" class="small" data-testid="gpk-gift-stats">{{ t('grpd.pk.gift_stats', { g: gift.given, u: gift.used, m: money(gift.spent, cur) }) }}</p>
        <div class="row gpk-end"><button class="btn primary" data-testid="gpk-gift-save">{{ t('grpd.pk.save') }}</button></div>
      </form>

      <!-- a coupon, a rush or a poll -->
      <form v-else class="ox-panel gpk-form" data-testid="gpk-form" @submit.prevent="send">
        <PerkForm v-model="f" :kind="kind" :bid="bid" :brand="brand" :max-polls="desk?.max_polls" :tz="tz" />
        <div class="pkf gpk-to">
          <span class="l">{{ t('grpd.pk.to') }}</span>
          <div class="gpk-groups">
            <span v-if="!groups.length" class="small muted">{{ t('grpd.pk.no_groups') }}</span>
            <label v-for="g in groups" :key="g.id" class="chk" data-testid="gpk-group" :data-id="g.id">
              <input v-model="chosen" type="checkbox" :value="g.id" /> {{ g.name }}
              <small v-if="kind !== 'poll' && g.offers" class="gpk-room" :class="{ bad: !!g.offers.why }">{{ g.offers.why ? whyNot(g.offers.why, g.offers.until, g.offers.day) : t('grpd.pk.offer_room', { n: g.offers.left }) }}</small>
            </label>
          </div>
        </div>
        <div v-if="kind === 'coupon' || kind === 'rush'" class="ox-tip gpk-law">⚠ {{ t('grpd.pk.law') }}</div>
        <div v-else-if="kind === 'relay'" class="ox-tip gpk-law">{{ t('grpd.rl.tip') }}</div>
        <div v-if="checks.length" class="gpk-checks" :class="{ ok: allOk }" data-testid="gpk-checks">
          <b v-if="allOk">✓ {{ t('grpd.pk.checked') }}</b>
          <div v-for="c in checks" :key="c.group_id" :class="{ bad: !c.ok }" data-testid="gpk-check" :data-ok="c.ok">{{ checkLine(c, desk?.max_polls) }}</div>
        </div>
        <div class="row gpk-end gpk-go">
          <button type="button" class="btn" :disabled="!chosen.length" data-testid="gpk-check-btn" @click="check">{{ t('grpd.pk.check') }}</button>
          <button v-if="kind !== 'relay'" type="button" class="btn" :disabled="!chosen.length" data-testid="gpk-later" @click="schedule">⏰ {{ t('grpd.pk.go_later') }}</button>
          <button class="btn primary" :disabled="busy || !chosen.length" data-testid="gpk-send">{{ t('grpd.pk.go') }}</button>
        </div>
      </form>

      <aside class="ox-panel gpk-preview">
        <div class="ox-panel-h"><h2 class="grow">{{ t('grpd.pk.preview') }}</h2></div>
        <div class="gpk-phone warm">
          <p v-if="tab !== 'gift' && f.note" class="gpk-note">{{ f.note }}</p>
          <PerkCard :p="tab === 'gift' ? giftShown : shown" viewer="customer" />
        </div>
        <p v-if="desk && tab !== 'gift' && kind !== 'poll'" class="small muted">{{ groups.map(g => g.name + '：' + (g.offers ? offerLine(g.offers) : '')).join('；') }}</p>
      </aside>
    </div>

    <section class="ox-panel">
      <div class="ox-panel-h"><h2 class="grow">{{ t('grpd.pk.running') }}</h2></div>
      <div v-if="!perks.length" class="ox-empty">{{ t('grpd.pk.none') }}</div>
      <div v-else class="ox-scroll">
        <table class="gpk-table" data-testid="gpk-list">
          <thead><tr><th>{{ t('grpd.pk.c_perk') }}</th><th>{{ t('grpd.pk.c_groups') }}</th><th class="num">{{ t('grpd.pk.c_claims') }}</th><th class="num">{{ t('grpd.pk.c_used') }}</th><th>{{ t('grpd.pk.c_state') }}</th><th></th></tr></thead>
          <tbody>
            <template v-for="p in perks" :key="p.id">
            <tr data-testid="gpk-row" :data-kind="p.kind" :data-state="p.state">
              <td>{{ perkLine(p) }}<small v-if="p.gone_secs" class="muted"> · {{ t('grpd.pk.gone_in', { s: p.gone_secs }) }}</small></td>
              <td>{{ groupNames(p.groups) }}</td>
              <td class="num">{{ claimsCell(p) }}</td>
              <td class="num">{{ p.kind === 'poll' || p.kind === 'relay' ? '—' : (p.used ?? 0) }}<small v-if="p.spent" class="muted"> · {{ money(p.spent, p.currency ?? cur) }}</small></td>
              <td><span class="ox-pill" :class="statePill[p.state]">{{ stateWord(p) }}</span></td>
              <td class="gpk-acts">
                <button v-if="p.kind === 'relay'" type="button" class="btn small" :class="{ primary: opened === p.id }" data-testid="gpk-orders" @click="toggleOrders(p)">{{ t('grpd.rl.orders') }}</button>
                <button v-if="p.state !== 'ended'" type="button" class="btn small" data-testid="gpk-end" @click="perkAct(p, 'end')">{{ t(p.kind === 'poll' || p.kind === 'relay' ? 'grp.pk.end_poll' : 'grp.pk.end') }}</button>
                <button v-else-if="p.kind === 'poll' && !p.result_sent" type="button" class="btn small" data-testid="gpk-result" @click="perkAct(p, 'result')">{{ t('grp.pk.post_result') }}</button>
              </td>
            </tr>
            <tr v-if="opened === p.id" class="gpk-sub" data-testid="gpk-relay-orders">
              <td colspan="6">
                <div v-if="!relayLines.length" class="small muted">{{ t('grpd.rl.no_orders') }}</div>
                <div v-for="l in relayLines" :key="l.order_id" class="gpk-rl" :class="{ gone: l.gone }" data-testid="gpk-relay-order">
                  <router-link :to="{ path: '/merchant/orders', query: { order: l.order_id } }">{{ l.public_no }}</router-link>
                  <span>{{ l.name || l.who }}</span><span class="grow">{{ l.goods }}</span>
                  <span class="muted">{{ t('grpd.rl.qty', { n: l.qty ?? 0 }) }}</span>
                  <span class="ox-pill" :class="l.gone ? 'plain' : 'ok'">{{ statusWord(l.status) }}</span>
                </div>
              </td>
            </tr>
            </template>
          </tbody>
        </table>
      </div>
    </section>
  </div>
</template>

<style>
.gpk { display: grid; gap: 14px; }
.gpk-cols { display: grid; grid-template-columns: minmax(0, 1fr) 340px; gap: 14px; align-items: start; }
.gpk-form { display: grid; gap: 14px; }
.gpk-to { align-items: start; }
.gpk-groups { display: flex; flex-direction: column; gap: 6px; }
.gpk-room { margin-inline-start: 6px; color: #2f7a2a; } .gpk-room.bad { color: #b42318; }
.gpk-law { font-size: 13px; }
.gpk-checks { border-radius: 10px; padding: 10px 12px; background: #fdf0d5; display: grid; gap: 4px; font-size: 13.5px; }
.gpk-checks.ok { background: #e6f2e2; color: #2f7a2a; }
.gpk-checks .bad { color: #b42318; }
.gpk-end { justify-content: flex-end; }
.gpk label.chk, .pkf label.chk { display: flex; gap: 6px; align-items: center; flex-wrap: wrap; }
.gpk-go { gap: 8px; flex-wrap: wrap; }
.gpk-phone { background: #f7efe4; border-radius: 16px; padding: 14px; display: grid; gap: 8px; justify-items: start; }
.gpk-phone .pk { width: 100%; max-width: 300px; }
.gpk-note { margin: 0; background: #fff; border-radius: 4px 14px 14px 14px; padding: 8px 12px; white-space: pre-wrap; max-width: 100%; }
.gpk-table { width: 100%; border-collapse: collapse; font-size: 14px; }
.gpk-table th, .gpk-table td { text-align: start; padding: 8px; border-bottom: 1px solid var(--line); }
.gpk-table th { color: var(--muted); font-weight: 500; font-size: 13px; }
.gpk-table .num { text-align: end; white-space: nowrap; }
.gpk-acts { text-align: end; white-space: nowrap; }
.gpk-acts .btn + .btn { margin-inline-start: 6px; }
.gpk-sub td { background: #fbf6ef; }
.gpk-rl { display: flex; gap: 10px; align-items: center; padding: 4px 0; flex-wrap: wrap; }
.gpk-rl .grow { flex: 1; min-width: 120px; }
.gpk-rl.gone > span:not(.ox-pill) { text-decoration: line-through; color: var(--muted); }
@media (max-width: 1100px) { .gpk-cols { grid-template-columns: 1fr; } }
</style>
