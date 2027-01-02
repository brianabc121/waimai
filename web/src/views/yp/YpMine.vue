<script setup lang="ts">
// 我的黄页, /me/directory (docs/YELLOW_PAGES_DESIGN.md HY1, 效果图 01 ⑥): what
// one listed of one's own and what one recommended, each with its state
// (审核中, 已发布, 暂停, 收起来, 被平台拿掉) and how many saw its number and
// opened it in the last days; edit, pause or resume, delete. The "+" lists one.
// 还在营业吗 every half year and the yellow bar's days, answered here or on
// its page (a code again opens its page); flags waiting (HY33, HY35). One not
// sent to the plaza's feed as it was listed is sent from here, once (HY26).
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError } from '../../api'
import { loadCustomer, loginRoute } from '../../customer'
import { t } from '../../i18n'
import { mallCountry } from '../../mall'
import { confirmYp, deleteYp, myYp, pauseYp, ypDate, ypError, ypToFeed, type YpMineCard, type YpQuota } from '../../yp'
import { boostKey, boostsOn, type TgBoost } from '../../tgBoost'
import BoostChip from '../me/BoostChip.vue'
import MeIntro from '../me/MeIntro.vue'
import PlazaPage from '../plaza/PlazaPage.vue'
import YpItem from './YpItem.vue'

const list = ref<YpMineCard[] | null>(null), quota = ref<YpQuota | null>(null), error = ref(''), note = ref('')
const own = computed(() => (list.value ?? []).filter(e => e.own))
const added = computed(() => (list.value ?? []).filter(e => !e.own))
async function load() {
  error.value = ''
  try {
    const r = await myYp(mallCountry() || '')
    list.value = r.entries; quota.value = r.quota
  } catch (e) { error.value = ypError(e) }
}
const route = useRoute(), router = useRouter()
// 推一推 on now, by entry: one's own entries only (docs/LISTING_ADS_DESIGN.md §9.2)
const boosts = ref(new Map<string, TgBoost>())
onMounted(async () => {
  if (!(await loadCustomer())) { void router.replace(loginRoute(route.fullPath)); return }
  void load()
  boosts.value = await boostsOn()
})
async function pause(e: YpMineCard, on: boolean) {
  note.value = ''
  try { await pauseYp(e.code, on); await load() } catch (err) { note.value = ypError(err) }
}
async function still(e: YpMineCard) {
  note.value = ''
  try { await confirmYp(e.code); note.value = t('yp.still_done'); await load() } catch (err) {
    if (err instanceof ApiError && err.code === 'YP_PHONE_UNCHECKED') void router.push(`/directory/${e.code}`)
    else note.value = ypError(err)
  }
}
async function toFeed(e: YpMineCard) {
  if (!window.confirm(t('yp.feed_confirm'))) return
  note.value = ''
  try { const r = await ypToFeed(e.code); note.value = t(r.feed === 'held' ? 'yp.feed_held' : 'yp.feed_done'); await load() } catch (err) { note.value = ypError(err) }
}
async function remove(e: YpMineCard) {
  if (!window.confirm(t('yp.del_confirm'))) return
  note.value = ''
  try { await deleteYp(e.code); await load() } catch (err) { note.value = ypError(err) }
}
</script>

