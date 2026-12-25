<script setup lang="ts">
// 我的房源, /me/homes (docs/HOMES_DESIGN.md §8, FY46–FY49, 效果图 05): the
// homes one listed, in four tabs: up (with "谈着呢"), being checked, ended,
// and the ones one saved. Each with its state, how many looked, saved, asked
// and saw the number, new messages, and its buttons: edit, 谈着呢 / 重新开放,
// 已租出 / 已卖出, 续期 in its last three days, 下架. ?renew=<码> comes from the
// notice that a home is about to end.
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { loadCustomer, loginRoute } from '../../customer'
import { t } from '../../i18n'
import {
  favHouse, homesError, houseDay, myHouseFavs, myHouses, phaseName, renewHouse, setHousePhase,
  type HouseCard, type MyHouse,
} from '../../homes'
import MeIntro from '../me/MeIntro.vue'
import PlazaPage from '../plaza/PlazaPage.vue'
import HomeCard from './HomeCard.vue'

const TABS = ['live', 'pending', 'ended', 'favs'] as const
type Tab = typeof TABS[number]
const route = useRoute(), router = useRouter()
const tab = ref<Tab>(TABS.includes(route.query.tab as Tab) ? route.query.tab as Tab : 'live')
const list = ref<MyHouse[] | null>(null), favs = ref<HouseCard[] | null>(null)
const error = ref(''), note = ref(''), busy = ref('')
const renewing = typeof route.query.renew === 'string' ? route.query.renew : ''
async function load() {
  error.value = ''
  try {
    if (tab.value === 'favs') favs.value = await myHouseFavs()
    else list.value = await myHouses(tab.value)
  } catch (e) { error.value = homesError(e) }
}
watch(tab, v => { list.value = null; void router.replace({ query: v === 'live' ? {} : { tab: v } }); void load() })
onMounted(async () => { if (await loadCustomer()) void load(); else void router.replace(loginRoute(route.fullPath)) })
const say = (s: string) => { note.value = s }
const soon = (h: MyHouse) => h.phase === 'expired' || new Date(h.expires_at).getTime() - Date.now() < 3 * 86400000
const live = (h: MyHouse) => h.phase === 'open' || h.phase === 'talking'
async function act(h: MyHouse, f: () => Promise<unknown>, ok = '') {
  busy.value = h.code; note.value = ''
  try { await f(); await load(); if (ok) say(ok) } catch (e) { say(homesError(e)) }
  busy.value = ''
}
function phase(h: MyHouse, p: 'open' | 'talking' | 'done' | 'off') {
  if ((p === 'done' && !confirm(t('fy.done_confirm'))) || (p === 'off' && !confirm(t('fy.off_confirm')))) return
  void act(h, () => setHousePhase(h.code, p))
}
const renew = (h: MyHouse) => act(h, () => renewHouse(h.code), t('fy.f.saved'))
async function unfav(h: HouseCard) {
  try { await favHouse(h.code, false); favs.value = favs.value?.filter(x => x.code !== h.code) ?? null } catch (e) { say(homesError(e)) }
}
const rows = computed(() => list.value ?? [])
</script>

