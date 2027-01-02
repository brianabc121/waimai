<script setup lang="ts">
// A job in a list (docs/SECONDHAND_JOBS_DESIGN.md §7.3), a card of its own
// with four lines since 2027-01-02 (docs/JOBS_RESEARCH_DESIGN.md §3): the
// title and ♡; the pay, and what a one-off job of several days comes to; what
// matches one's job card in green with a tick, meals and housing in yellow,
// the rest grey; who hires, how lately they came, how soon they answer, and
// how far. to: where it goes (on a computer, beside the list: JobsHome); on:
// it is the one shown beside the list; act: with ♡, and "投递" at the end of
// the pay where the job is not shown beside the list (a phone, an iPad); pick:
// a tap only says so (the map moves to it); cal: in the calendar, its hours
// and days instead of the marks. An ad is the same with “广告 ⓘ” after the
// title (docs/LISTING_ADS_DESIGN.md TG69); opening it sends its token back.
import { computed } from 'vue'
import type { RouteLocationRaw } from 'vue-router'
import { t } from '../../i18n'
import { answersFast, brandName, cameText, distText, gigSum, gigWhen, jobChips, payText, postedAgo, type JobCard } from '../../jobs'
import { adOpened, vAdSeen } from '../../tgAd'
import { wide } from '../../wide'
import AdMark from '../mall/AdMark.vue'
import JobFav from './JobFav.vue'
import JobLogo from './JobLogo.vue'

const props = defineProps<{ job: JobCard; applied?: boolean; to?: RouteLocationRaw; on?: boolean; act?: boolean; pick?: boolean; cal?: boolean }>()
const emit = defineEmits<{ apply: []; pick: []; say: [words: string] }>()
const chips = computed(() => jobChips(props.job))
const sum = computed(() => gigSum(props.job))
const came = computed(() => cameText(props.job.store))
const open = computed(() => props.job.phase === 'open')
// not open any more, or sent already: said where "投递" would be
const state = computed(() => props.applied ? t('jb.applied') : props.job.phase === 'full' ? t('jb.full') : open.value ? '' : t('jb.closed'))
function opened(e: MouseEvent) {
  if (props.job.ad) adOpened(props.job.ad.token)
  // (opened in a tab of its own, it still opens)
  if (props.pick && !e.ctrlKey && !e.metaKey && !e.shiftKey) { e.preventDefault(); emit('pick') }
}
</script>

<template>
  <article v-ad-seen="job.ad?.token" class="jitem" :class="{ dim: !open, on }" data-testid="job-item" :data-id="job.id" :data-fit="job.fit ? job.fit.miss : undefined" :data-ad="job.ad ? '1' : undefined">
    <div class="jt"><router-link :to="to ?? `/jobs/${job.id}`" class="ttl" :aria-current="on ? 'true' : undefined" @click.capture="opened">{{ job.title }}</router-link>
      <AdMark v-if="job.ad" :ad="job.ad" /><JobFav v-if="act" :job="job" class="fv" @say="w => emit('say', w)" /></div>
    <div class="jp">
      <span class="pw"><b class="pay">{{ payText(job) }}</b><small v-if="sum" class="sum" data-testid="job-item-sum">{{ sum }}</small></span>
      <span v-if="state" class="when" :class="{ ok: applied }">{{ state }}</span>
      <button v-else-if="act && !wide" type="button" class="go" data-testid="job-item-apply" @click="emit('apply')">{{ t('jb.apply') }}</button>
    </div>
    <div v-if="cal" class="jc" data-testid="job-item-when"><svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><circle cx="12" cy="12" r="8.5" /><path d="M12 7.5V12l3 2" /></svg>{{ gigWhen(job) }}</div>
    <div v-else-if="chips.length" class="jk"><span v-for="(x, i) in chips" :key="i" :class="x.tone">{{ x.tone === 'yes' ? '✓ ' : '' }}{{ x.text }}</span></div>
    <div class="js">
      <JobLogo :store="job.store" :size="22" />
      <span class="sn">{{ brandName(job.store.brand) }}</span>
      <span v-if="job.store.person" class="badge person" data-testid="job-person">{{ t('jb.f.poster_person') }}</span>
      <span v-else-if="job.store.hire_only" class="badge biz" data-testid="job-biz">{{ t('jb.ho.badge') }}</span>
      <span v-else-if="job.store.new" class="badge new">{{ t('jb.new_short') }}</span>
      <span v-if="came" class="came" :class="{ lately: (job.store.came_days ?? 9) < 2 }">{{ came }}<template v-if="answersFast(job.store)"> · {{ t('jb.ans.fast') }}</template></span>
      <span v-else class="came none">{{ postedAgo(job.at) }}</span>
      <span v-if="job.distance_m !== undefined" class="km">{{ distText(job.distance_m) }}</span>
    </div>
  </article>
