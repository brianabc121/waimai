<script setup lang="ts">
// "我的 → 我的招聘" (docs/OPEN_HIRING_DESIGN.md §9, 效果图 06): who they post
// as, how many are open and how many more today; the jobs with their state
// and what to do; the applications by status. On a phone one applicant opens
// as its own page; on a computer on the right.
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { intlTag, t } from '../../i18n'
import { useLive } from '../../live'
import { appAbout, appName, appTabs, type StoreApplication } from '../../hiring'
import { catIcon, catName, dayAgo, langName, payText } from '../../jobs'
import { mall } from '../../mall'
import { appealMine, type ModAction } from '../../posts'
import {
  deleteMyJob, myHiringActions, myHiringApps, myHiringJobs, myHiringSeen, myJobPhase, personHireError, personHireForm, renewMyJob,
  type MyHiringJob, type PersonHireForm,
} from '../../personHire'
import { boostKey, boostsOn, type TgBoost } from '../../tgBoost'
import BoostChip from '../me/BoostChip.vue'
import MeIntro from '../me/MeIntro.vue'
import PlazaPage from '../plaza/PlazaPage.vue'
import HiringDesk from './HiringDesk.vue'
import '../im/presence.css'
import { wide as wideShared } from '../../wide'

const route = useRoute(), router = useRouter()
const tab = ref<'jobs' | 'apps'>(route.query.tab === 'apps' ? 'apps' : 'jobs')
const status = ref<string>(typeof route.query.status === 'string' ? route.query.status : 'new')
const jobFilter = ref(Number(route.query.job) || 0)
const form = ref<PersonHireForm | null>(null)
const jobs = ref<MyHiringJob[] | null>(null)
const apps = ref<StoreApplication[] | null>(null)
const counts = ref<Record<string, number>>({})
const actions = ref<ModAction[]>([])
const openId = ref(0)
// 推一推 on now, by job (docs/LISTING_ADS_DESIGN.md §20.8)
const boosts = ref(new Map<string, TgBoost>())
const error = ref(''), busy = ref(false), note = ref('')
// the shared one: no listener left behind by each visit (F11b-27)
const wide = wideShared

async function loadJobs() {
  const [f, j, a] = await Promise.all([personHireForm(mall.loc?.lat ?? undefined, mall.loc?.lng ?? undefined), myHiringJobs(), myHiringActions().catch(() => ({ actions: [] }))])
  form.value = f; jobs.value = j.posts; actions.value = a.actions
}
// numbered: a slow answer for the status or job picked before is dropped (F11b-1)
let appsSeq = 0
async function loadApps() {
  const n = ++appsSeq
  const r = await myHiringApps(status.value, jobFilter.value)
  if (n !== appsSeq) return
  apps.value = r.applications; counts.value = r.counts
  if (wide.value && !openId.value && r.applications.length) openId.value = r.applications[0].id
}
async function load() {
  error.value = ''
  try { await Promise.all([loadJobs(), loadApps()]) } catch (e) { error.value = personHireError(e) }
}
onMounted(async () => { void boostsOn().then(b => { boosts.value = b }); await load(); void myHiringSeen().catch(() => null) })
// the open applicant beside the list too (their words, whether they are online), as HiringApplicant does
const desk = ref<InstanceType<typeof HiringDesk> | null>(null)
useLive(() => '/customer/events', () => { void load(); void desk.value?.load() },
  { quiet: true, told: () => !error.value, whole: 2 * 60_000, about: c => c === 'notices' || c.startsWith('hiring:') })
watch(tab, v => { void router.replace({ query: { ...route.query, tab: v } }) })
watch([status, jobFilter], () => {
  void router.replace({ query: { ...route.query, tab: 'apps', status: status.value, job: jobFilter.value || undefined } })
  openId.value = 0; apps.value = null; void loadApps().catch(e => { error.value = personHireError(e) })
})

