<script setup lang="ts">
// One job (docs/SECONDHAND_JOBS_DESIGN.md §7.3, screen 07), laid out anew on
// 2027-01-02 (docs/JOBS_RESEARCH_DESIGN.md §3): the pay and what it is in a
// few words; what one looks at first in four boxes; the job against one's
// own job card, line by line; what it is about; where it is on a small map,
// who hires and how soon they answer, what comes after applying, and the
// platform's promise; then the other jobs of the same store. On a phone ♡,
// share and apply stay at the bottom. "⋯" has the rest: to a group, report.
// Coming back from the card page with ?apply=1 opens the apply sheet again.
// pane: on the right of the jobs' list on a computer (docs/PLAZA_PC_DESIGN.md
// §10), it stays in view as the list goes down and scrolls on its own, its
// title and "投递" always in sight; from 1600 the map, who hires and the
// promise have a column of their own. Another job picked on the left, or of
// the same store (to: where those go), comes into the same pane.
import { computed, defineAsyncComponent, onActivated, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter, type RouteLocationRaw } from 'vue-router'
import { loadCustomer, loginRoute } from '../../customer'
import { intlTag, t } from '../../i18n'
import { JOB_REPORT_REASONS, askJob, jobDetail, jobError, kindName, payText, postedAgo, promiseText, reportJob, statusName, storeJobs, tagsOf, type JobAskQ, type JobCard, type JobDetail } from '../../jobs'
import { mall } from '../../mall'
import { storePath } from '../../site'
import { tablet, tall } from '../../wide'
import ApplySheet from './ApplySheet.vue'
import JobAsk from './JobAsk.vue'
import JobFav from './JobFav.vue'
import JobHirer from './JobHirer.vue'
import JobMatch from './JobMatch.vue'
import JobMore from './JobMore.vue'
import JobReport from './JobReport.vue'
import JobSteps from './JobSteps.vue'
import JobTiles from './JobTiles.vue'
import JobWhere from './JobWhere.vue'
import { useSay } from './say'

const props = defineProps<{ id: string | number; pane?: boolean; to?: (id: number) => RouteLocationRaw }>()
// applied: the job's id (the list marks jobs by it), not the application's (F11b-3)
const emit = defineEmits<{ applied: [jobID: number] }>()
const route = useRoute(), router = useRouter()
const job = ref<JobDetail | null>(null)
const error = ref(''), { note, say } = useSay()
const applying = ref(false), reporting = ref(false)
// "发到群" (docs/USER_GROUP_DESIGN.md §15): the job's card, to a group the reader is in
const SendToGroup = defineAsyncComponent(() => import('../groups/SendToGroup.vue'))
const toGroup = ref(false)
const scroller = ref<HTMLElement | null>(null)

let seq = 0
async function load() {
  const n = ++seq, l = mall.loc
  try {
    const j = await jobDetail(Number(props.id), l?.lat, l?.lng)
    if (n === seq) { job.value = j; error.value = '' }
  } catch (e) { if (n === seq) error.value = jobError(e) }
}
// another job picked on the left: the pane shows it from its top
watch(() => props.id, () => {
  applying.value = false; reporting.value = false; allHere.value = false
  if (props.pane) scroller.value?.scrollTo({ top: 0 }); else window.scrollTo({ top: 0 })
  void load()
})
// kept while one looks at something else (the list keeps its pane): read again
// when it shows, so an application made or withdrawn elsewhere shows (F11b-4)
let shown = false
onActivated(() => { if (shown) { void load(); void loadHere() } shown = true })
// back from the card page with "回去投递" (?apply=1): the sheet opens again
onMounted(async () => {
  await load()
  if (route.query.apply !== '1') return
  void router.replace({ path: route.path })
  const j = job.value
  if (j && j.phase === 'open' && !j.applied && await loadCustomer()) applying.value = true
})

const open = computed(() => job.value?.phase === 'open')
// the line after the pay: what kind of job, how many, since and until when
const sum = computed(() => {
  const j = job.value
  return j ? [kindName(j.kind), t('jb.headcount', { n: j.headcount }), postedAgo(j.at), t('jb.expires', { day: expires.value })] : []
})
const promises = computed(() => job.value ? promiseText(job.value.store).split(' · ') : [])

