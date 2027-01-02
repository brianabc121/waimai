<script setup lang="ts">
// "我的闲置" (docs/SECONDHAND_JOBS_DESIGN.md §6.8, screen 05): for sale /
// reserved / sold / off and expired, and what the customer wants. Each one
// shows how many looked, want it and talked; edit, renew, reserve, sold,
// take off, delete. Moving away, everything comes off at once.
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { t } from '../../i18n'
import { MY_TABS, deleteListing, marketError, myListings, myWants, phaseName, priceText, renewListing, setPhase, takeAllOff, type ListingCard, type MyListing } from '../../market'
import { mall } from '../../mall'
import { boostKey, boostsOn, type TgBoost } from '../../tgBoost'
import BoostChip from '../me/BoostChip.vue'
import MeIntro from '../me/MeIntro.vue'
import PlazaPage from '../plaza/PlazaPage.vue'
import ListingGrid from './ListingGrid.vue'
import SoldSheet from './SoldSheet.vue'

const route = useRoute(), router = useRouter()
type Tab = typeof MY_TABS[number] | 'wants'
const tabOf = (q: unknown): Tab => ([...MY_TABS, 'wants'] as string[]).includes(String(q)) ? q as Tab : 'selling'
const tab = ref<Tab>(tabOf(route.query.tab))
const list = ref<MyListing[] | null>(null), wants = ref<ListingCard[] | null>(null)
const error = ref(''), busy = ref(false), note = ref('')
const selling = ref<MyListing | null>(null)
const renewID = computed(() => Number(route.query.renew) || 0)
const renewing = ref<MyListing | null>(null)

// numbered: the answer for the tab left a moment ago is dropped (F11b-1)
let seq = 0
async function load() {
  const n = ++seq, at = tab.value
  error.value = ''
  try {
    if (at === 'wants') {
      const w = (await myWants(mall.loc?.lat ?? undefined, mall.loc?.lng ?? undefined)).listings
      if (n === seq) wants.value = w
      return
    }
    const got = (await myListings(at)).listings
    if (n !== seq) return
    list.value = got
    if (renewID.value && !renewing.value) renewing.value = got.find(l => l.id === renewID.value) ?? null
  } catch (e) { if (n === seq) error.value = marketError(e) }
}
// 推一推 on now, by listing (docs/LISTING_ADS_DESIGN.md §9.2)
const boosts = ref(new Map<string, TgBoost>())
onMounted(async () => { void load(); boosts.value = await boostsOn() })
watch(tab, v => { list.value = null; void router.replace({ query: { tab: v } }); void load() })

const say = (s: string) => { note.value = s; window.setTimeout(() => { note.value = '' }, 2600) }
const daysLeft = (iso: string) => Math.ceil((new Date(iso).getTime() - Date.now()) / 86400000)
const live = (l: MyListing) => (l.phase === 'selling' || l.phase === 'reserved') && daysLeft(l.expires_at) > 0 && l.status !== 'removed'
const stateOf = (l: MyListing) => l.status === 'pending' || l.status === 'removed' || l.status === 'folded' ? l.status : !live(l) && l.phase !== 'sold' ? (daysLeft(l.expires_at) <= 0 && l.phase !== 'off' ? 'expired' : l.phase) : ''

async function act(f: () => Promise<unknown>, done = '') {
  busy.value = true
  try { await f(); if (done) say(done); await load() } catch (e) { say(marketError(e)) }
  busy.value = false
}
const reserve = (l: MyListing) => act(() => setPhase(l.id, l.phase === 'reserved' ? 'selling' : 'reserved'))
const takeOff = (l: MyListing) => { if (confirm(t('xz.off_confirm'))) void act(() => setPhase(l.id, 'off')) }
// renewed: the card from the reminder goes, and so does ?renew= in the address,
// or the reading after it would show it again (F11b-11)
const renew = (l: MyListing) => act(async () => {
  await renewListing(l.id)
  renewing.value = null
  if (renewID.value) { const q = { ...route.query }; delete q.renew; await router.replace({ query: q }) }
}, t('xz.saved'))
const remove = (l: MyListing) => { if (confirm(t('xz.delete_confirm'))) void act(() => deleteListing(l.id)) }
async function allOff() {
  if (!confirm(t('xz.all_off_confirm'))) return
  await act(async () => { const r = await takeAllOff(); say(t('xz.all_off_done', { n: r.n })) })
}
</script>