<template>
  <PlazaPage channel="yp" :title="t('yp.mine')" back="/me" :open="false" list tab="me">
    <template #right><router-link to="/directory/new" class="add" :aria-label="t('yp.new')" data-testid="yp-mine-new">＋</router-link></template>
    <MeIntro :title="t('yp.mine')" :sub="t('yp.mine_intro')" icon="M6 4h11.5v16H6a1.5 1.5 0 0 1-1.5-1.5v-13A1.5 1.5 0 0 1 6 4zM8.5 8h6M8.5 11.5h6" />
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="note" class="banner" @click="note = ''">{{ note }}</div>
    <div v-if="!list && !error" class="muted">{{ t('loading') }}</div>
    <template v-else-if="list">
      <p v-if="quota" class="small muted" data-testid="yp-mine-quota">{{ t('yp.f.quota', { own: quota.own, max: quota.max, adds: quota.adds_today, day: quota.adds_day }) }}</p>
      <div v-if="!list.length" class="card empty" data-testid="yp-mine-none">{{ t('yp.mine_none') }}<br />
        <router-link to="/directory/new" class="linkish">{{ t('yp.new') }} ›</router-link></div>
      <template v-for="[head, rows] in ([['yp.mine_own', own], ['yp.mine_added', added]] as const)" :key="head">
        <section v-if="rows.length" class="grp own-list">
          <h3>{{ t(head) }} <small>{{ rows.length }}</small></h3>
          <div v-for="e in rows" :key="e.code" class="row" data-testid="yp-mine-row" :data-code="e.code" :data-state="e.state">
            <YpItem :e="e" small />
            <div v-if="e.flag_until || e.ask || (e.state === 'folded' && (e.fold_why === 'stale' || e.fold_why === 'flags'))" class="still" data-testid="yp-mine-still">
              <span>🔔 {{ e.flag_until ? t('yp.mine_bar', { d: ypDate(e.flag_until) }) : t('yp.mine_ask') }}</span>
              <button type="button" class="btn primary small" data-testid="yp-mine-still-go" @click="still(e)">{{ t('yp.still') }}</button>
            </div>
            <router-link v-if="e.flags" :to="`/directory/${e.code}`" class="flags" data-testid="yp-mine-flags">✎ {{ t('yp.mine_flags', { n: e.flags }) }} ›</router-link>
            <div class="ops">
              <span class="st" :class="e.state">{{ t('yp.st.' + e.state) }}<template v-if="e.state === 'folded' && e.fold_why"> · {{ t('yp.fold_why.' + e.fold_why) }}</template></span>
              <small>{{ t('yp.mine_stats', { r: e.reveals, v: e.views }) }}</small>
              <small v-if="e.feed === 'in' || e.feed === 'held'" class="fed" data-testid="yp-mine-fed" :data-feed="e.feed">· {{ t('yp.fed.' + e.feed) }}</small>
              <BoostChip v-if="e.own" kind="yp" :code="e.code" :boost="boosts.get(boostKey('yp', e.code))" :can="e.state === 'live'" />
              <span class="grow" />
              <button v-if="e.feedable" type="button" class="btn small" data-testid="yp-mine-feed" @click="toFeed(e)">{{ t('yp.to_feed') }}</button>
              <router-link :to="`/directory/${e.code}/edit`" class="btn small" data-testid="yp-mine-edit">{{ t('yp.edit') }}</router-link>
              <button v-if="e.state === 'paused'" type="button" class="btn small" data-testid="yp-mine-resume" @click="pause(e, false)">{{ t('yp.resume') }}</button>
              <button v-else-if="e.state === 'live'" type="button" class="btn small" data-testid="yp-mine-pause" @click="pause(e, true)">{{ t('yp.pause') }}</button>
              <button type="button" class="btn small link bad" data-testid="yp-mine-delete" @click="remove(e)">{{ t('yp.delete') }}</button>
            </div>
          </div>
        </section>
      </template>
    </template>
  </PlazaPage>
</template>

<style scoped>
.add { display: grid; place-items: center; width: 40px; height: 40px; color: #fff; font-size: 24px; text-decoration: none; }
@media (min-width: 768px) { .add { color: var(--red); } }
.grp { display: grid; gap: 10px; }
.grp h3 { margin: 6px 2px 0; font-size: 15px; }
.grp h3 small { color: var(--muted); font-weight: 400; }
.grp > h3 { grid-column: 1 / -1; }
.row { display: grid; gap: 0; background: var(--paper); border-radius: 12px; box-shadow: 0 2px 10px rgba(90, 40, 15, .07); overflow: hidden; }
.row :deep(.ypi) { box-shadow: none; border-radius: 0; }
.ops { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 10px; padding: 8px 14px 10px; border-top: 1px solid #f2e8da; }
.ops small { color: var(--muted); font-size: 12.5px; }
.ops small.fed { color: #3554a5; }
.grow { flex: 1 1 auto; }
.st { font-size: 13px; font-weight: 700; color: #23784b; }
.st.review, .st.paused { color: #a15c07; }
.st.folded, .st.removed { color: var(--red); }
.bad { color: var(--red); }
.empty { text-align: center; color: var(--muted); padding: 28px 12px; line-height: 1.8; }
.linkish { color: var(--red); }
.still { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 10px; padding: 8px 14px; background: #eef8f1; border-top: 1px solid #d5ecdd; font-size: 13.5px; color: #1f6a43; }
.still span { flex: 1 1 200px; }
.flags { display: block; padding: 7px 14px; border-top: 1px solid #f2e8da; font-size: 13px; color: #a15c07; text-decoration: none; }
</style>
