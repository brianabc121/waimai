<script setup lang="ts">
// 发福利 (docs/CUSTOMER_GROUP_DESIGN.md §10, mockup 08): the joining gift of
// the brand, a group coupon, a rush, a poll and a 商家拼单 (docs/MERCHANT_GROUP_ORDER_DESIGN.md
// SJ10, SJ13), each a tab; which groups it goes to, each with the offers it may
// still get today; a check before it goes (every group must be able to take
// it); what customers will see on the right; and every perk below with how it
// went, a group order with a link to its page.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { brandsHere, multiBrand, useBrandPick } from '../../brands'
import { clientId, deskGroups, deskPerks, endGroupPerk, groupError, groupGift, postPollResult, saveGroupGift, sendGroupPerk, GIFT_KINDS,
  type GroupDesk, type GroupGift, type PerkCheck, type PerkView } from '../../groups'
import { ApiError } from '../../api'
import { money, t, toMajor, toMinor } from '../../i18n'
import { session } from '../../session'
import { featureOn } from '../../features'
import '../../officeStrings'
import BrandSeg from '../brands/BrandSeg.vue'
import PerkCard from './PerkCard.vue'
import PerkForm from './PerkForm.vue'
import { newDraft, perkIn, preview } from './perkDraft'
import { checkLine, offerLine, perkClaims, perkLine, perkState, whyNot } from './perkWords'
import './deskStrings'

const route = useRoute(), router = useRouter()
const bid = session.branchId!
type Tab = 'gift' | 'coupon' | 'rush' | 'poll' | 'run'
// 拼单 as a perk: only while the store has 拼单 on (GJ15)
const TABS: Tab[] = ['gift', 'coupon', 'rush', 'poll', ...(featureOn('group_runs') ? ['run' as const] : [])]
const tab = ref<Tab>(TABS.includes(route.query.tab as Tab) ? route.query.tab as Tab : 'coupon')
watch(tab, v => { checks.value = []; void router.replace({ query: { ...route.query, tab: v } }) })
const { pick: brand } = useBrandPick('groups-perks', brandsHere)
// sent here from a group order's share sheet: its brand, and it picked (?run=)
const wantRun = Number(route.query.run) || 0
{
  const b = Number(route.query.brand) || 0
  if (b && brandsHere().some(x => x.id === b)) brand.value = b
}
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
  return (from ? [from] : groups.value.filter(x => !x.offers?.why)).filter(x => !noOffer(x)).map(x => x.id)
}
// A meetup's group takes no coupon (MEETUP_GROUP_DESIGN HZ89), and one group
// that takes none stops the whole send: it is not ticked and cannot be
// (review d70f746 F10b-3).
function noOffer(g: { meetup?: unknown }) { return !!g.meetup && (tab.value === 'coupon' || tab.value === 'rush') }
onMounted(load)
watch(brand, () => { chosen.value = toStart(); void loadGift(); void loadPerks() })
watch(tab, () => { chosen.value = chosen.value.filter(id => { const g = groups.value.find(x => x.id === id); return !!g && !noOffer(g) }) })

// ---- the joining gift (§10.1) ----
const gf = reactive({ on: false, kind: 'store_free' as GroupGift['kind'], value: 20, threshold: 0, days: 7, total: '' as number | '' })
// A gift saved with a value of 0 is free delivery (store_delivery, 0): it
// reads 0, not the 20 an unset gift starts with (review 5b80f72 F10b-3: it
// came back as 20, and the next save made it "20 off the delivery fee").
// The form is there once its brand's gift is read, and what is typed in it
// stays: shown before, a slow answer put it back to the gift as saved, and
// 保存 wrote that, or the form's own first numbers over the brand's gift.
const giftOf = ref<number | null>(null)
async function loadGift(saved = false) {
  const b = brand.value
  try {
    const g = await groupGift(bid, b)
    if (b !== brand.value || (giftOf.value === b && !saved)) return
    gift.value = g; giftOf.value = b
    Object.assign(gf, { on: g.on, kind: g.kind || 'store_free', value: g.kind ? toMajor(g.value) : 20, threshold: toMajor(g.threshold), days: g.valid_days || 7, total: g.total ?? '' })
  } catch (e) { error.value = groupError(e) }
}
async function saveGift() {
  note.value = ''; error.value = ''
  try {
    await saveGroupGift(bid, { brand_id: brand.value, on: gf.on, kind: gf.kind, value: toMinor(gf.value), threshold: gf.kind === 'store_free' ? 0 : toMinor(gf.threshold),
      valid_days: Number(gf.days), total: gf.total === '' ? null : Number(gf.total) })
    note.value = t('grpd.pk.gift_saved')
    await loadGift(true)
  } catch (e) { error.value = groupError(e) }
}

