<script setup lang="ts">
// A job in a list (docs/SECONDHAND_JOBS_DESIGN.md §7.3): the title and the
// pay first, the tags, then the store with its trust, distance and when.
// to: where it goes (on a computer, beside the list: JobsHome); on: it is
// the one shown beside the list. An ad is the same card with “广告 ⓘ”
// after the title (docs/LISTING_ADS_DESIGN.md TG69); opening it sends its
// token back.
import type { RouteLocationRaw } from 'vue-router'
import { t } from '../../i18n'
import { brandName, catIcon, dayAgo, distText, payText, tagsOf, type JobCard } from '../../jobs'
import { adOpened, vAdSeen } from '../../tgAd'
import AdMark from '../mall/AdMark.vue'

// the title has its kind of job's picture; the poster's line says what it
// is: a verified store, a new store, or a business that only hires
// (docs/OPEN_HIRING_DESIGN.md §5.3)
const props = defineProps<{ job: JobCard; applied?: boolean; to?: RouteLocationRaw; on?: boolean }>()
function opened() { if (props.job.ad) adOpened(props.job.ad.token) }
</script>

<template>
  <router-link v-ad-seen="job.ad?.token" :to="to ?? `/jobs/${job.id}`" class="jitem" :class="{ dim: job.phase !== 'open', on }" :aria-current="on ? 'true' : undefined" data-testid="job-item" :data-id="job.id"
    :data-ad="job.ad ? '1' : undefined" @click="opened">
    <div class="jt"><b class="ttl"><svg class="ci" viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path :d="catIcon(job.category)" /></svg>{{ job.title }}</b><AdMark v-if="job.ad" :ad="job.ad" /><b class="pay">{{ payText(job) }}</b></div>
    <div class="jtags"><span v-for="(x, i) in tagsOf(job)" :key="i" :class="{ hot: x.hot, gig: x.gig }">{{ x.text }}</span></div>
    <div class="js">
      <span v-if="job.store.person" class="logo person" aria-hidden="true"><svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="12" cy="8" r="3.5" /><path d="M5 20a7 7 0 0 1 14 0" /></svg></span>
      <img v-small="60" v-else-if="job.store.brand.logo" class="logo" :src="job.store.brand.logo" alt="" loading="lazy" decoding="async" />
      <span v-else-if="job.store.hire_only" class="logo gold">{{ brandName(job.store.brand).slice(0, 1) }}</span>
      <span v-else class="logo" :style="{ background: job.store.brand.color || '#9b1c1c' }">{{ brandName(job.store.brand).slice(0, 1) }}</span>
      <span class="sn">{{ brandName(job.store.brand) }}</span>
      <span v-if="job.store.person" class="badge person" data-testid="job-person">{{ t('jb.p.badge') }}</span>
      <span v-else-if="job.store.hire_only" class="badge biz" data-testid="job-biz">{{ t('jb.ho.badge') }}</span>
      <span v-else-if="job.store.new" class="badge new">{{ t('jb.new_store', { n: job.store.days }) }}</span>
      <span v-else class="badge ok">{{ t('jb.cert') }}</span>
      <span v-if="job.store.rating" class="muted">★{{ job.store.rating.toFixed(1) }}</span>
      <span v-if="job.distance_m !== undefined" class="muted">{{ distText(job.distance_m) }}</span>
      <span class="when" :class="{ ok: applied }">{{ applied ? t('jb.applied') : job.phase === 'full' ? t('jb.full') : job.phase !== 'open' ? t('jb.closed') : dayAgo(job.at) }}</span>
    </div>
  </router-link>
</template>

<style scoped>
.jitem { display: grid; gap: 8px; padding: 12px 14px; border-radius: 12px; background: var(--paper); box-shadow: 0 3px 12px rgba(90, 40, 15, .08); color: var(--ink); text-decoration: none; }
.jitem.dim { opacity: .62; }
/* the one shown beside the list on a computer (docs/PLAZA_PC_DESIGN.md §10) */
.jitem.on { box-shadow: inset 0 0 0 1.5px var(--red), 0 3px 12px rgba(90, 40, 15, .1); }
@media (hover: hover) and (min-width: 1024px) {
  .jitem { transition: box-shadow .15s ease; }
  .jitem:not(.on):hover { box-shadow: inset 0 0 0 1px #e3cfb3, 0 6px 16px rgba(90, 40, 15, .12); }
  .jitem:focus-visible { outline: 2px solid var(--red); outline-offset: 2px; }
}
.jt { display: flex; align-items: baseline; justify-content: space-between; gap: 10px; }
.ttl { font-size: 16px; font-weight: 600; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.pay { color: var(--red, #9b1c1c); font-size: 16px; font-weight: 800; white-space: nowrap; margin-inline-start: auto; }
.jt :deep(.admark) { align-self: center; margin-inline-start: -4px; }
.jtags { display: flex; flex-wrap: wrap; gap: 6px; }
.jtags span { font-size: 12px; padding: 1px 8px; border-radius: 6px; background: #f2ebe0; color: #6b5a48; }
.jtags span.hot { background: #fbe9c8; color: #9a5b00; }
.jtags span.gig { background: #e8eefb; color: #3a5a9b; }
.ci { flex: none; color: #b07d2a; margin-inline-end: 5px; vertical-align: -2px; }
.logo.gold { background: linear-gradient(135deg, #f8d98a, #e9b44c); color: #8a3b12; }
.badge.biz { background: #dff3f0; color: #17766b; }
.logo.person { background: #e8eefb; color: #3a5a9b; }
.badge.person { background: #e8eefb; color: #3a5a9b; }
.js { display: flex; align-items: center; gap: 6px; padding-top: 8px; border-top: 1px dashed #eadfcd; font-size: 13px; min-width: 0; }
.logo { flex: none; width: 24px; height: 24px; border-radius: 6px; object-fit: cover; display: grid; place-items: center; color: #fff; font-size: 13px; font-weight: 700; }
.sn { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.badge { flex: none; font-size: 11px; padding: 0 6px; border-radius: 4px; white-space: nowrap; }
.badge.ok { background: #e3f3ea; color: #23784b; }
.badge.new { background: #fbe9c8; color: #9a5b00; }
.muted { flex: none; color: var(--muted); }
.when { margin-inline-start: auto; flex: none; color: var(--muted); font-size: 12px; }
.when.ok { color: #23784b; }
</style>