// "这家还在招": the other jobs of the same store, a few, then all of them in
// place; nothing for a person's job or when there are none
const here = ref<JobCard[]>([]), allHere = ref(false)
const slug = computed(() => job.value && !job.value.store.person ? job.value.store.brand.slug : '')
let hereSeq = 0
async function loadHere() {
  const n = ++hereSeq, s = slug.value
  const list = s ? (await storeJobs(s).catch(() => null))?.jobs ?? [] : []
  if (n === hereSeq) here.value = list
}
watch(slug, () => { here.value = []; void loadHere() })
const others = computed(() => here.value.filter(j => j.id !== job.value?.id))
const shownHere = computed(() => allHere.value ? others.value : others.value.slice(0, props.pane ? tall.value ? 8 : 4 : tablet.value ? 4 : 3))
const expires = computed(() => job.value ? new Date(job.value.expires_at).toLocaleDateString(intlTag(), { month: 'short', day: 'numeric' }) : '')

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
// 先问一句: asked from here, and one stays here; the answer is told
const asking = ref(false)
async function ask(q: JobAskQ) {
  const j = job.value
  if (!j || asking.value || !await signedIn()) return
  asking.value = true
  try {
    const a = await askJob(j.id, q)
    j.asked = { id: a.id, thread_id: a.thread_id, answered: j.asked?.answered ?? false, qs: [...j.asked?.qs ?? [], q] }
    say(t('jb.asked_wait'))
  } catch (e) { say(jobError(e)); void load() }
  asking.value = false
}
function chat() { if (job.value?.asked) void router.push(`/me/jobs/${job.value.asked.id}`) }
async function report() { if (await signedIn()) reporting.value = true }
// no job card yet: to fill it in, and back here
async function fillCard() {
  if (await signedIn()) void router.push(`/me/jobs/card?back=${encodeURIComponent(`/jobs/${props.id}`)}`)
}
async function share() {
  const url = location.origin + `/jobs/${props.id}`
  try {
    if (navigator.share) { await navigator.share({ title: job.value?.title, url }); return }
    await navigator.clipboard.writeText(url); say(t('jb.copied'))
  } catch { /* the reader closed the share sheet */ }
}
// The pane says "已投递" at once, whatever page it comes back to (F11b-4);
// the application's id is only for the page it goes to.
function applied(appID: number) {
  applying.value = false; say(t('jb.apply_done'))
  const j = job.value
  if (j) { j.asked = undefined; j.applied = { id: appID, status: 'new', thread_id: j.applied?.thread_id ?? 0 }; emit('applied', j.id) }
  void router.push(`/me/jobs/${appID}`)
}
</script>

