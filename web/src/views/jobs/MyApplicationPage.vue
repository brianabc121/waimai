<script setup lang="ts">
// One application (docs/SECONDHAND_JOBS_DESIGN.md §7.4): where it stands,
// the job, and the conversation with the store. Hints of new messages come
// over the customer's stream; the page reads itself again.
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { t } from '../../i18n'
import { useLive } from '../../live'
import MerchantBadge from '../im/MerchantBadge.vue'
import { JOB_ASKS, askJob, brandName, customerDeal, jobError, myApplication, payText, promiseText, replyInterview, sharePhone, statusName, withdraw, type MyApplicationView } from '../../jobs'
import MePage from '../me/MePage.vue'
import DealChat from './DealChat.vue'
import { aboutPath, showAbout } from '../../im/pane'
import { cached, keep } from '../../im/local'

const props = defineProps<{ id: string }>()
const router = useRouter()
const app = ref<MyApplicationView | null>(null)
const error = ref(''), busy = ref(false)
const id = Number(props.id)
const at = customerDeal(id)

// The copy kept on this device says nothing is unread: the page marks it read
// as soon as it shows, so the next look starts at the bottom, not on a "新消息"
// line over what was already read (F11b-8).
async function load() {
  try {
    app.value = await myApplication(id)
    error.value = '' // a reading that failed before is over (F11b-17)
    void keep('japp:' + id, { ...JSON.parse(JSON.stringify(app.value)), unread: 0 })
  } catch (e) { error.value = jobError(e) }
}
const ready = ref(false)
// as this device kept it, at once; then the server's (docs/IM_UX_DESIGN.md §8)
onMounted(async () => {
  const kept = await cached<MyApplicationView>('japp:' + id)
  if (kept && !app.value) app.value = kept
  await load(); ready.value = true
  // the stream opens once the page is read: useLive asked before that and
  // heard nothing (the page only read itself every 30 s)
  live.reconnect()
})
// a hint about another conversation reads nothing here; one that is well is not asked by the clock (docs/IM_PERF_DESIGN.md LT7)
const live = useLive(() => ready.value ? '/customer/events' : null, load, { quiet: true, told: () => !error.value, whole: 2 * 60_000, about: c => c === `job:${id}` })

const STEPS = ['new', 'seen', 'talking', 'interview', 'hired']
const step = computed(() => STEPS.indexOf(app.value?.status ?? ''))
const ended = computed(() => ['hired', 'rejected', 'withdrawn', 'closed'].includes(app.value?.status ?? ''))

async function act(f: () => Promise<unknown>) {
  busy.value = true; error.value = ''
  try { await f(); await load() } catch (e) { error.value = jobError(e) }
  busy.value = false
}
async function pullBack() {
  if (!confirm(t('jb.withdraw_confirm'))) return
  await act(() => withdraw(id))
}
// 先问一句: nothing sent yet; what is left to ask, and applying, until they do
const asking = computed(() => app.value?.status === 'asking')
const left = computed(() => JOB_ASKS.filter(q => !app.value?.ask?.qs.includes(q)))
const givePhone = () => act(() => sharePhone(id))
const answer = (reply: 'ok' | 'change' | 'meet', note: string) => act(() => replyInterview(id, reply, note))
</script>