const left = computed(() => form.value ? Math.max(0, form.value.today_max - form.value.today) : 0)
const newApps = computed(() => counts.value.new ?? 0)
const say = (s: string) => { note.value = s; window.setTimeout(() => { note.value = '' }, 2600) }
// act answers whether the step itself went through (the reading after it is
// apart), so what was written is kept when it did not (F11b-13)
async function act(f: () => Promise<unknown>, done = ''): Promise<boolean> {
  busy.value = true
  let ok = false
  try { await f(); ok = true; if (done) say(done) } catch (e) { say(personHireError(e)) }
  if (ok) await load()
  busy.value = false
  return ok
}
const daysLeft = (iso: string) => Math.ceil((new Date(iso).getTime() - Date.now()) / 86400000)
// the state of a job: being checked, hiring, filled, closed, expired, taken down
function stateOf(j: MyHiringJob): string {
  if (j.status === 'removed') return 'removed'
  if (j.status === 'folded') return 'folded'
  if (j.status === 'pending') return 'pending'
  if (j.phase === 'open' && daysLeft(j.expires_at) <= 0) return 'expired'
  return j.phase === 'open' ? 'published' : j.phase
}
const stateName = (s: string) => ['published', 'pending', 'folded', 'removed'].includes(s) ? t('hr.st.' + s) : t('hr.ph.' + s)
const markFull = (j: MyHiringJob) => { if (confirm(t('hr.full_confirm'))) void act(() => myJobPhase(j.id, 'full')) }
// closing asks in its own words, not those of "已招满" (F11b-20)
const close = (j: MyHiringJob) => { if (confirm(t('hr.close_confirm'))) void act(() => myJobPhase(j.id, 'closed')) }
const reopen = (j: MyHiringJob) => act(() => myJobPhase(j.id, 'open'))
const renew = (j: MyHiringJob) => act(() => renewMyJob(j.id), t('hr.saved'))
const remove = (j: MyHiringJob) => { if (confirm(t('hr.delete_confirm'))) void act(() => deleteMyJob(j.id)) }
function seeApps(j: MyHiringJob) { jobFilter.value = j.id; status.value = 'new'; tab.value = 'apps' }
function openApp(a: StoreApplication) {
  if (wide.value) openId.value = a.id
  else void router.push(`/me/hiring/a/${a.id}`)
}

