<script setup lang="ts">
// "到店服务" in the marketplace (docs/BOOKING_DESIGN.md §13): stores that
// take bookings, nearest first, each saying when it has a free time
// ("今天 15:30 有空") and what its services start from ("₱300 起"). Only
// stores whose licences the platform checked are listed where their country
// asks for one (§9 of SERVICE_DESIGN). Asked with the customer's spot, a
// card may be at a place for ads (docs/MALL_ADS_DESIGN.md §18.4 point 6):
// marked “广告 ⓘ” as a store's card is, seen and opened sent back.
import { defineAsyncComponent, ref, watch } from 'vue'
import { get } from '../../api'
import { money, pick, t } from '../../i18n'
import { distanceText, type MallLoc } from '../../mall'
import type { MallService } from '../../service'
import { storePath } from '../../site'
import '../service/svcStrings2'
import '../service/homeStrings'
import '../signup/signupStrings'
import { adOpened, vAdSeen } from '../../tgAd'
// the box opens on a tap: its code and texts come then, not with the list
const AdWhy = defineAsyncComponent(() => import('./AdWhy.vue'))

const props = defineProps<{ loc: MallLoc }>()
const INDUSTRIES = ['', 'hair', 'nails', 'skin', 'massage', 'pet', 'photo', 'car', 'venue', 'fitness', 'tutor']
const industry = ref(''), list = ref<MallService[] | null>(null), failed = ref(false)
let seq = 0
async function load() {
  const p = new URLSearchParams({ industry: industry.value })
  const l = props.loc
  if (l.source === 'region' && l.region) { p.set('country', l.region.country_code); p.set('city', l.region.city) }
  else { p.set('lat', String(l.lat)); p.set('lng', String(l.lng)) }
  const n = ++seq
  failed.value = false
  try {
    const r = (await get<{ stores: MallService[] }>('/mall/services?' + p.toString())).stores
    if (n === seq) list.value = r
  } catch { if (n === seq) failed.value = true }
}
// the country too: a city of the same name elsewhere is another place (review 5b80f72 F11a-18)
watch(() => [props.loc.lat, props.loc.lng, props.loc.region?.country_code, props.loc.region?.city, industry.value].join('|'), load, { immediate: true })
const name = (s: MallService) => s.name_tr || pick(s.name, s.name_en)
const why = ref<MallService | null>(null)
function opened(s: MallService) { if (s.ad) adOpened(s.ad.token) }
function free(s: MallService) {
  if (!s.next_free) return ''
  return t(s.today ? 'bk.ms.free_today' : 'bk.ms.free_tomorrow', { time: s.next_free })
}
</script>