<template>
  <div class="jb" :class="{ pane }" data-testid="job-body" :data-id="id">
    <div v-if="error" class="banner bad" data-testid="job-error">{{ error }}</div>
    <div v-else-if="!job" class="muted jb-wait">{{ t('loading') }}</div>
    <template v-else>
      <div class="jb-head">
        <div class="card top" data-testid="job-detail" :data-id="job.id">
          <div class="tt"><h1>{{ job.title }}</h1>
            <JobMore v-if="!tablet" :group="open" @group="toGroup = true" @report="report" /></div>
          <div class="jt"><b class="pay" data-testid="job-pay">{{ payText(job) }}</b>
            <span class="sum"><template v-for="(x, i) in sum" :key="i">{{ i ? ' · ' : '' }}<span class="w">{{ x }}</span></template></span></div>
          <p v-if="job.pay_note" class="small muted">{{ job.pay_note }}</p>
          <p v-if="!open" class="banner warn small">{{ job.phase === 'full' ? t('jb.full') : t('jb.closed') }}</p>
        </div>
        <div class="jact">
          <div class="jbar">
            <JobFav :job="job" :label="!tablet" class="jfv" @say="say" />
            <JobMore v-if="tablet" share :group="open" @share="share" @group="toGroup = true" @report="report" />
            <button v-else type="button" class="ic" data-testid="job-share" @click="share"><svg viewBox="0 0 24 24" width="21" height="21" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 15V4M8 7.5 12 3.5l4 4M5 12.5v7h14v-7" /></svg><span>{{ t('jb.share') }}</span></button>
            <JobAsk btn :job="job" :busy="asking" @ask="ask" @chat="chat" />
            <button v-if="job.applied" type="button" class="btn primary grow" data-testid="job-applied" @click="apply">{{ t('jb.applied_go') }} · {{ statusName(job.applied.status) }}</button>
            <button v-else type="button" class="btn primary grow" :disabled="!open" data-testid="job-apply" @click="apply">{{ t('jb.apply') }}</button>
          </div>
          <small v-if="open && !job.applied" class="al">{{ t('jb.apply_line') }}</small>
        </div>
      </div>

      <div ref="scroller" class="jb-scroll">
        <div class="jb-main">
          <JobTiles :job="job" class="t4" />
          <JobMatch :job="job" />
          <button v-if="!job.fit && !pane" type="button" class="fill" data-testid="job-fill-card" @click="fillCard"><span>{{ t('jb.card_fit') }}</span><b>{{ t('jb.card_go') }} ›</b></button>
          <div v-if="job.body" class="card"><h2>{{ t('jb.body') }}</h2><p class="body" :lang="job.lang || undefined">{{ job.body }}</p></div>
          <div v-if="job.photos.length" class="card"><h2>{{ t('jb.photos') }}</h2>
            <div class="photos"><a v-for="(p, i) in job.photos" :key="i" :href="p.url" target="_blank" rel="noopener"><img v-small="230" :src="p.url" alt="" loading="lazy" /></a></div></div>
        </div>

        <div class="jb-side">
          <JobWhere :key="job.id" :job="job" />
          <JobHirer :job="job"><JobAsk :job="job" :busy="asking" @ask="ask" @chat="chat" /></JobHirer>
          <JobSteps :job="job" />
          <div class="card promise" data-testid="job-promise"><h2>{{ t('jb.promise') }}</h2>
            <ul><li v-for="(p, i) in promises" :key="i">{{ p }}</li></ul>
            <p v-if="job.store.hire_only" class="hon" data-testid="job-ho-note">{{ t('jb.ho.note') }}</p></div>
        </div>

        <section v-if="others.length" class="card also" data-testid="job-also">
          <h2>{{ t('jb.also') }}<small>{{ t('jb.store_jobs_n', { n: others.length }) }}</small></h2>
          <div class="alist">
            <router-link v-for="j in shownHere" :key="j.id" :to="to ? to(j.id) : `/jobs/${j.id}`" class="aj" data-testid="job-also-item" :data-id="j.id">
              <b>{{ j.title }}</b><span><i>{{ payText(j) }}</i>{{ tagsOf(j, true).map(x => x.text).join(' · ') }}</span></router-link>
          </div>
          <button v-if="shownHere.length < others.length" type="button" class="all" data-testid="job-also-all" @click="allHere = true">{{ t('jb.also_all', { n: others.length }) }}
            <svg viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m6 9 6 6 6-6" /></svg></button>
        </section>
      </div>
    </template>
    <ApplySheet v-if="applying && job" :job="job" @close="applying = false" @done="applied" />
    <SendToGroup v-if="toGroup && job" :card="{ k: 'job', id: job.id }" @close="toGroup = false" />
    <JobReport v-if="reporting && job" :reasons="JOB_REPORT_REASONS" :send="(r, n) => reportJob(job!.id, r, n)" @close="reporting = false" @done="reporting = false; say(t('jb.r.done'))" />
    <div v-if="note" class="jnote" role="status" data-testid="job-note">{{ note }}</div>
  </div>
</template>