<template>
  <PlazaPage channel="market" :title="t('xz.mine')" back="/me" :open="false" list tab="me">
    <template #right><router-link to="/market/new" class="sell" data-testid="my-listings-new">＋</router-link></template>
    <MeIntro :title="t('mi.listings')" :sub="t('mi.listings_sub')" icon="M4 12.5V5a1 1 0 0 1 1-1h7.5l8 8-8.5 8.5zM8.5 8.5h.01" />
    <div class="mtabs" data-testid="my-listings-tabs">
      <button v-for="x in MY_TABS" :key="x" type="button" :class="{ on: tab === x }" :data-tab="x" @click="tab = x">{{ t('xz.my.' + x) }}</button>
      <button type="button" :class="{ on: tab === 'wants' }" data-tab="wants" @click="tab = 'wants'">{{ t('xz.my.wants') }}</button>
    </div>
    <div v-if="renewing" class="card renew" data-testid="renew-ask">
      <span class="grow"><b>{{ renewing.title }}</b><small>{{ t('xz.expires_in', { n: Math.max(0, daysLeft(renewing.expires_at)) }) }}</small></span>
      <button type="button" class="btn primary small" :disabled="busy" data-testid="renew-go" @click="renew(renewing)">{{ t('xz.renew') }}</button>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>

    <template v-if="tab === 'wants'">
      <div v-if="!wants" class="muted">{{ t('loading') }}</div>
      <ListingGrid v-else-if="wants.length" :items="wants" />
      <div v-else class="card empty">{{ t('xz.my.none_wants') }}</div>
    </template>
    <template v-else>
      <div v-if="!list" class="muted">{{ t('loading') }}</div>
      <div v-else-if="!list.length" class="card empty" data-testid="my-listings-none">{{ t('xz.my.none') }}</div>
      <div v-else class="mlist own-list">
        <div v-for="l in list" :key="l.id" class="card ml" data-testid="my-listing" :data-id="l.id" :data-phase="l.phase">
          <router-link :to="`/market/${l.id}`" class="top">
            <img v-if="l.cover" v-small="76" :src="l.cover.url" alt="" class="cv" /><span v-else class="cv"></span>
            <span class="grow">
              <b class="ttl">{{ l.title }}</b>
              <em :class="{ free: l.free }">{{ priceText(l) }}</em>
              <small class="muted">{{ t('xz.stats', { views: l.views, wants: l.wants, deals: l.deals }) }}</small>
              <span class="tags">
                <small v-if="stateOf(l)" class="st" :data-state="stateOf(l)">{{ stateOf(l) === 'pending' ? t('xz.ph.pending') : phaseName(stateOf(l)) }}</small>
                <small v-if="live(l) && daysLeft(l.expires_at) <= 3" class="exp">⏱ {{ t('xz.expires_in', { n: daysLeft(l.expires_at) }) }}</small>
                <small v-if="l.unread" class="un" data-testid="my-listing-unread">{{ t('xz.unread', { n: l.unread }) }}</small>
              </span>
            </span>
          </router-link>
          <div class="ops">
            <template v-if="live(l)">
              <BoostChip kind="market" :code="l.id" :boost="boosts.get(boostKey('market', l.id))" :can="l.phase === 'selling' && !l.free && !stateOf(l)" />
              <router-link :to="`/market/${l.id}/edit`" class="btn small">{{ t('xz.edit') }}</router-link>
              <button v-if="daysLeft(l.expires_at) <= 3" type="button" class="btn small" :disabled="busy" @click="renew(l)">{{ t('xz.renew') }}</button>
              <button type="button" class="btn small" :disabled="busy" data-testid="my-reserve" @click="reserve(l)">{{ l.phase === 'reserved' ? t('xz.unreserve') : t('xz.reserve') }}</button>
              <button data-help="ml-off" type="button" class="btn small" :disabled="busy" data-testid="my-off" @click="takeOff(l)">{{ t('xz.take_off') }}</button>
              <button data-help="ml-sold" type="button" class="btn primary small" :disabled="busy" data-testid="my-sold" @click="selling = l">{{ t('xz.sold') }}</button>
            </template>
            <template v-else>
              <button v-if="l.phase !== 'off' && l.phase !== 'sold' && daysLeft(l.expires_at) <= 0 && l.status !== 'removed'" type="button" class="btn small" :disabled="busy" data-testid="my-renew"
                @click="renew(l)">{{ t('xz.renew') }}</button>
              <button type="button" class="btn small" :disabled="busy" data-testid="my-delete" @click="remove(l)">{{ t('xz.delete') }}</button>
            </template>
          </div>
        </div>
      </div>
      <button v-if="tab === 'selling' && list?.length" type="button" class="btn block alloff" :disabled="busy" data-testid="my-all-off" @click="allOff">{{ t('xz.all_off') }}</button>
    </template>
    <SoldSheet v-if="selling" :id="selling.id" :title="selling.title" @close="selling = null" @done="selling = null; load()" />
    <div v-if="note" class="lnote" role="status">{{ note }}</div>
  </PlazaPage>
