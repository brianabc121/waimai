<script setup lang="ts">
// "我的关注" ("我的收藏" until docs/FOLLOW_DESIGN.md GS3, GS37): the stores the
// customer follows, and the ones they have ordered from; a line on top leads
// to the people they follow and their followers. With no store remembered on
// this device, "home" leads here too, so the page is open to someone who is
// not logged in.
import { storePath } from '../../site'
import { computed, reactive, ref, watch } from 'vue'
import { pick, t, sn } from '../../i18n'
import CustomerTabs from './CustomerTabs.vue'
import MeIntro from './MeIntro.vue'
import MePage from './MePage.vue'
import { describe, me, myStores, type MyStore } from './me'
import '../../mallBrand' // its texts (ls.fv.*)
import { followError, followStore } from '../../follows' // and fo.me_people

const stores = ref<MyStore[] | null>(null)
const error = ref('')
// the coupon a store gave for the follow just made (关注礼, GS77): a customer
// gets one in a lifetime, and was not told of it here (review bea0966 F17…-11)
const got = ref('')
// a head office brand once: its outlets kept or ordered from go by the
// brand, to its page (docs/CHAIN_DESIGN.md §8.3)
const once = (list: MyStore[]) => list.filter((s, i) => !s.chain || list.findIndex(x => x.chain?.id === s.chain!.id) === i)
const kept = computed(() => once((stores.value ?? []).filter(s => s.favorite)))
const visited = computed(() => once((stores.value ?? []).filter(s => !s.favorite)))
const title = (s: MyStore) => s.chain ? pick(s.chain.name, s.chain.name_en) : sn(s)
const where = (s: MyStore) => s.chain ? `/mall/b/${s.chain.slug}` : storePath(s.slug)
const sub = (s: MyStore) => s.chain ? t('ls.fv.outlets', { n: s.chain.outlets ?? 1 }) : s.address
watch(() => me.profile?.id, async id => {
  if (!id) return
  try { stores.value = await myStores() } catch (e) { error.value = describe(e) }
}, { immediate: true })

// one press at a time for a store, and the list says so at once: the coupon's
// words may take a while to come (review 1184f67 F01-5)
const turning = reactive(new Set<string>())
async function toggle(s: MyStore) {
  if (turning.has(s.slug)) return
  error.value = got.value = ''
  turning.add(s.slug)
  let gift: Awaited<ReturnType<typeof followStore>>['gift']
  try {
    const on = !s.favorite
    gift = (await followStore(s.slug, on, 'store')).gift
    for (const x of stores.value ?? []) if (x === s || (s.chain && x.chain?.id === s.chain.id)) x.favorite = on
    if (me.profile) me.profile.favorites += on ? 1 : -1
  } catch (e) { error.value = followError(e); return } finally { turning.delete(s.slug) }
  const g = gift
  if (g) got.value = await import('../../coupons').then(m => t('cb.fg.toast', { c: m.couponTitle(g, g.currency) }), () => t('cb.fg.got'))
}
</script>

<template>
  <MePage :title="t('mf.title')" open>
    <MeIntro :title="t('mi.fav')" :sub="t('mi.fav_sub')" :icon="'M12 20s-7.5-4.6-7.5-10.1A4.3 4.3 0 0 1 12 7.2a4.3 4.3 0 0 1 7.5 2.7C19.5 15.4 12 20 12 20z'" />
    <div v-if="error" class="banner bad" data-testid="fav-error">{{ error }}</div>
    <div v-if="got" class="banner ok" data-testid="fav-gift">{{ got }}</div>
    <div v-if="!me.profile" class="card empty">{{ t('mf.no_store') }}<br /><router-link to="/account/login?next=/me/favorites" class="btn primary" style="margin-top:14px">{{ t('me.login') }}</router-link></div>
    <template v-else-if="stores">
      <div class="card me-rows"><router-link to="/plaza/following/list" data-testid="fav-people">{{ t('fo.me_people') }}<span class="v">›</span></router-link></div>
      <div v-if="!kept.length" class="card empty" data-testid="fav-empty">{{ t(visited.length ? 'mf.none' : 'mf.no_store') }}</div>
      <div v-else class="card list">
        <div v-for="s in kept" :key="s.slug" class="store" :data-chain="s.chain?.slug" data-testid="fav-store">
          <router-link :to="where(s)" class="lnk">
            <img v-small="90" v-if="s.logo_url" :src="s.logo_url" alt="" class="me-logo" /><span v-else class="me-logo">{{ title(s).slice(0, 1) }}</span>
            <span class="grow"><b>{{ title(s) }}</b><span class="small muted">{{ sub(s) }}</span></span>
          </router-link>
          <button data-help="fav-remove" class="pill" data-testid="fav-remove" @click="toggle(s)">{{ t('mf.unfav') }}</button>
        </div>
      </div>
      <template v-if="visited.length">
        <h3 class="me-sec">{{ t('mf.visited') }}</h3>
        <div class="card list">
          <div v-for="s in visited" :key="s.slug" class="store" :data-chain="s.chain?.slug" data-testid="visited-store">
            <router-link :to="where(s)" class="lnk">
              <img v-small="90" v-if="s.logo_url" :src="s.logo_url" alt="" class="me-logo" /><span v-else class="me-logo">{{ title(s).slice(0, 1) }}</span>
              <span class="grow"><b>{{ title(s) }}</b><span class="small muted">{{ sub(s) }}</span></span>
            </router-link>
            <button data-help="fav-add" class="pill red" data-testid="fav-add" @click="toggle(s)">{{ t('mf.fav') }}</button>
          </div>
        </div>
      </template>
    </template>
    <CustomerTabs active="home" />
  </MePage>
</template>

<style scoped>
.list { padding: 2px 14px; }
.store { display: flex; align-items: center; gap: 10px; padding: 10px 0; border-bottom: 1px solid var(--line); }
.lnk b { font-size: 14px; font-weight: 600; }
.store:last-child { border-bottom: 0; }
.lnk { display: flex; align-items: center; gap: 10px; flex: 1; min-width: 0; color: var(--ink); }
.lnk .grow { display: grid; } .lnk .small { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
/* a computer: the stores two by two */
@media (min-width: 1024px) {
  .list { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); column-gap: 32px; padding: 2px 18px; }
  .store:nth-last-child(2):nth-child(odd) { border-bottom: 0; }
}
/* and three from 1600 up (docs/PAGE_WIDTH.md) */
@media (min-width: 1600px) {
  .list { grid-template-columns: repeat(3, minmax(0, 1fr)); }
  .store { border-bottom: 1px solid var(--line); }
  .store:nth-child(3n+1):nth-last-child(-n+3), .store:nth-child(3n+1):nth-last-child(-n+3) ~ .store { border-bottom: 0; }
}
</style>
