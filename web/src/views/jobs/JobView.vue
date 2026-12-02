<script setup lang="ts">
// One job (docs/SECONDHAND_JOBS_DESIGN.md §7.3, screen 07): the pay, the
// certified store, where the work is, the hours and the rest, the platform's
// promise, and at the bottom report, share and apply. Coming back from the
// card page with ?apply=1 opens the apply sheet again.
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { loadCustomer, loginRoute } from '../../customer'
import { intlTag, t } from '../../i18n'
import { JOB_REPORT_REASONS, brandName, distText, gigText, indName, jobDetail, jobError, langName, payText, perkName, personArea, promiseText, reportJob, statusName, storeTrust, tagsOf, type JobDetail } from '../../jobs'
import { mall } from '../../mall'
import { googleMapsLink } from '../../maps'
import { storePath } from '../../site'
import MePage from '../me/MePage.vue'
import ApplySheet from './ApplySheet.vue'
import JobReport from './JobReport.vue'

const props = defineProps<{ id: string }>()
const route = useRoute(), router = useRouter()
const job = ref<JobDetail | null>(null)
const error = ref(''), note = ref('')
const applying = ref(false), reporting = ref(false)

async function load() {
  const l = mall.loc
  try { job.value = await jobDetail(Number(props.id), l?.lat, l?.lng) } catch (e) { error.value = jobError(e) }
}
// back from the card page with "回去投递" (?apply=1): the sheet opens again
onMounted(async () => {
  await load()
  if (route.query.apply !== '1') return
  void router.replace({ path: route.path })
  const j = job.value
  if (j && j.phase === 'open' && !j.applied && await loadCustomer()) applying.value = true
})

const open = computed(() => job.value?.phase === 'open')
const hours = computed(() => {
  const j = job.value
  if (!j) return []
  // a one-off job: each of its days (docs/OPEN_HIRING_DESIGN.md §6.2)
  const out = (j.gig_dates ?? []).map(d => gigText([d]))
  if (j.gig_hours) out.push(t('jb.gig_hours', { n: j.gig_hours }))
  out.push(...j.shifts.map(s => `${s.name} ${s.start}–${s.end}`))
  if (j.hours_note) out.push(j.hours_note)
  if (j.days_week) out.push(t('jb.days_week', { n: j.days_week }))
  if (j.hours_week) out.push(t('jb.hours_week', { n: j.hours_week }))
  return out
})
const expires = computed(() => job.value ? new Date(job.value.expires_at).toLocaleDateString(intlTag(), { month: 'short', day: 'numeric' }) : '')
const say = (s: string) => { note.value = s; window.setTimeout(() => { note.value = '' }, 2600) }

async function signedIn(): Promise<boolean> {
  if (await loadCustomer()) return true
  void router.push(loginRoute(router.currentRoute.value.fullPath))
  return false
}
async function apply() {
  const j = job.value
  if (!j) return
  if (j.applied) { void router.push(`/me/jobs/${j.applied.id}`); return }
  if (await signedIn()) applying.value = true
}
async function report() { if (await signedIn()) reporting.value = true }
async function share() {
  const url = location.origin + `/jobs/${props.id}`
  try {
    if (navigator.share) { await navigator.share({ title: job.value?.title, url }); return }
    await navigator.clipboard.writeText(url); say(t('jb.copied'))
  } catch { /* the reader closed the share sheet */ }
}
function applied(id: number) { applying.value = false; say(t('jb.apply_done')); void router.push(`/me/jobs/${id}`) }
</script>