<style scoped>
/* one column (a phone, an iPad): the cards one under another, as MePage lays them */
.jb { display: grid; grid-template-columns: minmax(0, 1fr); gap: 10px; min-width: 0; }
.jb-head, .jb-scroll, .jb-main, .jb-side { display: contents; }
.top { display: grid; gap: 4px; }
.top p { margin: 4px 0 0; }
.tt { display: flex; align-items: flex-start; gap: 8px; }
h1 { flex: 1; min-width: 0; margin: 0; font-size: 20px; line-height: 1.35; overflow-wrap: anywhere; }
.jt { display: grid; gap: 4px; }
.pay { color: var(--red, #9b1c1c); font-size: 23px; line-height: 1.3; font-weight: 800; }
.sum { font-size: 13px; line-height: 1.5; color: #6b5a48; }
.sum .w { display: inline-block; }
.card > h2 { margin: 0 0 6px; font-size: 16px; }
.card > h2 small { margin-inline-start: 8px; font-size: 13px; font-weight: 400; color: var(--muted); }
.fill { display: flex; align-items: center; gap: 10px; min-height: 0; padding: 11px 14px; border: 1px solid #efd9a4; border-radius: 12px; background: linear-gradient(90deg, #fdeec4, #fbf3dd); color: #6b4a1f; font: inherit; font-size: 14px; line-height: 1.4; text-align: start; cursor: pointer; }
.fill span { flex: 1; min-width: 0; }
.fill b { flex: none; color: var(--red); font-weight: 600; }
.body { white-space: pre-wrap; margin: 0; line-height: 1.7; overflow-wrap: anywhere; }
.photos { display: grid; grid-template-columns: repeat(3, 1fr); gap: 6px; }
.photos img { width: 100%; aspect-ratio: 1; object-fit: cover; border-radius: 8px; display: block; }
.grow { flex: 1; min-width: 0; }
.promise { background: #eef6f0 !important; color: #2f6a47; }
.promise ul { margin: 0; padding: 0; list-style: none; display: grid; gap: 5px; font-size: 13.5px; line-height: 1.5; }
.promise li { position: relative; padding-inline-start: 20px; }
.promise li::before { content: "✓"; position: absolute; inset-inline-start: 1px; }
.hon { margin: 8px 0 0; color: #5f6f64; font-size: 12.5px; line-height: 1.5; }
.alist { display: grid; grid-template-columns: minmax(0, 1fr); gap: 8px; }
.aj { display: grid; grid-template-columns: minmax(0, 1fr); gap: 3px; padding: 10px 14px; border: 1px solid #f0e5d4; border-radius: 12px; background: #fffdf8; color: var(--ink); text-decoration: none; }
.aj b { font-size: 15px; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.aj span { font-size: 13px; color: #6b5a48; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.aj i { font-style: normal; font-weight: 700; color: var(--red, #9b1c1c); margin-inline-end: 8px; }
.all { justify-self: start; display: inline-flex; align-items: center; gap: 3px; margin-top: 8px; padding: 4px 0; min-height: 0; border: 0; background: none; color: var(--red, #9b1c1c); font: inherit; font-size: 13.5px; cursor: pointer; }
/* ♡, share and apply: at the foot of a phone, at the foot of the column on an iPad */
.jact { order: 1; position: fixed; inset-inline: 0; bottom: 0; z-index: 30; padding: 9px 12px calc(9px + env(safe-area-inset-bottom)); background: var(--paper); border-top: 1px solid #efe3d1; }
.jbar { display: flex; gap: 8px; align-items: center; }
.jbar .ic { flex: 0 1 auto; display: inline-grid; grid-template-columns: minmax(0, auto); justify-items: center; gap: 1px; min-width: 34px; min-height: 0; padding: 0; border: 0; background: none; color: #6f5a4b; font: inherit; font-size: 11.5px; line-height: 1.3; cursor: pointer; }
.jbar .ic span { min-width: 0; max-width: min(58px, 100%); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.jbar .btn.grow { flex: 1 0 auto; min-height: 46px; padding-inline: 12px; font-size: 16px; font-weight: 700; }
.al { display: none; }
.jnote { position: fixed; left: 50%; bottom: calc(86px + env(safe-area-inset-bottom)); transform: translateX(-50%); z-index: 95; max-width: calc(100% - 32px); background: rgba(30, 20, 14, .88); color: #fff; padding: 9px 16px; border-radius: 10px; font-size: 14px; }
@media (max-width: 767px) {
  /* what the bar at the bottom covers */
  .jb { padding-bottom: 64px; }
}
@media (min-width: 768px) {
  .jb:not(.pane) .jact { position: sticky; border-radius: 12px; border: 1px solid #efe3d1; }
  .jt { display: flex; align-items: baseline; flex-wrap: wrap; column-gap: 12px; }
  .pay { white-space: nowrap; }
  .sum { font-size: 14px; }
  .body { max-width: 44em; }
  .photos { grid-template-columns: repeat(auto-fill, minmax(130px, 180px)); gap: 8px; }
  .alist { grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px; }
  .jfv { width: 44px; height: 44px; border: 1.5px solid #e3cfb3; background: var(--paper); }
}

/* beside the list on a computer: one card, in view as the page goes down; its
   title, its pay and "投递" stay at its top, the rest scrolls on its own when
   it is taller than the window leaves */
.jb.pane { position: sticky; top: 16px; max-height: var(--pane-h, calc(100vh - 32px)); min-height: 360px; display: flex; flex-direction: column; gap: 0; border-radius: 16px; background: var(--paper); box-shadow: 0 3px 14px rgba(90, 40, 15, .08); overflow: hidden; }
.pane > .banner, .pane .jb-wait { margin: 20px; }
.pane .card { box-shadow: none; padding: 0; background: none; border-radius: 0; }
.pane .jb-head { position: relative; z-index: 2; flex: none; display: flex; align-items: flex-start; gap: 20px; padding: 18px 24px 15px; border-bottom: 1px solid #f0e5d4; }
.pane .top { flex: 1; min-width: 0; gap: 3px; }
.pane h1 { font-size: 23px; line-height: 1.3; }
.pane .pay { font-size: 25px; line-height: 1.25; }
.pane .jact { position: static; order: 0; flex: none; max-width: 58%; display: grid; justify-items: end; gap: 7px; padding: 0; border: 0; background: none; }
.pane .jbar { gap: 10px; }
.pane .jbar .btn.grow { flex: none; min-width: 150px; min-height: 44px; }
.pane .jbar :deep(.ab) { min-height: 44px; }
.pane .jbar :deep(.askb .menu) { bottom: auto; top: calc(100% + 6px); }
.pane .al { display: block; font-size: 12.5px; line-height: 1.4; color: var(--muted); text-align: end; }
.pane .jb-scroll { flex: 1 1 auto; min-height: 0; overflow-y: auto; display: grid; grid-template-columns: minmax(0, 1fr); gap: 18px; align-content: start; padding: 18px 24px 24px; }
.pane .jb-main { display: grid; grid-template-columns: minmax(0, 1fr); gap: 16px; min-width: 0; }
.pane .jb-side { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 14px; align-items: start; min-width: 0; }
.pane .body { font-size: 15.5px; line-height: 1.75; }
.pane .jb-side :deep(.card) { padding: 12px 14px 13px; border: 1px solid #eee0cb; border-radius: 14px; background: #fdf6ea; }
.pane .jb-side :deep(.promise) { border-color: #cfe5d8; }
.pane .jb-side h2 { font-size: 15px; }
.pane .aj:hover { border-color: #e3cfb3; background: #fff; }
.pane .aj:focus-visible { outline: 2px solid var(--red); outline-offset: 2px; }
@media (max-width: 1365px) {
  .pane .jbar { gap: 8px; }
  .pane .jbar .btn.grow { min-width: 96px; }
  .pane .jbar :deep(.ab) { padding-inline: 11px; }
}
@media (min-width: 1600px) {
  .pane .jb-scroll { grid-template: 'main side' auto 'also side' 1fr / minmax(0, 1fr) 336px; gap: 16px 24px; align-items: start; }
  .pane .jb-main { grid-area: main; }
  .pane .jb-side { grid-area: side; grid-template-columns: minmax(0, 1fr); gap: 16px; }
  .pane .also { grid-area: also; }
}
</style>
