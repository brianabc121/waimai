<script setup lang="ts">
// One store that takes bookings, as “到店服务” lists it and as “全部” and the
// search show it in the marketplace: when it has a free time ("今天 15:30
// 有空") and what its services start from ("₱300 起"). At a place for ads
// (docs/MALL_ADS_DESIGN.md §18.4 point 6) it is marked “广告 ⓘ” as a store's
// card is, seen and opened sent back.
import { money, pick, t } from '../../i18n'
import { distanceText } from '../../mall'
import type { MallService } from '../../service'
import { storePath } from '../../site'
import '../service/svcStrings2'
import '../service/homeStrings'
import '../signup/signupStrings'
import { adOpened, vAdSeen } from '../../tgAd'

defineProps<{ store: MallService }>()
// why: the ⓘ of an ad was pressed
const emit = defineEmits<{ why: [] }>()
const name = (s: MallService) => s.name_tr || pick(s.name, s.name_en)
function opened(s: MallService) { if (s.ad) adOpened(s.ad.token) }
function free(s: MallService) {
  if (!s.next_free) return ''
  return t(s.today ? 'bk.ms.free_today' : 'bk.ms.free_tomorrow', { time: s.next_free })
}
</script>

<template>
  <router-link v-ad-seen="store.ad?.token" :to="storePath(store.slug)" class="sc" data-testid="mall-service" :data-slug="store.slug"
    :data-ad="store.ad ? '1' : undefined" @click="opened(store)">
    <div class="cover" :style="store.cover_url || store.logo_url ? { backgroundImage: `url(${store.cover_url || store.logo_url})` } : {}">
      <span v-if="free(store)" class="free" :class="{ today: store.today }" data-testid="mall-service-free">{{ free(store) }}</span></div>
    <div class="info">
      <b><span v-if="store.ad" class="ad" role="button" tabindex="0" :aria-label="t('tg.ad.why')" data-testid="mall-ad" @click.prevent.stop="emit('why')"
          @keydown.enter.prevent.stop="emit('why')">{{ t('tg.ad.label') }}<i aria-hidden="true">i</i></span>{{ name(store) }}</b>
      <div class="meta"><span v-if="store.rating != null" class="star">★ {{ store.rating.toFixed(1) }}</span>
        <span>{{ t('su.t.' + store.industry) }}</span>
        <span v-if="store.home" class="home" data-testid="mall-service-home">{{ t(store.visit ? 'hv.mall_both' : 'hv.at_home') }}</span>
        <span v-if="store.distance_m != null">{{ distanceText(store.distance_m) }}</span>
        <span v-else-if="store.district || store.city">{{ store.district || store.city }}</span></div>
      <div class="meta"><span v-if="store.from_price" class="from">{{ t('bk.ms.from', { price: money(store.from_price, store.currency) }) }}</span>
        <span>{{ t('bk.ms.staff', { n: store.staff }) }}</span>
        <span v-if="store.licensed.length" class="lic">✓ {{ t('bk.lc.registered') }}</span></div>
      <div v-if="store.tagline" class="tag">{{ store.tagline }}</div>
    </div>
  </router-link>
</template>

<style scoped>
.sc { display: grid; align-content: start; background: var(--paper, #fff); border: 1px solid var(--line); border-radius: 14px; overflow: hidden; color: var(--ink); text-decoration: none; }
.cover { height: 120px; background: #f4e7d3 center / cover no-repeat; position: relative; }
.ad { display: inline-flex; align-items: center; gap: 3px; font-size: 11px; font-weight: 600; padding: 0 4px 0 6px; margin-inline-end: 6px; border: 1px solid #c9b29a; border-radius: 5px; color: #7a6352; vertical-align: 2px; cursor: pointer; }
.ad i { font-style: normal; font-size: 9px; width: 11px; height: 11px; line-height: 9px; border: 1px solid currentColor; border-radius: 50%; display: inline-grid; place-items: center; }
.free { position: absolute; inset-inline-start: 8px; bottom: 8px; background: rgba(255,255,255,.92); color: var(--ink); border-radius: 999px; padding: 3px 10px; font-size: 12.5px; font-weight: 700; }
.free.today { background: #1f7a3f; color: #fff; }
.info { padding: 10px 12px; display: grid; gap: 4px; min-width: 0; }
.info b { font-size: 15px; }
.home { color: #8a5a00; background: #fbf0d9; border-radius: 6px; padding: 0 6px; font-weight: 600; }
.meta { display: flex; gap: 8px; flex-wrap: wrap; font-size: 12.5px; color: var(--muted); }
.star { color: #b8862b; font-weight: 700; }
.from { color: var(--red, #a02c20); font-weight: 700; }
.lic { color: #1f7a3f; }
.tag { font-size: 12.5px; color: var(--muted); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
</style>