<template>
  <MePage :title="t('jb.detail')" open back="/jobs" active="plaza">
    <div v-if="error" class="banner bad" data-testid="job-error">{{ error }}</div>
    <div v-else-if="!job" class="muted">{{ t('loading') }}</div>
    <template v-else>
      <div class="card top" data-testid="job-detail">
        <div class="jt"><h1>{{ job.title }}</h1><b class="pay" data-testid="job-pay">{{ payText(job) }}</b></div>
        <div class="jtags"><span v-for="(x, i) in tagsOf(job)" :key="i" :class="{ hot: x.hot, gig: x.gig }">{{ x.text }}</span><span>{{ t('jb.headcount', { n: job.headcount }) }}</span></div>
        <p v-if="job.pay_note" class="small muted">{{ job.pay_note }}</p>
        <p v-if="!open" class="banner warn small">{{ job.phase === 'full' ? t('jb.full') : t('jb.closed') }}</p>
      </div>

      <!-- a person: what they go by, "个人发布", their phone checked, how long here, their hires; no link (§10) -->
      <div v-if="job.store.person" class="card store" data-testid="job-person-card">
        <span class="logo person" aria-hidden="true"><svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"><circle cx="12" cy="8" r="3.5" /><path d="M5 20a7 7 0 0 1 14 0" /></svg></span>
        <span class="grow"><b>{{ brandName(job.store.brand) }}<em class="pbg">{{ t('jb.p.badge') }}</em></b>
          <small class="pc">{{ storeTrust(job.store) }}</small><small class="muted">{{ t('jb.p.note') }}</small></span>
      </div>
      <router-link v-else-if="job.store.brand.slug" :to="storePath(job.store.brand.slug)" class="card store" data-testid="job-store">
        <img v-if="job.store.brand.logo" class="logo" :src="job.store.brand.logo" alt="" />
        <span v-else-if="job.store.hire_only" class="logo gold">{{ brandName(job.store.brand).slice(0, 1) }}</span>
        <span v-else class="logo" :style="{ background: job.store.brand.color || '#9b1c1c' }">{{ brandName(job.store.brand).slice(0, 1) }}</span>
        <span class="grow"><b>{{ brandName(job.store.brand) }}<small v-if="job.store.rating"> ★{{ job.store.rating.toFixed(1) }}</small>
          <em v-if="job.store.hire_only" class="biz" data-testid="job-biz">{{ t('jb.ho.badge') }}</em></b>
          <small v-if="job.store.hire_only" class="bizc">{{ job.store.industry ? indName(job.store.industry) + ' · ' : '' }}{{ storeTrust(job.store) }}</small>
          <small v-else :class="job.store.new ? 'warnc' : 'okc'">{{ storeTrust(job.store) }}</small></span>
        <span class="go">{{ job.store.hire_only ? t('jb.ho.page') : t('jb.store_page') }} ›</span>
      </router-link>

      <div class="card">
        <h2>{{ t('jb.place') }}</h2>
        <template v-if="job.store.person">
          <p class="addr" data-testid="job-area">{{ personArea(job.store) }}</p>
          <p class="small muted"><template v-if="job.distance_m !== undefined">{{ t('jb.away', { d: distText(job.distance_m) }) }} · </template>{{ t('jb.p.area_note') }}</p>
        </template>
        <template v-else>
        <p class="addr">{{ job.store.address || [job.store.district, job.store.city].filter(Boolean).join(', ') }}</p>
        <p class="small muted"><template v-if="job.distance_m !== undefined">{{ t('jb.away', { d: distText(job.distance_m) }) }} · </template>
          <a v-if="job.store.lat != null && job.store.lng != null" :href="googleMapsLink(job.store.lat, job.store.lng)" target="_blank" rel="noopener" data-testid="job-map">{{ t('jb.map') }}</a></p>
        </template>
      </div>

      <div class="card rows">
        <div v-if="hours.length"><span>{{ t('jb.hours') }}</span><p>{{ hours.join(' · ') }}</p></div>
        <div v-if="job.perks.length"><span>{{ t('jb.perks') }}</span><p>{{ job.perks.map(perkName).join(' · ') }}</p></div>
        <div v-if="job.langs.length"><span>{{ t('jb.langs') }}</span><p>{{ job.langs.map(l => langName(l.code) + (l.level === 'fluent' ? '（' + t('jb.level.fluent') + '）' : '')).join(' · ') }}</p></div>
        <div><span>{{ t('jb.experience') }}</span><p>{{ t('jb.exp.' + job.experience) }}</p></div>
        <div><span>{{ t('jb.permit') }}</span><p data-testid="job-permit">{{ t('jb.permit.' + job.permit) }}</p></div>
      </div>

      <div v-if="job.body" class="card"><h2>{{ t('jb.body') }}</h2><p class="body" :lang="job.lang || undefined">{{ job.body }}</p></div>
      <div v-if="job.photos.length" class="card"><h2>{{ t('jb.photos') }}</h2>
        <div class="photos"><a v-for="(p, i) in job.photos" :key="i" :href="p.url" target="_blank" rel="noopener"><img :src="p.url" alt="" /></a></div></div>

      <div class="card promise" data-testid="job-promise"><b>🛡 {{ t('jb.promise') }}</b>
        <p>{{ promiseText(job.store) }}</p>
        <p v-if="job.store.hire_only" class="hon" data-testid="job-ho-note">{{ t('jb.ho.note') }}</p></div>
      <p class="small muted exp">{{ t('jb.expires', { day: expires }) }}</p>

      <div class="jbar">
        <button type="button" class="ic" data-testid="job-report" @click="report">{{ t('jb.report') }}</button>
        <button type="button" class="ic" data-testid="job-share" @click="share">{{ t('jb.share') }}</button>
        <button v-if="job.applied" type="button" class="btn primary grow" data-testid="job-applied" @click="apply">{{ t('jb.applied_go') }} · {{ statusName(job.applied.status) }}</button>
        <button v-else type="button" class="btn primary grow" :disabled="!open" data-testid="job-apply" @click="apply">{{ t('jb.apply') }}</button>
      </div>
    </template>
    <ApplySheet v-if="applying && job" :job="job" @close="applying = false" @done="applied" />
    <JobReport v-if="reporting && job" :reasons="JOB_REPORT_REASONS" :send="(r, n) => reportJob(job!.id, r, n)" @close="reporting = false" @done="reporting = false; say(t('jb.r.done'))" />
    <div v-if="note" class="jnote" role="status" data-testid="job-note">{{ note }}</div>
  </MePage>
