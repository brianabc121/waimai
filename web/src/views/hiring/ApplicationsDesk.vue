<script setup lang="ts">
// "招聘 → 应聘" (docs/SECONDHAND_JOBS_DESIGN.md §7.5, screens 10, 11): by
// status on the left, the applications in the middle, one on the right with
// its card, the conversation and what to do. A store only ever sees cards
// sent to it, and cannot write to anyone who did not apply.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { intlTag, t } from '../../i18n'
import { useLive } from '../../live'
import { APP_TABS, REJECT_REASONS, askPhone, hireError, rejectApp, setInterview, storeApp, storeApps, storeDeal, type StoreApplication, type StoreJob } from '../../hiring'
import { catName, dayAgo, langName, statusName } from '../../jobs'
import DealChat from '../jobs/DealChat.vue'
import HireDialog from './HireDialog.vue'

const props = defineProps<{ bid: number; jobs: StoreJob[]; address: string }>()
const emit = defineEmits<{ changed: [] }>()
const route = useRoute(), router = useRouter()

const tab = ref<string>(typeof route.query.status === 'string' ? route.query.status : 'new')
const job = ref(Number(route.query.job) || 0)
const list = ref<StoreApplication[] | null>(null)
const counts = ref<Record<string, number>>({})
const open = ref<StoreApplication | null>(null)
const openId = ref(Number(route.query.app) || 0)
const error = ref(''), busy = ref(false)

async function loadList() {
  try {
    const r = await storeApps(props.bid, tab.value, job.value)
    list.value = r.applications; counts.value = r.counts
  } catch (e) { error.value = hireError(e) }
}
async function loadOne() {
  if (!openId.value) { open.value = null; return }
  try { open.value = await storeApp(props.bid, openId.value) } catch (e) { error.value = hireError(e); open.value = null }
}
async function load() { await Promise.all([loadList(), loadOne()]) }
watch([tab, job], () => { void router.replace({ query: { ...route.query, status: tab.value, job: job.value || undefined } }); void loadList() })
watch(openId, id => { void router.replace({ query: { ...route.query, app: id || undefined } }); void loadOne().then(loadList) })
onMounted(load)
useLive(() => `/merchant/branches/${props.bid}/events`, load)

const at = computed(() => storeDeal(props.bid, openId.value))
const card = computed(() => open.value?.card ?? null)
const ended = computed(() => ['hired', 'rejected', 'withdrawn', 'closed'].includes(open.value?.status ?? ''))
// one character a day (一二三, 月火水) runs together; longer names get a space
const weekdays = (d: number[]) => d.map(x => t('jb.day.' + x)).join([...t('jb.day.1')].length > 1 ? ' ' : '')
const startOn = (s: string) => new Date(s + 'T12:00:00').toLocaleDateString(intlTag(), { month: 'short', day: 'numeric' })

async function act(f: () => Promise<unknown>) {
  busy.value = true; error.value = ''
  try { await f(); await load(); emit('changed') } catch (e) { error.value = hireError(e) }
  busy.value = false
}

// the interview card (§7.4): at the store, always
const iv = reactive({ open: false, at: '', who: '', bring: '' })
function newInterview() {
  const d = new Date(Date.now() + 86400000); d.setHours(15, 0, 0, 0)
  const pad = (n: number) => String(n).padStart(2, '0')
  iv.at = `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T15:00`
  iv.who = ''; iv.bring = ''; iv.open = true
}
async function sendInterview() {
  const id = openId.value
  await act(() => setInterview(props.bid, id, new Date(iv.at).toISOString(), iv.who.trim(), iv.bring.trim()))
  if (!error.value) iv.open = false
}
const rj = reactive({ open: false, reason: '' })
async function sendReject() {
  const id = openId.value
  await act(() => rejectApp(props.bid, id, rj.reason))
  if (!error.value) rj.open = false
}
const hiring = ref(false)
function hired() { hiring.value = false; void load(); emit('changed') }
</script>

