<script setup lang="ts">
// "员工 → 招聘" (docs/SECONDHAND_JOBS_DESIGN.md §7.2, §7.5): two tabs, the
// store's jobs and the applications. A job taken down shows why, with an
// appeal; a store the platform stopped sees until when.
import { computed, onMounted, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { intlTag, t } from '../../i18n'
import { blankJob, deleteJob, hireActions, hireAppeal, hireError, hireForm, hireSeen, jobInOf, jobPhase, renewJob, storeJobList, type JobForm, type JobIn, type StoreJob } from '../../hiring'
import { clearBadge } from '../../badges'
import { hireNew } from '../../officeNav'
import { catName, payText } from '../../jobs'
import type { ModAction } from '../../posts'
import '../../posts'
import { session } from '../../session'
import '../../officeStrings'
import ApplicationsDesk from './ApplicationsDesk.vue'
import JobForm_ from './JobForm.vue'

const bid = session.branchId!
const route = useRoute(), router = useRouter()
const tab = computed(() => route.query.tab === 'apps' ? 'apps' : 'jobs')
const pickTab = (v: 'jobs' | 'apps') => router.replace({ query: v === 'apps' ? { tab: 'apps' } : {} })

const form = ref<JobForm | null>(null)
const jobs = ref<StoreJob[] | null>(null)
const actions = ref<ModAction[]>([])
const editing = ref<null | { id: number; job: JobIn }>(null)
const error = ref(''), note = ref(''), busy = ref(false)

async function load() {
  try {
    const [f, j, a] = await Promise.all([hireForm(bid), storeJobList(bid), hireActions(bid).catch(() => ({ actions: [] as ModAction[] }))])
    form.value = f; jobs.value = j.jobs; actions.value = a.actions
    error.value = '' // a reading that failed before is over (F11b-17)
  } catch (e) { error.value = hireError(e) }
}
onMounted(async () => {
  await load()
  clearBadge('hires', hireNew, hireSeen(bid))
})
const waiting = computed(() => (jobs.value ?? []).reduce((n, j) => n + j.waiting, 0))
const off = computed(() => form.value?.off_forever ? t('hr.off_forever') : form.value?.off_until ? t('hr.off_until', { day: day(form.value.off_until) }) : '')
const canPost = computed(() => !!form.value && form.value.jobs_on && !off.value && form.value.located)
const day = (iso: string) => new Date(iso).toLocaleDateString(intlTag(), { month: 'short', day: 'numeric' })

function startNew() { if (form.value) editing.value = { id: 0, job: blankJob(form.value) } }
function edit(j: StoreJob) { editing.value = { id: j.id, job: jobInOf(j) } }
async function done(status: string) {
  // a change to a job (filled or closed, maybe) is saved, not "just posted" (F11b-25)
  const changed = !!editing.value?.id
  editing.value = null
  note.value = status === 'pending' ? t('hr.saved_pending') : changed ? t('hr.saved') : t('hr.saved_published')
  await load()
}
async function act(f: () => Promise<unknown>) {
  busy.value = true; error.value = ''; note.value = ''
  try { await f(); await load() } catch (e) { error.value = hireError(e) }
  busy.value = false
}
const remove = (j: StoreJob) => { if (confirm(t('hr.delete_confirm'))) void act(() => deleteJob(bid, j.id)) }
const full = (j: StoreJob) => { if (confirm(t('hr.full_confirm'))) void act(() => jobPhase(bid, j.id, 'full')) }
// closing asks too, as a person's page does (F11b-20)
const closeJob = (j: StoreJob) => { if (confirm(t('hr.close_confirm'))) void act(() => jobPhase(bid, j.id, 'closed')) }
const expired = (j: StoreJob) => new Date(j.expires_at).getTime() < Date.now()
function statusOf(j: StoreJob): { text: string; cls: string } {
  if (j.status === 'removed') return { text: t('hr.st.removed'), cls: 'bad' }
  if (j.status === 'folded') return { text: t('hr.st.folded'), cls: 'warn' }
  if (j.status === 'pending') return { text: t('hr.st.pending'), cls: 'info' }
  if (j.phase === 'full') return { text: t('hr.ph.full'), cls: '' }
  if (j.phase === 'closed') return { text: t('hr.ph.closed'), cls: '' }
  if (j.phase === 'expired' || expired(j)) return { text: t('hr.ph.expired'), cls: '' }
  return { text: t('hr.st.published'), cls: 'ok' }
}
const seeApps = (j: StoreJob) => router.replace({ query: { tab: 'apps', job: j.id } })

// appeals of a job taken down (§8.6)
const appeal = reactive({ id: 0, text: '' })
const actionOf = (j: StoreJob) => j.action ?? actions.value.find(a => a.target_kind === 'job' && a.target_id === j.id)
async function sendAppeal(a: { id: number }) {
  await act(() => hireAppeal(bid, a.id, appeal.text.trim()))
  if (!error.value) { appeal.id = 0; note.value = t('ps.appeal_sent') }
}
const storeOff = computed(() => actions.value.find(a => a.kind === 'hire_off' && !a.lifted))
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page" data-testid="hiring-page">
    <div class="ox-head">
      <div><h1>{{ t('hr.nav') }}</h1><p class="ox-sub">{{ t('hr.intro') }}</p></div>
      <div class="ox-acts">
        <button data-help="job-new" v-if="tab === 'jobs' && !editing && canPost" class="btn primary" data-testid="job-new" @click="startNew">＋ {{ t('hr.new') }}</button>
      </div>
    </div>
    <div v-if="note" class="banner ok" data-testid="hiring-note">{{ note }}</div>
    <div v-if="error" class="banner bad" data-testid="hiring-error">{{ error }}</div>
    <div v-if="off" class="banner warn" data-testid="hiring-off">{{ off }}
      <template v-if="storeOff && storeOff.appeal === '' && appeal.id !== storeOff.id"> <button class="btn small" @click="appeal.id = storeOff.id; appeal.text = ''">{{ t('ps.appeal') }}</button></template>
      <template v-else-if="storeOff?.appeal"> <span class="ox-tag">{{ t('fd.ap.' + storeOff.appeal) }}</span></template>
      <div v-if="storeOff && appeal.id === storeOff.id" class="apl">
        <textarea v-model="appeal.text" rows="2" maxlength="500" :placeholder="t('ps.appeal_ph')"></textarea>
        <button type="button" class="btn primary small" :disabled="busy || !appeal.text.trim()" @click="sendAppeal(storeOff)">{{ t('fd.appeal_send') }}</button></div></div>
    <div v-else-if="form && !form.jobs_on" class="banner info">{{ t('hr.jobs_off') }}</div>
    <div v-else-if="form && !form.located" class="banner warn" data-testid="hiring-need-addr">{{ t('hr.need_addr') }} <router-link to="/merchant/settings">{{ t('settings') }} ›</router-link></div>

    <template v-if="editing && form">
      <h2 class="h2">{{ editing.id ? t('hr.f.edit') : t('hr.f.new') }}</h2>
      <JobForm_ :bid="bid" :form="form" :job="editing.job" :id="editing.id || undefined" @done="done" @cancel="editing = null" />
    </template>
    <template v-else>
      <div class="ox-tabs" role="tablist">
        <button type="button" :class="{ on: tab === 'jobs' }" data-testid="hiring-tab-jobs" @click="pickTab('jobs')">{{ t('hr.tab.jobs') }} <span class="n">{{ jobs?.length ?? 0 }}</span></button>
        <button type="button" :class="{ on: tab === 'apps' }" data-testid="hiring-tab-apps" @click="pickTab('apps')">{{ t('hr.tab.apps') }} <span v-if="waiting" class="n">{{ waiting }}</span></button>
      </div>
      <section v-if="tab === 'jobs'" class="ox-panel flush">
        <div v-if="jobs && !jobs.length" class="ox-empty" data-testid="hiring-empty">{{ t('hr.empty') }}</div>
        <div v-for="j in jobs ?? []" :key="j.id" class="jrow" data-testid="store-job-row" :data-id="j.id" :data-status="j.status" :data-phase="j.phase">
          <div class="main">
            <div class="l1"><b>{{ j.title }}</b><span class="ox-money red">{{ payText(j) }}</span>
              <span class="ox-pill" :class="statusOf(j).cls" data-testid="job-status">{{ statusOf(j).text }}</span></div>
            <div class="sub muted small">{{ catName(j.category) }} · {{ t('jb.kind.' + j.kind) }} · {{ t('jb.headcount', { n: j.headcount }) }} ·
              {{ t('hr.views', { n: j.views }) }} · {{ t('hr.applies', { n: j.applies }) }}
              <template v-if="j.status === 'published' && j.phase === 'open'"> · {{ t('hr.expires', { day: day(j.expires_at) }) }}</template>
              <span v-if="j.waiting" class="ox-tag brand">{{ t('hr.waiting', { n: j.waiting }) }}</span>
              <span v-if="j.reminded" class="ox-tag gold">{{ t('hr.reminded') }}</span></div>
            <div v-if="j.flags.length" class="flags"><span v-for="f in j.flags" :key="f" class="ox-tag gold small">{{ t('hr.flag.' + f) }}</span></div>
            <p v-if="j.status === 'pending'" class="small muted">{{ t('hr.held_note') }}</p>
            <div v-if="j.status === 'removed' && actionOf(j)" class="why" data-testid="job-removed">
              {{ t('hr.removed_why', { rule: actionOf(j)!.rule }) }}
              <span v-if="actionOf(j)!.appeal" class="ox-tag">{{ t('fd.ap.' + actionOf(j)!.appeal) }}</span>
              <button v-else-if="appeal.id !== actionOf(j)!.id" type="button" class="btn small" data-testid="job-appeal" @click="appeal.id = actionOf(j)!.id; appeal.text = ''">{{ t('ps.appeal') }}</button>
              <div v-if="appeal.id === actionOf(j)!.id" class="apl">
                <textarea v-model="appeal.text" rows="2" maxlength="500" :placeholder="t('ps.appeal_ph')" data-testid="job-appeal-text"></textarea>
                <button type="button" class="btn primary small" :disabled="busy || !appeal.text.trim()" data-testid="job-appeal-send" @click="sendAppeal(actionOf(j)!)">{{ t('fd.appeal_send') }}</button>
              </div>
            </div>
          </div>
          <span class="ox-ops">
            <button v-if="j.applies" class="op red" data-testid="job-apps" @click="seeApps(j)">{{ t('hr.see_apps') }}</button>
            <template v-if="j.status !== 'removed'">
              <button class="op" :disabled="busy || !canPost" data-testid="job-edit" @click="edit(j)">{{ t('hr.edit') }}</button>
              <button v-if="j.phase === 'open' && !expired(j)" class="op" :disabled="busy" data-testid="job-full" @click="full(j)">{{ t('hr.mark_full') }}</button>
              <button v-if="j.phase === 'open' && !expired(j)" class="op" :disabled="busy" data-testid="job-close" @click="closeJob(j)">{{ t('hr.close') }}</button>
              <button v-if="j.phase !== 'open' && !expired(j)" class="op" :disabled="busy || !canPost" data-testid="job-reopen" @click="act(() => jobPhase(bid, j.id, 'open'))">{{ t('hr.reopen') }}</button>
              <button v-if="j.reminded || expired(j) || j.phase === 'expired'" class="op" :disabled="busy || !canPost" data-testid="job-renew" @click="act(() => renewJob(bid, j.id))">{{ t('hr.renew') }}</button>
            </template>
            <button class="op bad" :disabled="busy" data-testid="job-delete" @click="remove(j)">{{ t('hr.delete') }}</button>
          </span>
        </div>
      </section>
      <ApplicationsDesk v-else :bid="bid" :jobs="jobs ?? []" :address="form?.address ?? ''" @changed="load" />
    </template>
  </div>
  </div>
</template>

<style scoped>
.h2 { font-size: 18px; margin: 0; }
.jrow { display: flex; gap: 12px; align-items: flex-start; justify-content: space-between; padding: 14px; border-bottom: 1px solid var(--line); flex-wrap: wrap; }
.main { flex: 1; min-width: 260px; display: grid; gap: 6px; }
.l1 { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
.l1 b { font-size: 16px; }
.red { color: var(--brand); }
.sub { display: flex; flex-wrap: wrap; gap: 4px; align-items: center; }
.flags { display: flex; flex-wrap: wrap; gap: 4px; }
.why { color: var(--bad); display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.apl { display: grid; gap: 6px; width: 100%; margin-top: 6px; }
.apl textarea { font: inherit; border: 1px solid var(--line); border-radius: 8px; padding: 6px 8px; }
</style>