// ---- a perk ----
// a rush's time is on the store's clock (review 5b80f72 F10b-13)
const tz = computed(() => desk.value?.timezone || undefined)
const f = ref(newDraft())
const kind = computed(() => tab.value === 'gift' ? 'coupon' : tab.value)
const checks = ref<PerkCheck[]>([])
const busy = ref(false)
let key = clientId()
const input = () => perkIn(kind.value, f.value, brand.value, chosen.value)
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
    key = clientId(); f.value = newDraft()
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
const shown = computed(() => preview(kind.value, f.value, cur.value))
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
      <div v-if="tab === 'gift' && giftOf !== brand" class="ox-panel muted">{{ error ? '' : t('loading') }}</div>
      <form v-else-if="tab === 'gift'" class="ox-panel gpk-form" data-testid="gpk-gift" @submit.prevent="saveGift">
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
        <PerkForm v-model="f" :kind="kind" :bid="bid" :brand="brand" :max-polls="desk?.max_polls" :tz="tz" :want-run="wantRun" />
        <div class="pkf gpk-to">
          <span class="l">{{ t('grpd.pk.to') }}</span>
          <div class="gpk-groups">
            <span v-if="!groups.length" class="small muted">{{ t('grpd.pk.no_groups') }}</span>
            <label v-for="g in groups" :key="g.id" class="chk" data-testid="gpk-group" :data-id="g.id">
              <input v-model="chosen" type="checkbox" :value="g.id" :disabled="noOffer(g)" /> {{ g.meetup ? t('grpd.mt.name', { title: g.name }) : g.name }}
              <small v-if="noOffer(g)" class="gpk-room bad" data-testid="gpk-no-offer">{{ whyNot('meetup') }}</small>
              <small v-else-if="kind !== 'poll' && g.offers" class="gpk-room" :class="{ bad: !!g.offers.why }">{{ g.offers.why ? whyNot(g.offers.why, g.offers.until, g.offers.day) : t('grpd.pk.offer_room', { n: g.offers.left }) }}</small>
            </label>
          </div>
        </div>
        <div v-if="kind === 'coupon' || kind === 'rush'" class="ox-tip gpk-law">⚠ {{ t('grpd.pk.law') }}</div>
        <div v-else-if="kind === 'run'" class="ox-tip gpk-law">{{ t('grpd.run.tip') }}</div>
        <div v-if="checks.length" class="gpk-checks" :class="{ ok: allOk }" data-testid="gpk-checks">
          <b v-if="allOk">✓ {{ t('grpd.pk.checked') }}</b>
          <div v-for="c in checks" :key="c.group_id" :class="{ bad: !c.ok }" data-testid="gpk-check" :data-ok="c.ok">{{ checkLine(c, desk?.max_polls) }}</div>
        </div>
        <div class="row gpk-end gpk-go">
          <button type="button" class="btn" :disabled="!chosen.length" data-testid="gpk-check-btn" @click="check">{{ t('grpd.pk.check') }}</button>
          <button v-if="kind !== 'run'" type="button" class="btn" :disabled="!chosen.length" data-testid="gpk-later" @click="schedule">⏰ {{ t('grpd.pk.go_later') }}</button>
          <button class="btn primary" :disabled="busy || !chosen.length || (kind === 'run' && !f.run)" data-testid="gpk-send">{{ t('grpd.pk.go') }}</button>
        </div>
      </form>

      <aside class="ox-panel gpk-preview">
        <div class="ox-panel-h"><h2 class="grow">{{ t('grpd.pk.preview') }}</h2></div>
        <div class="gpk-phone warm">
          <p v-if="tab !== 'gift' && f.note" class="gpk-note">{{ f.note }}</p>
          <PerkCard v-if="tab !== 'run' || f.run" :p="tab === 'gift' ? giftShown : shown" viewer="customer" />
          <p v-else class="small muted" data-testid="gpk-run-hint">{{ t('grpd.run.pick_h') }}</p>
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
              <td class="num">{{ perkClaims(p) }}</td>
              <td class="num">{{ p.kind === 'poll' || p.kind === 'run' ? '—' : (p.used ?? 0) }}<small v-if="p.spent" class="muted"> · {{ money(p.spent, p.currency ?? cur) }}</small></td>
              <td><span class="ox-pill" :class="statePill[p.state]">{{ perkState(p) }}</span></td>
              <td class="gpk-acts">
                <router-link v-if="p.kind === 'run' && p.run" class="btn small" :to="{ path: '/merchant/group-runs', query: { id: String(p.run.id) } }" data-testid="gpk-run-page">{{ t('rn.banner_back') }}</router-link>
                <button v-else-if="p.state !== 'ended'" type="button" class="btn small" data-testid="gpk-end" @click="perkAct(p, 'end')">{{ t(p.kind === 'poll' ? 'grp.pk.end_poll' : 'grp.pk.end') }}</button>
                <button v-else-if="p.kind === 'poll' && !p.result_sent" type="button" class="btn small" data-testid="gpk-result" @click="perkAct(p, 'result')">{{ t('grp.pk.post_result') }}</button>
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
@media (max-width: 1100px) { .gpk-cols { grid-template-columns: 1fr; } }
</style>