<template>
  <PlazaPage channel="homes" :title="t('fy.mine')" back="/me" :open="false" narrow tab="me">
    <template #right><router-link to="/homes/new" class="add" :aria-label="t('fy.new')" data-testid="homes-mine-new">＋</router-link></template>
    <MeIntro :title="t('fy.mine')" :sub="t('fy.mine_intro')" icon="M4 11 12 4l8 7M6 9.5V20h12V9.5M10 20v-5h4v5" />
    <div class="tabs" role="tablist">
      <button v-for="k in TABS" :key="k" type="button" role="tab" :aria-selected="tab === k" :class="{ on: tab === k }" :data-tab="k" data-testid="homes-mine-tab" @click="tab = k">{{ t('fy.mt.' + k) }}</button>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="note" class="banner" data-testid="homes-mine-note" @click="note = ''">{{ note }}</div>

    <template v-if="tab === 'favs'">
      <div v-if="!favs && !error" class="muted">{{ t('loading') }}</div>
      <div v-else-if="favs && !favs.length" class="card empty" data-testid="homes-favs-none">{{ t('fy.favs_none') }}</div>
      <div v-else-if="favs" class="list">
        <HomeCard v-for="h in favs" :key="h.code" :h="{ ...h, fav: true }" @fav="unfav(h)" />
      </div>
    </template>
    <template v-else>
      <div v-if="!list && !error" class="muted">{{ t('loading') }}</div>
      <div v-else-if="list && !rows.length" class="card empty" data-testid="homes-mine-none">{{ t('fy.mine_none') }}<br />
        <router-link to="/homes/new" class="linkish">{{ t('fy.new') }} ›</router-link></div>
      <div v-for="h in rows" :key="h.code" class="mrow" :class="{ hot: h.code === renewing }" data-testid="homes-mine-row" :data-code="h.code" :data-status="h.status" :data-phase="h.phase">
        <HomeCard :h="h" still />
        <div class="ops">
          <span class="st" :class="h.status">{{ h.status === 'published' ? phaseName(h) : t('fy.st.' + h.status) }}</span>
          <small v-if="live(h)">{{ t('fy.ends_on', { d: houseDay(h.expires_at) }) }}</small>
          <small>{{ t('fy.mine_stats', { v: h.views, f: h.favs, c: h.chats, r: h.reveals }) }}</small>
          <router-link v-if="h.unread" to="/messages" class="unread" data-testid="homes-mine-unread">{{ t('fy.unread', { n: h.unread }) }}</router-link>
          <span class="grow" />
          <router-link :to="`/homes/${h.code}`" class="btn small">{{ t('fy.page') }}</router-link>
          <router-link v-if="live(h) || h.phase === 'expired'" :to="`/homes/${h.code}/edit`" class="btn small" data-testid="homes-mine-edit">{{ t('fy.edit') }}</router-link>
          <button v-if="h.phase === 'open' && h.status === 'published'" type="button" class="btn small" :disabled="busy === h.code" data-testid="homes-mine-talking" @click="phase(h, 'talking')">{{ t('fy.talking') }}</button>
          <button v-if="h.phase === 'talking'" type="button" class="btn small" :disabled="busy === h.code" @click="phase(h, 'open')">{{ t('fy.reopen_' + h.deal) }}</button>
          <button v-if="live(h)" type="button" class="btn small" :disabled="busy === h.code" data-testid="homes-mine-done" @click="phase(h, 'done')">{{ t('fy.done_' + h.deal) }}</button>
          <button v-if="(live(h) || h.phase === 'expired') && soon(h)" type="button" class="btn small primary" :disabled="busy === h.code" data-testid="homes-mine-renew" @click="renew(h)">{{ h.phase === 'expired' ? t('fy.relist') : t('fy.renew') }}</button>
          <button v-if="live(h)" type="button" class="btn small link bad" :disabled="busy === h.code" data-testid="homes-mine-off" @click="phase(h, 'off')">{{ t('fy.take_off') }}</button>
        </div>
      </div>
    </template>
  </PlazaPage>
</template>

<style scoped>
.add { display: grid; place-items: center; width: 40px; height: 40px; color: #fff; font-size: 24px; text-decoration: none; }
@media (min-width: 768px) { .add { color: var(--red); } }
.tabs { display: flex; gap: 6px; overflow-x: auto; scrollbar-width: none; }
.tabs button { flex: none; border: 1px solid #e3d2bb; background: #fff; border-radius: 999px; min-height: 0; padding: 5px 14px; font: inherit; font-size: 14px; cursor: pointer; color: #5b4636; }
.tabs button.on { border-color: var(--red); background: #fbeee9; color: var(--red); font-weight: 600; }
.list { display: grid; gap: 12px; }
.mrow { display: grid; background: var(--paper); border-radius: 12px; box-shadow: 0 2px 10px rgba(90, 40, 15, .07); overflow: hidden; }
.mrow.hot { box-shadow: 0 0 0 2px var(--red); }
.mrow :deep(.hc) { box-shadow: none; border-radius: 0; }
.ops { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 10px; padding: 8px 14px 10px; border-top: 1px solid #f2e8da; }
.ops small { color: var(--muted); font-size: 12.5px; }
.grow { flex: 1 1 auto; }
.st { font-size: 13px; font-weight: 700; color: #23784b; }
.st.pending { color: #a15c07; }
.st.folded, .st.removed { color: var(--red); }
.unread { font-size: 12.5px; color: #fff; background: var(--red); border-radius: 999px; padding: 1px 8px; text-decoration: none; }
.bad { color: var(--red); }
.empty { text-align: center; color: var(--muted); padding: 28px 12px; line-height: 1.8; }
.linkish { color: var(--red); }
</style>