// the platform's decisions, with one appeal each
const day = (s?: string) => s ? new Date(s).toLocaleString(intlTag(), { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' }) : ''
const canAppeal = (a: ModAction) => !a.appeal && !!a.appeal_until && new Date(a.appeal_until).getTime() > Date.now()
const appealing = ref(0), appealText = ref('')
async function appeal(a: ModAction) {
  if (!appealText.value.trim()) return
  if (!(await act(() => appealMine(a.id, appealText.value.trim())))) return
  appealing.value = 0; appealText.value = ''
}
const offDay = computed(() => form.value?.off_until ? new Date(form.value.off_until).toLocaleDateString(intlTag()) : '')
</script>

<template>
  <PlazaPage channel="jobs" :title="t('hp.nav')" back="/me" :open="false" list tab="me">
    <MeIntro :title="t('hp.nav')" :sub="t('hp.intro')" icon="M4 8h16v11H4zM9 8V6a1 1 0 0 1 1-1h4a1 1 0 0 1 1 1v2M4 13h16" />
    <div v-if="error" class="banner bad" data-testid="my-hiring-error">{{ error }}</div>
    <div v-if="form" class="card me" data-testid="my-hiring-me">
      <span class="ava">👤</span>
      <span class="grow"><b>{{ form.name }} <em class="pb">{{ t('jb.p.badge') }}</em></b>
        <small>{{ t('hp.me_line', { live: form.live, n: left }) }}</small></span>
      <router-link to="/me/hiring/new" class="btn primary small" data-testid="my-hiring-new">＋ {{ t('hp.post_new') }}</router-link>
    </div>
    <p v-if="form?.off_forever || form?.off_until" class="banner warn small" data-testid="my-hiring-off">{{ form.off_forever ? t('hp.off_forever') : t('hp.off_until', { day: offDay }) }}</p>
    <p v-else-if="form?.paused" class="banner warn small" data-testid="my-hiring-paused">{{ t('hp.paused') }}</p>

    <div class="mtabs" role="tablist">
      <button type="button" role="tab" :class="{ on: tab === 'jobs' }" data-tab="jobs" @click="tab = 'jobs'">{{ t('hp.tab.jobs') }}</button>
      <button type="button" role="tab" :class="{ on: tab === 'apps' }" data-tab="apps" @click="tab = 'apps'">{{ t('hp.tab.apps') }}<i v-if="newApps" class="dot" data-testid="my-hiring-new-n">{{ newApps }}</i></button>
    </div>

    <template v-if="tab === 'jobs'">
      <div v-if="!jobs" class="muted">{{ t('loading') }}</div>
      <div v-else-if="!jobs.length" class="card empty" data-testid="my-hiring-none">{{ t('hp.empty') }}<br /><router-link to="/me/hiring/new" class="linkish">{{ t('hp.post_new') }} ›</router-link></div>
      <div v-else class="jl own-list">
        <div v-for="j in jobs" :key="j.id" class="card mj" data-testid="my-hiring-job" :data-id="j.id" :data-state="stateOf(j)">
          <router-link :to="`/jobs/${j.id}`" class="top">
            <span class="ci"><svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path :d="catIcon(j.category)" /></svg></span>
            <span class="grow"><b class="ttl">{{ j.title }}</b><em>{{ payText(j) }}</em>
              <small class="muted">{{ catName(j.category) }} · {{ t('hr.views', { n: j.views }) }} · {{ t('hr.applies', { n: j.applies }) }}</small></span>
            <span class="st" :data-state="stateOf(j)">{{ stateName(stateOf(j)) }}</span>
          </router-link>
          <p v-if="j.status === 'removed' && j.action" class="small bad">{{ t('hr.removed_why', { rule: j.action.rule }) }}</p>
          <p v-else-if="j.status === 'pending'" class="small held">{{ t('hp.f.held') }}</p>
          <p v-else-if="j.waiting" class="small newl">{{ t('hr.waiting', { n: j.waiting }) }}</p>
          <div class="ops">
            <BoostChip kind="job" :code="j.id" :boost="boosts.get(boostKey('job', j.id))" :can="stateOf(j) === 'published'" />
            <button v-if="j.applies" type="button" class="btn small" @click="seeApps(j)">{{ t('hr.see_apps') }}</button>
            <template v-if="j.status === 'published' || j.status === 'pending'">
              <router-link :to="`/me/hiring/${j.id}/edit`" class="btn small" data-testid="my-hiring-edit">{{ t('hr.edit') }}</router-link>
              <template v-if="j.phase === 'open'">
                <button v-if="daysLeft(j.expires_at) <= 3" type="button" class="btn small" :disabled="busy" data-testid="my-hiring-renew" @click="renew(j)">{{ t('hr.renew') }}</button>
                <button type="button" class="btn small" :disabled="busy" data-testid="my-hiring-close" @click="close(j)">{{ t('hr.close') }}</button>
                <button type="button" class="btn primary small" :disabled="busy" data-testid="my-hiring-full" @click="markFull(j)">{{ t('hr.mark_full') }}</button>
              </template>
              <button v-else type="button" class="btn small" :disabled="busy" @click="reopen(j)">{{ t('hr.reopen') }}</button>
            </template>
            <button type="button" class="btn link small" :disabled="busy" data-testid="my-hiring-delete" @click="remove(j)">{{ t('hr.delete') }}</button>
          </div>
        </div>
      </div>
      <template v-if="actions.length">
        <h3 class="sub">{{ t('hp.actions') }}</h3>
        <div class="own-list">
        <div v-for="a in actions" :key="a.id" class="card act" data-testid="my-hiring-action" :data-action="a.id">
          <div class="row"><b>{{ t('fd.a.' + a.kind) }}<template v-if="a.kind === 'hire_off_customer'"> · {{ a.forever ? t('fd.a_forever') : t('fd.a_until', { day: day(a.until) }) }}</template></b>
            <time class="small muted">{{ day(a.at) }}</time></div>
          <p v-if="a.excerpt" class="small">“{{ a.excerpt }}”</p>
          <small class="muted">{{ t('fd.a_rule', { rule: a.rule }) }}</small>
          <span v-if="a.appeal" class="small muted">{{ t('fd.ap.' + a.appeal) }}<template v-if="a.appeal_note"> · {{ a.appeal_note }}</template></span>
          <template v-else-if="canAppeal(a)">
            <div v-if="appealing === a.id" class="apf"><textarea v-model="appealText" rows="2" maxlength="500" :placeholder="t('fd.appeal_ph')"></textarea>
              <button type="button" class="btn primary small" :disabled="!appealText.trim() || busy" @click="appeal(a)">{{ t('fd.appeal_send') }}</button></div>
            <button v-else type="button" class="btn small" @click="appealing = a.id">{{ t('fd.appeal') }}</button>
          </template>
        </div>
        </div>
      </template>
    </template>

    <div v-else class="apps" :class="{ two: wide }">
      <div class="al">
        <div class="stabs">
          <button v-for="s in appTabs(counts, status)" :key="s" type="button" :class="{ on: status === s }" :data-status="s" @click="status = s">{{ t('hr.a.' + s) }} <small>{{ counts[s] ?? 0 }}</small></button>
        </div>
        <select v-if="jobs && jobs.length > 1" v-model.number="jobFilter" class="jsel" data-testid="my-hiring-job-filter">
          <option :value="0">{{ t('hr.a.all_jobs') }}</option><option v-for="j in jobs" :key="j.id" :value="j.id">{{ j.title }}</option></select>
        <div v-if="!apps" class="muted">{{ t('loading') }}</div>
        <div v-else-if="!apps.length" class="card empty" data-testid="my-hiring-apps-none">{{ t('hp.no_apps') }}</div>
        <button v-for="a in apps ?? []" :key="a.id" type="button" class="card arow" :class="{ on: openId === a.id }" data-testid="my-hiring-app" :data-id="a.id" @click="openApp(a)">
          <span class="ava2">{{ appName(a).slice(0, 1) }}<i v-if="a.presence?.online" class="ix-on" data-testid="my-hiring-online" aria-hidden="true"></i></span>
          <span class="grow">
            <span class="l1"><b>{{ appName(a) }}</b><i v-if="a.status === 'new'" class="newm">{{ t('hr.a.new_mark') }}</i>
              <i v-if="a.unread" class="num">{{ a.unread }}</i><small class="muted">{{ dayAgo(a.last_at ?? a.at) }}</small></span>
            <small>{{ appAbout(a) }}</small>
            <small v-if="a.card?.langs.length" class="muted">{{ a.card.langs.map(l => langName(l.code)).join(' · ') }}</small>
          </span>
        </button>
      </div>
      <div v-if="wide" class="card ar">
        <HiringDesk v-if="openId" ref="desk" :id="openId" @changed="load" />
        <p v-else class="muted">{{ t('hp.pick_app') }}</p>
      </div>
    </div>
    <div v-if="note" class="hnote" role="status">{{ note }}</div>
  </PlazaPage>
</template>

<style scoped>
.me { display: flex; align-items: center; gap: 10px; }
.ava { flex: none; width: 42px; height: 42px; border-radius: 50%; background: #f9dcd6; display: grid; place-items: center; font-size: 20px; }
.grow { flex: 1; min-width: 0; display: grid; gap: 2px; }
.me small { color: var(--muted); font-size: 12.5px; }
.pb { font-style: normal; font-size: 11px; font-weight: 500; padding: 0 6px; border-radius: 4px; background: #e8eefb; color: #3a5a9b; vertical-align: 1px; }
.mtabs { display: flex; gap: 20px; font-size: 15px; }
.mtabs button { border: 0; background: none; padding: 4px 0; color: var(--muted); cursor: pointer; font: inherit; display: inline-flex; align-items: center; gap: 4px; }
.mtabs button.on { color: var(--ink); font-weight: 700; box-shadow: inset 0 -3px 0 var(--red, #9b1c1c); }
.dot { font-style: normal; font-size: 11px; min-width: 16px; height: 16px; border-radius: 8px; background: var(--red, #9b1c1c); color: #fff; display: inline-grid; place-items: center; padding: 0 4px; }
.empty { text-align: center; color: var(--muted); padding: 28px 12px; line-height: 1.8; }
.linkish { color: var(--red, #9b1c1c); }
.jl { display: grid; gap: 10px; }
.mj { display: grid; gap: 8px; }
.top { display: flex; gap: 10px; align-items: flex-start; color: var(--ink); text-decoration: none; }
.ci { flex: none; width: 40px; height: 40px; border-radius: 10px; background: #fbf1df; color: #b07d2a; display: grid; place-items: center; }
.ttl { font-weight: 600; font-size: 15px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
em { font-style: normal; color: var(--red, #9b1c1c); font-weight: 700; font-size: 14px; }
.st { flex: none; font-size: 11px; border-radius: 5px; padding: 1px 6px; background: #eee6da; color: #6b5a48; white-space: nowrap; }
.st[data-state=published] { background: #e3f3ea; color: #23784b; }
.st[data-state=pending] { background: #fbe9c8; color: #9a5b00; }
.st[data-state=removed], .st[data-state=folded] { background: #fde2e2; color: #9b1c1c; }
.bad { color: var(--bad); margin: 0; }
.held { color: #2556a8; margin: 0; }
.newl { color: var(--red, #9b1c1c); margin: 0; font-weight: 600; }
.ops { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: 6px; }
.sub { margin: 8px 0 0; font-size: 15px; }
.act { display: grid; gap: 4px; }
.act .row { display: flex; justify-content: space-between; gap: 8px; }
.act p { margin: 0; }
.apf { display: grid; gap: 6px; }
.apf textarea { font: inherit; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; resize: vertical; }
.apps { display: grid; gap: 10px; }
.apps.two { grid-template-columns: minmax(0, 360px) minmax(0, 1fr); align-items: start; }
.al { display: grid; gap: 8px; align-content: start; }
.stabs { display: flex; gap: 6px; overflow-x: auto; scrollbar-width: none; }
.stabs::-webkit-scrollbar { display: none; }
.stabs button { flex: none; border: 1px solid #e3d5c0; background: #fff; color: #5b4636; border-radius: 999px; padding: 4px 12px; font-size: 13.5px; cursor: pointer; }
.stabs button.on { border-color: var(--red, #9b1c1c); color: var(--red, #9b1c1c); background: #fff3ee; }
.stabs small { color: var(--muted); }
.jsel { font: inherit; border: 1px solid var(--line); border-radius: 10px; padding: 6px 8px; background: #fff; }
.arow { display: flex; gap: 10px; align-items: flex-start; text-align: start; border: 1px solid transparent; font: inherit; color: var(--ink); cursor: pointer; }
.arow.on { border-color: var(--red, #9b1c1c); }
.ava2 { position: relative; flex: none; width: 36px; height: 36px; border-radius: 50%; background: #3c6fd1; color: #fff; display: grid; place-items: center; font-weight: 700; }
.l1 { display: flex; align-items: center; gap: 6px; }
.l1 small { margin-inline-start: auto; }
.arow small { font-size: 12.5px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.newm { font-style: normal; font-size: 11px; background: var(--red, #9b1c1c); color: #fff; border-radius: 4px; padding: 0 5px; }
.num { font-style: normal; font-size: 11px; min-width: 16px; height: 16px; border-radius: 8px; background: #d4380d; color: #fff; display: inline-grid; place-items: center; padding: 0 4px; }
.ar { position: sticky; top: 12px; }
.hnote { position: fixed; left: 50%; bottom: calc(86px + env(safe-area-inset-bottom)); transform: translateX(-50%); z-index: 95; max-width: calc(100% - 32px); background: rgba(30, 20, 14, .88); color: #fff; padding: 9px 16px; border-radius: 10px; font-size: 14px; }
</style>