<template>
  <MePage :title="t('jb.my_apps')" back="/me/jobs">
    <template #right><a class="btn link small ab-open" :href="aboutPath('job', Number(id))" :aria-label="t('ix.ab_title')" :title="t('ix.ab_title')" data-testid="chat-who" @click.prevent="showAbout(router, 'job', Number(id))">
      <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="12" cy="12" r="9" /><path d="M12 11v6M12 7.5v.5" /></svg></a></template>
    <div v-if="error" class="banner bad" data-testid="app-error">{{ error }}</div>
    <div v-if="!app" class="muted">{{ t('loading') }}</div>
    <template v-else>
      <div class="card head" data-testid="my-application" :data-status="app.status">
        <div class="row between"><b class="ttl">{{ app.job.title }}</b><b class="pay">{{ payText(app.job) }}</b></div>
        <div class="row between small"><span class="muted">{{ brandName(app.job.store.brand) }} <em v-if="app.job.store.person" class="pb" data-testid="app-person">{{ t('jb.p.badge') }}</em><MerchantBadge v-else /></span>
          <router-link :to="`/jobs/${app.job.id}`" class="small">{{ t('jb.view_job') }} ›</router-link></div>
        <ol v-if="step >= 0" class="steps" data-testid="app-steps">
          <li v-for="(s, i) in STEPS" :key="s" :class="{ done: i <= step }">{{ statusName(s) }}</li>
        </ol>
        <p v-else class="st" data-testid="app-status">{{ statusName(app.status) }}</p>
        <template v-if="asking">
          <p class="small muted ak">{{ t(app.ask?.answered ? 'jb.asking_ok' : 'jb.asking_wait') }}</p>
          <div v-if="app.job.phase === 'open'" class="qs">
            <template v-if="!app.ask?.answered"><button v-for="q in left" :key="q" type="button" class="btn small" :disabled="busy" data-testid="app-ask" :data-q="q" @click="act(() => askJob(app!.job.id, q))">{{ t('jb.q.' + q) }}</button></template>
            <router-link :to="`/jobs/${app.job.id}?apply=1`" class="btn primary small go" data-testid="app-apply">{{ t('jb.apply') }}</router-link></div>
        </template>
        <div v-else class="acts">
          <button v-if="!app.phone_sent && !ended" type="button" class="btn small" :disabled="busy" data-testid="app-share-phone" @click="givePhone">{{ t(app.job.store.person ? 'jb.share_phone_now_p' : 'jb.share_phone_now') }}</button>
          <span v-else-if="app.phone_sent" class="small muted">{{ t(app.job.store.person ? 'jb.phone_shared_p' : 'jb.phone_shared') }}</span>
          <button v-if="!ended" type="button" class="btn link small" :disabled="busy" data-testid="app-withdraw" @click="pullBack">{{ t('jb.withdraw') }}</button>
        </div>
      </div>
      <div v-if="app.deal" class="card">
        <DealChat :deal="app.deal" side="customer" :at="at" :locked="asking && !app.ask?.answered" :draft-key="`job:${app.id}`" :typing-key="`job:${app.id}`" :unread="app.unread" :interview="app.interview" :status="app.status" :phone-sent="app.phone_sent"
          :person="!!app.job.store.person" :title="brandName(app.job.store.brand)" @changed="load" @interview="answer" @phone="givePhone" />
      </div>
      <p class="small muted pr">{{ promiseText(app.job.store) }}</p>
    </template>
  </MePage>
</template>

<style scoped>
.head { display: grid; gap: 8px; }
.row { display: flex; align-items: center; gap: 8px; }
.between { justify-content: space-between; }
.ttl { font-size: 16px; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.pay { color: var(--red, #9b1c1c); white-space: nowrap; }
.steps { display: flex; list-style: none; margin: 4px 0 0; padding: 0; gap: 4px; }
.steps li { flex: 1; text-align: center; font-size: 11px; color: var(--muted); padding-top: 8px; border-top: 3px solid #eadfcd; }
.steps li.done { color: var(--red, #9b1c1c); border-top-color: var(--red, #9b1c1c); font-weight: 600; }
.st { margin: 0; font-weight: 600; color: #6b5a48; }
.acts { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.ak { margin: 0; line-height: 1.55; }
.qs { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
.qs .go { margin-inline-start: auto; min-width: 96px; text-align: center; }
.pr { text-align: center; line-height: 1.6; }
.pb { font-style: normal; font-size: 11px; padding: 0 6px; border-radius: 4px; background: #e8eefb; color: #3a5a9b; }
</style>