</template>

<style scoped>
.jitem { position: relative; display: grid; grid-template-columns: minmax(0, 1fr); gap: 6px; padding: 12px 13px 11px; border: 1.5px solid #eee0cb; border-radius: 14px; background: var(--paper); box-shadow: 0 2px 8px rgba(90, 40, 15, .05); color: var(--ink); min-width: 0; }
.jitem.dim > * { opacity: .62; }
/* the one shown beside the list on a computer (docs/PLAZA_PC_DESIGN.md §10) */
.jitem.on { border-color: var(--red); background: #fff6ec; box-shadow: 0 4px 16px rgba(160, 44, 32, .14); }
.jt { display: flex; align-items: flex-start; gap: 8px; min-width: 0; }
/* the whole card opens the job; ♡, "投递" and the ad's mark lie over it */
.ttl { flex: 1; min-width: 0; color: inherit; text-decoration: none; font-size: 16.5px; font-weight: 700; line-height: 1.35; overflow: hidden; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow-wrap: anywhere; }
.ttl::after { content: ""; position: absolute; inset: 0; border-radius: 13px; }
.ttl:focus-visible { outline: 0; }
.ttl:focus-visible::after { outline: 2px solid var(--red); outline-offset: 1px; }
.fv, .go, .jt :deep(.admark) { position: relative; z-index: 1; }
.jt :deep(.admark) { margin-top: 2px; }
.fv { margin: -5px -6px -5px 0; }
.jp { display: flex; align-items: center; gap: 10px; min-width: 0; }
.pw { flex: 1; min-width: 0; display: flex; flex-wrap: wrap; align-items: baseline; gap: 0 10px; }
.pay { max-width: 100%; color: var(--red); font-size: 19px; line-height: 1.25; font-weight: 800; white-space: nowrap; }
/* beside "投递": a long one takes a second line sooner than being cut */
.pw:has(+ .go) .pay { white-space: normal; }
.sum { font-size: 13px; color: #8a4b12; }
.when { flex: none; color: var(--muted); font-size: 12.5px; }
.when.ok { color: #1f7a4a; font-weight: 600; }
.go { flex: none; min-height: 30px; padding: 0 15px; border: 0; border-radius: 999px; background: var(--red); color: #fff; font: inherit; font-size: 14px; font-weight: 700; cursor: pointer; }
/* as many marks as one line holds, each whole */
.jk { display: flex; flex-wrap: wrap; gap: 6px; height: 22px; overflow: hidden; }
.jk > * { flex: none; max-width: 100%; box-sizing: border-box; height: 22px; padding: 0 8px; border-radius: 6px; background: #f3eadc; color: #6b5a48; font-size: 12.5px; line-height: 22px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.jk .yes { background: #e4f4ea; color: #1f7a4a; font-weight: 600; }
.jk .hot { background: #fdeecb; color: #8f5600; font-weight: 600; }
/* in the calendar: when it is */
.jc { display: flex; align-items: baseline; gap: 5px; font-size: 13.5px; line-height: 1.45; color: #6b5a48; overflow-wrap: anywhere; }
.jc svg { flex: none; align-self: flex-start; margin-top: 3px; color: #a48a73; }
/* how lately they came gives way first, then the name; never the distance */
.js { display: flex; align-items: center; gap: 6px; min-width: 0; font-size: 13px; color: var(--muted); }
.sn { flex: 0 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: #5b4636; }
.badge { flex: none; box-sizing: border-box; max-width: 8em; overflow: hidden; text-overflow: ellipsis; font-size: 11px; line-height: 17px; padding: 0 5px; border-radius: 4px; white-space: nowrap; }
.badge.new { background: #fbe9c8; color: #9a5b00; }
.badge.biz { background: #dff3f0; color: #17766b; }
.badge.person { background: #e8eefb; color: #3a5a9b; }
.came { flex: 0 30 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.came:not(.none)::before { content: ""; display: inline-block; width: 7px; height: 7px; margin-inline-end: 5px; border-radius: 50%; background: #c9b9a3; vertical-align: 1px; }
.came.lately { color: #2f7d53; }
.came.lately::before { background: #31a566; }
.km { flex: none; margin-inline-start: auto; color: #5b4636; }
@media (min-width: 768px) { .ttl { display: block; text-overflow: ellipsis; white-space: nowrap; } }
@media (min-width: 1024px) { .jitem { gap: 4px; padding: 9px 14px; } }
@media (hover: hover) and (min-width: 1024px) {
  .jitem { transition: border-color .15s ease, box-shadow .15s ease; }
  .jitem:not(.on):hover { border-color: #dcc095; box-shadow: 0 5px 14px rgba(90, 40, 15, .11); }
}
</style>
