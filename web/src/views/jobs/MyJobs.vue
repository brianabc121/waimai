<script setup lang="ts">
// "我的求职" (docs/SECONDHAND_JOBS_DESIGN.md §5.3, §7.4): the job card on
// top as the stores get it (docs/SEEKER_CARD_DESIGN.md §7), on the red that
// runs on from the bar as on "我的评价"; then every application with its job,
// store, status and last words; then the jobs kept with ♡
// (docs/JOBS_RESEARCH_DESIGN.md §3).
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { t } from '../../i18n'
import { brandName, dayAgo, hasApplied, jobError, jobFavs, myApplications, mySeekerCard, payText, statusName, type JobCard, type MyApplication, type SeekerCard } from '../../jobs'
import { cardDone } from '../../seekerCard'
import PlazaPage from '../plaza/PlazaPage.vue'
import { dealLast } from '../../market'
import JobItem from './JobItem.vue'
import { useSay } from './say'
import SeekerCardFace from './SeekerCardFace.vue'

const apps = ref<MyApplication[] | null>(null)
const card = ref<SeekerCard | null | undefined>(undefined)
const favs = ref<JobCard[] | null>(null)
const error = ref('')
const { note, say } = useSay()
onMounted(async () => {
  try {
    const [a, c, f] = await Promise.all([myApplications(), mySeekerCard(), jobFavs()])
    apps.value = a.applications; card.value = c.card; favs.value = f
  } catch (e) { error.value = jobError(e) }
})
const router = useRouter()
// sent already, and not taken back: a kept job says so instead of "投递"
const applied = computed(() => new Set((apps.value ?? []).filter(a => hasApplied(a.status)).map(a => a.job.id)))
const done = computed(() => card.value ? cardDone(card.value) : null)
const tone = (s: string) => s === 'hired' ? 'ok' : s === 'interview' ? 'warn' : s === 'rejected' || s === 'withdrawn' || s === 'closed' ? 'off' : 'info'
</script>

<template>
  <PlazaPage channel="jobs" :title="t('jb.mine')" back="/me" :open="false" list tab="me">
    <div class="mj-head">
      <div v-if="card" class="mj-card" data-testid="my-card">
        <SeekerCardFace :card="card" short edit @edit="router.push('/me/jobs/card')" />
        <router-link v-if="done && done.missing.length" to="/me/jobs/card" class="mj-meter" data-testid="my-card-meter">
          <span class="mt">{{ t('jb.sc.done_n', { n: done.n, total: done.total }) }}<i class="trk"><i :style="{ width: (done.n / done.total * 100) + '%' }"></i></i></span>
          <span class="go">{{ t('jb.sc.m.' + done.missing[0]) }} ›</span></router-link>
        <p v-else class="mj-note">{{ card.updated_at ? t('jb.sc.changed', { day: dayAgo(card.updated_at) }) : t('jb.sc.privacy') }}</p>
      </div>
      <router-link v-else-if="card === null" to="/me/jobs/card" class="mj-card mj-none" data-testid="my-card">
        <span class="ic"><svg viewBox="0 0 24 24" width="24" height="24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M3.5 6h17v12h-17zM9.5 11.2a1.6 1.6 0 1 0 0-3.2 1.6 1.6 0 0 0 0 3.2zM6.8 15.2c.4-1.4 1.5-2.2 2.7-2.2s2.3.8 2.7 2.2M14.5 10h3.2M14.5 13.5h3.2" /></svg></span>
        <span class="grow"><b>{{ t('jb.card') }}</b><small>{{ t('jb.card_none') }} · {{ t('jb.card_prompt_sub') }}</small></span>
        <span class="go">{{ t('jb.card_go') }} ›</span>
      </router-link>
      <div v-else class="mj-card mj-wait muted">{{ t('loading') }}</div>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <h2 class="me-sec">{{ t('jb.my_apps') }}</h2>
    <div v-if="!apps" class="muted">{{ t('loading') }}</div>
    <div v-else-if="!apps.length" class="card empty" data-testid="my-apps-none">
      <p>{{ t('jb.no_apps') }}</p><router-link to="/jobs" class="btn small">{{ t('jb.go_jobs') }}</router-link></div>
    <div class="own-list">
    <router-link v-for="a in apps" :key="a.id" :to="`/me/jobs/${a.id}`" class="card app" data-testid="my-app" :data-status="a.status">
      <div class="row between"><b class="ttl">{{ a.job.title }}</b><span class="st" :class="tone(a.status)">{{ statusName(a.status) }}</span></div>
      <div class="row between small"><span class="muted">{{ brandName(a.job.store.brand) }}</span><span class="pay">{{ payText(a.job) }}</span></div>
      <div class="row between small"><span class="last">{{ dealLast(a.last_text || '') }}</span>
        <span class="muted">{{ dayAgo(a.last_at) }}<i v-if="a.unread" class="num" data-testid="my-app-unread">{{ a.unread }}</i></span></div>
    </router-link>
    </div>
    <template v-if="favs">
      <h2 class="me-sec" data-testid="my-favs-title">{{ t('jb.favs') }}<small v-if="favs.length" class="n">{{ favs.length }}</small></h2>
      <p v-if="!favs.length" class="muted nofav" data-testid="my-favs-none">{{ t('jb.no_favs') }}</p>
      <div v-else class="own-list" data-testid="my-favs">
        <JobItem v-for="j in favs" :key="j.id" act :job="j" :applied="applied.has(j.id)" @apply="router.push(`/jobs/${j.id}?apply=1`)" @say="say" /></div>
    </template>
    <div v-if="note" class="fnote" role="status">{{ note }}</div>
  </PlazaPage>