</template>

<style scoped>
.top { display: grid; gap: 8px; }
.jt { display: flex; align-items: baseline; justify-content: space-between; gap: 10px; flex-wrap: wrap; }
h1 { margin: 0; font-size: 19px; }
.pay { color: var(--red, #9b1c1c); font-size: 19px; font-weight: 800; white-space: nowrap; }
.jtags { display: flex; flex-wrap: wrap; gap: 6px; }
.jtags span { font-size: 12px; padding: 1px 8px; border-radius: 6px; background: #f2ebe0; color: #6b5a48; }
.jtags span.hot { background: #fbe9c8; color: #9a5b00; }
.jtags span.gig { background: #e8eefb; color: #3a5a9b; }
.logo.gold { background: linear-gradient(135deg, #f8d98a, #e9b44c); color: #8a3b12; }
.biz { font-style: normal; font-size: 11px; font-weight: 500; padding: 0 6px; border-radius: 4px; background: #dff3f0; color: #17766b; margin-inline-start: 6px; vertical-align: 1px; }
.bizc { color: #17766b; }
.logo.person { background: #e8eefb; color: #3a5a9b; }
.pbg { font-style: normal; font-size: 11px; font-weight: 500; padding: 0 6px; border-radius: 4px; background: #e8eefb; color: #3a5a9b; margin-inline-start: 6px; vertical-align: 1px; }
.pc { color: #2f6a47; }
.hon { color: #5f6f64; font-size: 12px !important; }
.store { display: flex; align-items: center; gap: 10px; color: var(--ink); text-decoration: none; }
.logo { flex: none; width: 42px; height: 42px; border-radius: 10px; object-fit: cover; display: grid; place-items: center; color: #fff; font-weight: 700; font-size: 18px; }
.grow { flex: 1; min-width: 0; }
.store b { display: block; font-size: 15px; }
.store small { display: block; font-size: 12px; margin-top: 2px; }
.okc { color: #23784b; }
.warnc { color: #9a5b00; }
.go { flex: none; color: var(--muted); font-size: 13px; }
.addr { margin: 4px 0; }
.rows { display: grid; gap: 10px; }
.rows > div { display: grid; grid-template-columns: 80px minmax(0, 1fr); gap: 10px; }
.rows span { color: var(--muted); font-size: 13px; }
.rows p { margin: 0; }
.body { white-space: pre-wrap; margin: 6px 0 0; line-height: 1.6; }
.photos { display: grid; grid-template-columns: repeat(3, 1fr); gap: 6px; margin-top: 8px; }
.photos img { width: 100%; aspect-ratio: 1; object-fit: cover; border-radius: 8px; display: block; }
.promise { background: #eef6f0 !important; color: #2f6a47; }
.promise p { margin: 4px 0 0; font-size: 13px; line-height: 1.6; }
.exp { text-align: center; margin: 0 0 70px; }
.jbar { position: fixed; left: 0; right: 0; bottom: 0; z-index: 30; display: flex; gap: 10px; align-items: center; padding: 10px 14px calc(10px + env(safe-area-inset-bottom)); background: var(--paper); border-top: 1px solid #efe3d1; }
.jbar .ic { border: 0; background: none; color: var(--muted); cursor: pointer; font-size: 13px; padding: 6px; }
.jbar .btn.grow { min-height: 44px; font-size: 15px; }
.jnote { position: fixed; left: 50%; bottom: calc(86px + env(safe-area-inset-bottom)); transform: translateX(-50%); z-index: 95; max-width: calc(100% - 32px); background: rgba(30, 20, 14, .88); color: #fff; padding: 9px 16px; border-radius: 10px; font-size: 14px; }
@media (min-width: 768px) {
  .jbar { position: sticky; border-radius: 12px; border: 1px solid #efe3d1; }
  .exp { margin-bottom: 0; }
}
</style>