<template>
  <div class="desk" data-testid="apps-desk">
    <aside class="ox-rail">
      <div class="ox-rail-list">
        <button v-for="s in APP_TABS" :key="s" type="button" class="ox-cat" :class="{ on: tab === s }" :data-status="s" @click="tab = s">
          <span class="nm">{{ t('hr.a.' + s) }}</span><span class="n" :data-count="s">{{ counts[s] ?? 0 }}</span></button>
      </div>
      <label class="jobsel"><select v-model.number="job" data-testid="apps-job"><option :value="0">{{ t('hr.a.all_jobs') }}</option>
        <option v-for="j in jobs" :key="j.id" :value="j.id">{{ j.title }}</option></select></label>
      <p class="ox-rail-tip">{{ t('hr.a.tip') }}</p>
    </aside>

    <section class="ox-panel flush lst">
      <div v-if="list && !list.length" class="ox-empty" data-testid="apps-none">{{ t('hr.a.none') }}</div>
      <button v-for="a in list ?? []" :key="a.id" type="button" class="arow" :class="{ on: openId === a.id }" data-testid="app-row" :data-id="a.id" @click="openId = a.id">
        <span class="ava">{{ (a.card?.name ?? '?').slice(0, 1) }}</span>
        <span class="grow">
          <span class="l1"><b>{{ a.card?.name || '—' }}</b><i v-if="a.status === 'new'" class="newm">{{ t('hr.a.new_mark') }}</i>
            <i v-if="a.unread" class="num">{{ a.unread }}</i><small class="muted">{{ dayAgo(a.last_at ?? a.at) }}</small></span>
          <small>{{ t('hr.a.applied_to', { title: a.job_title }) }}</small>
          <small v-if="a.card" class="muted">{{ a.card.wants.map(catName).join('、') }}<template v-if="a.card.kinds.length"> · {{ a.card.kinds.map(k => t('jb.kind.' + k)).join('/') }}</template></small>
          <small v-if="a.card?.langs.length" class="muted">{{ a.card.langs.map(l => langName(l.code)).join(' · ') }}</small>
        </span>
      </button>
    </section>

    <section class="ox-panel one">
      <div v-if="error" class="banner bad" data-testid="apps-error">{{ error }}</div>
      <div v-if="!open" class="ox-empty">{{ t('hr.a.pick') }}</div>
      <template v-else>
        <div class="who" data-testid="app-open" :data-status="open.status">
          <span class="ava big">{{ (card?.name ?? '?').slice(0, 1) }}</span>
          <div class="grow"><b class="nm">{{ card?.name }}</b>
            <div class="small muted">{{ t('hr.a.applied_to', { title: open.job_title }) }} · <span class="ox-pill plain info">{{ statusName(open.status) }}</span>
              <span v-if="open.reject_reason" class="small"> {{ t('hr.a.reason', { reason: t('hr.rj.' + open.reject_reason) }) }}</span></div></div>
          <div v-if="!ended" class="acts">
            <button type="button" class="btn small" :disabled="busy" data-testid="app-interview" @click="newInterview">📅 {{ t('hr.a.do_interview') }}</button>
            <button type="button" class="btn small" :disabled="busy" data-testid="app-reject" @click="rj.open = true; rj.reason = ''">{{ t('hr.a.do_reject') }}</button>
            <button type="button" class="btn primary small" :disabled="busy" data-testid="app-hire" @click="hiring = true">{{ t('hr.a.do_hire') }}</button>
          </div>
          <span v-else-if="open.hired_user_id" class="ox-tag gold">{{ t('hr.a.hired_staff') }}</span>
        </div>
        <dl v-if="card" class="ox-kv cardkv">
          <template v-if="card.wants.length"><dt>{{ t('hr.a.wants') }}</dt><dd>{{ card.wants.map(catName).join('、') }}<template v-if="card.kinds.length"> · {{ card.kinds.map(k => t('jb.kind.' + k)).join(' / ') }}</template></dd></template>
          <template v-if="card.days.length || card.parts.length || card.start_on"><dt>{{ t('hr.a.when') }}</dt>
            <dd>{{ weekdays(card.days) }} {{ card.parts.map(p => t('jb.part.' + p)).join('') }}<template v-if="card.start_on"> · {{ t('hr.a.start_on', { day: startOn(card.start_on) }) }}</template></dd></template>
          <template v-if="card.area"><dt>{{ t('hr.a.area') }}</dt><dd>{{ card.area }}</dd></template>
          <template v-if="card.langs.length"><dt>{{ t('hr.a.langs') }}</dt><dd>{{ card.langs.map(l => langName(l.code) + (l.level === 'fluent' ? '（' + t('jb.level.fluent') + '）' : '')).join(' · ') }}</dd></template>
          <template v-if="card.experience.length"><dt>{{ t('hr.a.exp') }}</dt><dd>{{ card.experience.map(e => catName(e.cat) + ' ' + t('jb.span.' + e.span) + (e.note ? '（' + e.note + '）' : '')).join(' · ') }}</dd></template>
          <template v-if="card.intro"><dt>{{ t('hr.a.intro') }}</dt><dd>{{ card.intro }}</dd></template>
          <template v-if="open.note"><dt>{{ t('hr.a.note') }}</dt><dd>{{ open.note }}</dd></template>
          <dt>{{ t('hr.a.phone') }}</dt>
          <dd><template v-if="open.phone"><a :href="'tel:' + open.phone" data-testid="app-phone">{{ open.phone }}</a></template>
            <template v-else>{{ t('hr.a.no_phone') }} <button v-if="!ended" type="button" class="btn link small" :disabled="busy" data-testid="app-ask-phone" @click="act(() => askPhone(bid, open!.id))">{{ t('hr.a.ask_phone') }}</button></template></dd>
          <template v-if="open.permit === 'have' && open.permit_ok"><dt></dt><dd class="small okc">✓ {{ t('hr.a.permit_ok') }}</dd></template>
        </dl>
        <DealChat v-if="open.deal" :deal="open.deal" side="store" :at="at" :typing-key="`job:${open.id}`" @changed="load" />
      </template>
    </section>

    <div v-if="iv.open" class="sheet-mask" @click.self="iv.open = false">
      <form class="sheet" data-testid="iv-sheet" @submit.prevent="sendInterview">
        <div class="sheet-head"><b>{{ t('hr.iv.title') }}</b></div>
        <div class="sheet-body fm">
          <label class="f"><span>{{ t('hr.iv.at') }}</span><input v-model="iv.at" type="datetime-local" required data-testid="iv-at" /></label>
          <label class="f"><span>{{ t('hr.iv.who') }}</span><input v-model="iv.who" maxlength="30" :placeholder="t('hr.iv.who_ph')" data-testid="iv-who" /></label>
          <label class="f"><span>{{ t('hr.iv.bring') }}</span><input v-model="iv.bring" maxlength="100" :placeholder="t('hr.iv.bring_ph')" /></label>
          <p class="small muted">{{ t('hr.iv.where', { address }) }}</p>
          <div v-if="error" class="banner bad small">{{ error }}</div>
        </div>
        <div class="sheet-foot"><button class="btn primary block" :disabled="busy || !iv.at" data-testid="iv-send">{{ t('hr.iv.send') }}</button></div>
      </form>
    </div>
    <div v-if="rj.open" class="sheet-mask" @click.self="rj.open = false">
      <form class="sheet" data-testid="reject-sheet" @submit.prevent="sendReject">
        <div class="sheet-head"><b>{{ t('hr.rj.title') }}</b></div>
        <div class="sheet-body">
          <p class="small muted">{{ t('hr.rj.hint') }}</p>
          <div class="reasons"><label v-for="r in REJECT_REASONS" :key="r" :class="{ on: rj.reason === r }"><input v-model="rj.reason" type="radio" :value="r" :data-reason="r" /> {{ t('hr.rj.' + r) }}</label></div>
        </div>
        <div class="sheet-foot"><button class="btn primary block" :disabled="busy" data-testid="reject-send">{{ t('hr.rj.send') }}</button></div>
      </form>
    </div>
    <HireDialog v-if="hiring && open" :bid="bid" :app="open" @close="hiring = false" @done="hired" />
  </div>