<template>
  <section class="msv" data-testid="mall-services">
    <div class="chips">
      <button v-for="k in INDUSTRIES" :key="k" :class="{ on: industry === k }" :data-industry="k" @click="industry = k">{{ k ? t('su.t.' + k) : t('ml.all') }}</button>
    </div>
    <p v-if="failed" class="state small">{{ t('ml.load_failed') }} <button class="btn link" @click="load">{{ t('retry') }}</button></p>
    <div v-else-if="!list" class="grid"><div v-for="i in 3" :key="i" class="skel"></div></div>
    <p v-else-if="!list.length" class="state" data-testid="mall-services-none">{{ t('bk.ms.none') }}</p>
    <div v-else class="grid">
      <router-link v-for="s in list" :key="s.slug" v-ad-seen="s.ad?.token" :to="storePath(s.slug)" class="sc" data-testid="mall-service" :data-slug="s.slug"
        :data-ad="s.ad ? '1' : undefined" @click="opened(s)">
        <div class="cover" :style="s.cover_url || s.logo_url ? { backgroundImage: `url(${s.cover_url || s.logo_url})` } : {}">
          <span v-if="free(s)" class="free" :class="{ today: s.today }" data-testid="mall-service-free">{{ free(s) }}</span></div>
        <div class="info">
          <b><span v-if="s.ad" class="ad" role="button" tabindex="0" :aria-label="t('tg.ad.why')" data-testid="mall-ad" @click.prevent.stop="why = s"
              @keydown.enter.prevent.stop="why = s">{{ t('tg.ad.label') }}<i aria-hidden="true">i</i></span>{{ name(s) }}</b>
          <div class="meta"><span v-if="s.rating != null" class="star">★ {{ s.rating.toFixed(1) }}</span>
            <span>{{ t('su.t.' + s.industry) }}</span>
            <span v-if="s.home" class="home" data-testid="mall-service-home">{{ t(s.visit ? 'hv.mall_both' : 'hv.at_home') }}</span>
            <span v-if="s.distance_m != null">{{ distanceText(s.distance_m) }}</span>
            <span v-else-if="s.district || s.city">{{ s.district || s.city }}</span></div>
          <div class="meta"><span v-if="s.from_price" class="from">{{ t('bk.ms.from', { price: money(s.from_price, s.currency) }) }}</span>
            <span>{{ t('bk.ms.staff', { n: s.staff }) }}</span>
            <span v-if="s.licensed.length" class="lic">✓ {{ t('bk.lc.registered') }}</span></div>
          <div v-if="s.tagline" class="tag">{{ s.tagline }}</div>
        </div>
      </router-link>
    </div>
    <AdWhy v-if="why?.ad" :ad="why.ad" @close="why = null" />
  </section>
</template>

<style scoped>
.msv { display: grid; gap: 12px; }
.chips { display: flex; gap: 6px; overflow-x: auto; padding-bottom: 2px; }
.chips button { flex: none; border: 1px solid var(--line); background: #fff; border-radius: 999px; padding: 5px 12px; font: inherit; font-size: 13px; cursor: pointer; color: var(--ink); }
.chips button.on { background: var(--red, #a02c20); border-color: var(--red, #a02c20); color: #fff; font-weight: 600; }
.grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(260px, 1fr)); gap: 12px; }
.skel { height: 180px; border-radius: 14px; background: linear-gradient(90deg, #f3ebe0, #faf5ee, #f3ebe0); }
.sc { display: grid; background: var(--paper, #fff); border: 1px solid var(--line); border-radius: 14px; overflow: hidden; color: var(--ink); text-decoration: none; }
.cover { height: 120px; background: #f4e7d3 center / cover no-repeat; position: relative; }
.ad { display: inline-flex; align-items: center; gap: 3px; font-size: 11px; font-weight: 600; padding: 0 4px 0 6px; margin-inline-end: 6px; border: 1px solid #c9b29a; border-radius: 5px; color: #7a6352; vertical-align: 2px; cursor: pointer; }
.ad i { font-style: normal; font-size: 9px; width: 11px; height: 11px; line-height: 9px; border: 1px solid currentColor; border-radius: 50%; display: inline-grid; place-items: center; }
.free { position: absolute; inset-inline-start: 8px; bottom: 8px; background: rgba(255,255,255,.92); color: var(--ink); border-radius: 999px; padding: 3px 10px; font-size: 12.5px; font-weight: 700; }
.free.today { background: #1f7a3f; color: #fff; }
.info { padding: 10px 12px; display: grid; gap: 4px; }
.info b { font-size: 15px; }
.home { color: #8a5a00; background: #fbf0d9; border-radius: 6px; padding: 0 6px; font-weight: 600; }
.meta { display: flex; gap: 8px; flex-wrap: wrap; font-size: 12.5px; color: var(--muted); }
.star { color: #b8862b; font-weight: 700; }
.from { color: var(--red, #a02c20); font-weight: 700; }
.lic { color: #1f7a3f; }
.tag { font-size: 12.5px; color: var(--muted); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.state { text-align: center; color: var(--muted); padding: 20px; }
@media (max-width: 600px) { .grid { grid-template-columns: minmax(0, 1fr); } }
</style>