</template>

<style scoped>
.sell { display: grid; place-items: center; width: 40px; height: 40px; color: #fff; font-size: 24px; text-decoration: none; }
@media (min-width: 768px) { .sell { color: var(--red); } }
.mtabs { display: flex; gap: 16px; overflow-x: auto; scrollbar-width: none; font-size: 15px; }
.mtabs::-webkit-scrollbar { display: none; }
.mtabs button { flex: none; border: 0; background: none; padding: 4px 0; color: var(--muted); cursor: pointer; font: inherit; }
.mtabs button.on { color: var(--ink); font-weight: 700; box-shadow: inset 0 -3px 0 var(--red, #9b1c1c); }
.renew { display: flex; align-items: center; gap: 10px; background: #fff8e8 !important; border: 1px solid #f0d49a; }
.grow { flex: 1; min-width: 0; display: grid; gap: 3px; }
.renew small { color: #9a5b00; font-size: 12px; }
.empty { text-align: center; color: var(--muted); padding: 28px 12px; }
.mlist { display: grid; gap: 10px; }
.ml { display: grid; gap: 8px; }
.top { display: flex; gap: 10px; color: var(--ink); text-decoration: none; }
.cv { flex: none; width: 76px; height: 76px; border-radius: 10px; object-fit: cover; background: #efe6d8; }
.ttl { font-weight: 500; font-size: 15px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
em { font-style: normal; color: var(--red, #9b1c1c); font-weight: 700; }
em.free { color: #b07a12; }
.tags { display: flex; flex-wrap: wrap; gap: 6px; }
.st, .exp, .un { font-size: 11px; border-radius: 5px; padding: 1px 6px; }
.st { background: #eee6da; color: #6b5a48; }
.st[data-state=pending] { background: #fbe9c8; color: #9a5b00; }
.st[data-state=removed], .st[data-state=folded] { background: #fde2e2; color: #9b1c1c; }
.exp { background: #fbe9c8; color: #9a5b00; }
.un { background: var(--red, #9b1c1c); color: #fff; }
.ops { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: 6px; }
.alloff { margin-top: 4px; }
.lnote { position: fixed; left: 50%; bottom: calc(86px + env(safe-area-inset-bottom)); transform: translateX(-50%); z-index: 95; max-width: calc(100% - 32px); background: rgba(30, 20, 14, .88); color: #fff; padding: 9px 16px; border-radius: 10px; font-size: 14px; }
</style>