</template>

<style scoped>
/* the head: the bar's red runs on and ends in a curve behind the card, as MeIntro */
.mj-head { margin: -12px -12px 2px; padding: 6px 12px 0; position: relative; }
.mj-head::before { content: ""; position: absolute; inset-inline: 0; top: 0; height: 50px; --motif-y: -52px; background: var(--red-bg); border-radius: 0 0 50% 50% / 0 0 16px 16px; }
.mj-card { position: relative; display: grid; gap: 0; background: var(--paper); border-radius: 16px; box-shadow: 0 6px 18px rgba(90, 40, 15, .12); overflow: hidden; }
.mj-card :deep(.scf) { border: 0; border-radius: 0; }
.mj-meter { display: flex; align-items: center; gap: 10px; padding: 8px 13px 10px; border-top: 1px dashed #ecdcc4; text-decoration: none; color: #9a6a12; font-size: 12.5px; background: #fdf3df; }
.mj-meter .mt { flex: 1; min-width: 0; display: flex; align-items: center; gap: 8px; font-weight: 600; }
.trk { flex: 1; max-width: 140px; height: 5px; border-radius: 3px; background: #efe2cc; overflow: hidden; }
.trk i { display: block; height: 100%; border-radius: 3px; background: linear-gradient(90deg, #e7b54a, #d39424); }
.mj-note { margin: 0; padding: 7px 13px 9px; border-top: 1px dashed #ecdcc4; font-size: 12px; color: var(--muted); background: #fdf3df; line-height: 1.5; }
.mj-none { display: flex; align-items: center; gap: 12px; padding: 12px 14px; color: var(--ink); text-decoration: none; }
.mj-none .ic { flex: none; width: 44px; height: 44px; border-radius: 50%; background: #f9dcd6; color: var(--red); display: grid; place-items: center; }
.mj-none b { display: block; font-size: 15px; font-weight: 600; }
.mj-none small { display: block; font-size: 12px; color: var(--muted); margin-top: 2px; }
.mj-wait { padding: 16px; }
.grow { flex: 1; min-width: 0; }
@media (min-width: 768px) {
  .mj-head { margin: 0; padding: 0; }
  .mj-head::before { display: none; }
  .mj-card { box-shadow: 0 3px 12px rgba(90, 40, 15, .08); }
}
.go { color: var(--red, #9b1c1c); font-size: 13px; flex: none; }
.empty { text-align: center; color: var(--muted); }
.app { display: grid; gap: 6px; color: var(--ink); text-decoration: none; }
.n { margin-inline-start: 6px; font-weight: 400; color: var(--muted); }
.nofav { margin: 0; font-size: 13.5px; }
.fnote { position: fixed; left: 50%; bottom: calc(var(--tabbar-h, 0px) + 26px + env(safe-area-inset-bottom)); transform: translateX(-50%); z-index: 95; width: max-content; max-width: calc(100% - 32px); background: rgba(30, 20, 14, .88); color: #fff; padding: 9px 16px; border-radius: 10px; font-size: 14px; }
.row { display: flex; align-items: center; gap: 8px; }
.between { justify-content: space-between; }
.ttl { font-size: 15px; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.pay { color: var(--red, #9b1c1c); font-weight: 700; }
.last { color: var(--muted); min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.st { flex: none; font-size: 12px; padding: 1px 8px; border-radius: 999px; }
.st.info { background: #eef2fb; color: #3a5aa8; }
.st.warn { background: #fff1d9; color: #9a5b00; }
.st.ok { background: #e3f3ea; color: #23784b; }
.st.off { background: #f1ece6; color: #8a7a6a; }
.num { display: inline-grid; place-items: center; min-width: 16px; height: 16px; padding: 0 4px; margin-inline-start: 6px; border-radius: 8px; background: var(--red, #9b1c1c); color: #fff; font-style: normal; font-size: 11px; }
</style>