</template>

<style scoped>
.desk { display: grid; grid-template-columns: 200px minmax(0, 340px) minmax(0, 1fr); gap: 14px; align-items: start; }
.jobsel { display: block; padding: 10px 14px 0; }
.jobsel select { width: 100%; font: inherit; border: 1px solid var(--line); border-radius: 8px; padding: 6px 8px; background: #fff; }
.lst { display: grid; max-height: 75vh; overflow-y: auto; }
.arow { display: flex; gap: 10px; align-items: flex-start; border: 0; border-bottom: 1px solid var(--line); background: none; text-align: start; padding: 12px 14px; cursor: pointer; font: inherit; color: var(--ink); border-inline-start: 3px solid transparent; }
.arow.on { background: var(--pink); border-inline-start-color: var(--brand); }
.ava { flex: none; width: 36px; height: 36px; border-radius: 50%; background: #3c6fd1; color: #fff; display: grid; place-items: center; font-weight: 700; }
.ava.big { width: 48px; height: 48px; font-size: 20px; }
.grow { flex: 1; min-width: 0; display: grid; gap: 2px; }
.l1 { display: flex; align-items: center; gap: 6px; }
.l1 small { margin-inline-start: auto; }
.newm { font-style: normal; font-size: 11px; background: var(--brand); color: #fff; border-radius: 4px; padding: 0 5px; }
.num { font-style: normal; font-size: 11px; min-width: 16px; height: 16px; border-radius: 8px; background: #d4380d; color: #fff; display: inline-grid; place-items: center; padding: 0 4px; }
.arow small { font-size: 12.5px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.one { display: grid; gap: 12px; }
.who { display: flex; gap: 12px; align-items: center; flex-wrap: wrap; }
.nm { font-size: 18px; }
.acts { display: flex; gap: 8px; flex-wrap: wrap; }
.cardkv { display: grid; grid-template-columns: 72px minmax(0, 1fr); gap: 6px 10px; margin: 0; padding: 10px 12px; border-radius: 10px; background: #fbf6ee; }
.cardkv dt { color: var(--muted); }
.cardkv dd { margin: 0; }
.okc { color: #2f7a2a; }
.fm { display: grid; gap: 10px; }
.f { display: grid; gap: 4px; }
.f input { font: inherit; border: 1px solid var(--line); border-radius: 8px; padding: 7px 10px; }
.reasons { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px; }
.reasons label { display: flex; align-items: center; gap: 6px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; cursor: pointer; }
.reasons label.on { border-color: var(--brand); color: var(--brand); }
@media (max-width: 1199px) {
  .desk { grid-template-columns: 180px minmax(0, 1fr); }
  .one { grid-column: 1 / -1; }
}
@media (max-width: 767px) {
  .desk { grid-template-columns: minmax(0, 1fr); }
  .ox-rail { position: static; }
  .ox-rail-list { display: flex; overflow-x: auto; }
  .ox-cat { flex: none; width: auto; }
}
</style>
