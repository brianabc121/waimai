<script setup lang="ts">
// "招聘 → 应聘" (docs/SECONDHAND_JOBS_DESIGN.md §7.5, screens 10, 11): by
// status on the left, the applications in the middle, one on the right with
// its card, the conversation and what to do. A store only ever sees cards
// sent to it, and cannot write to anyone who did not apply.
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { t } from '../../i18n'
import { useLive } from '../../live'
import { REJECT_REASONS, appAbout, appName, appTabs, askPhone, hireError, markApp, readAllApps, rejectApp, setInterview, storeApp, storeApps, storeDeal, type StoreApplication, type StoreJob } from '../../hiring'
import { readDeal } from '../../jobs'
import { when } from '../../im/receipt'
import { catName, dayAgo, langName, statusName } from '../../jobs'
import DealChat from '../jobs/DealChat.vue'
import SeekerCardFace from '../jobs/SeekerCardFace.vue'
import HireDialog from './HireDialog.vue'
import { leaveUnread } from '../../im/seen'
import '../im/presence.css'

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

// Each read is numbered: a slow answer for the tab or the person picked before
// is dropped, so the panel shows the one the buttons act on (F11b-1).
let listSeq = 0, oneSeq = 0
async function loadList() {
  const n = ++listSeq
  try {
    const r = await storeApps(props.bid, tab.value, job.value)
    if (n !== listSeq) return
    list.value = r.applications; counts.value = r.counts
  } catch (e) { if (n === listSeq) error.value = hireError(e) }
}
async function loadOne() {
  const n = ++oneSeq, id = openId.value
  if (!id) { open.value = null; return }
  if (open.value && open.value.id !== id) open.value = null
  try {
    const a = await storeApp(props.bid, id)
    if (n === oneSeq && id === openId.value) open.value = a
  } catch (e) { if (n === oneSeq) { error.value = hireError(e); open.value = null } }
}
async function load() { await Promise.all([loadList(), loadOne()]) }
watch([tab, job], () => { note.value = ''; void router.replace({ query: { ...route.query, status: tab.value, job: job.value || undefined } }); void loadList() })
watch(openId, id => {
  // no sheet left open from the applicant before
  iv.open = false; rj.open = false; hiring.value = false
  void router.replace({ query: { ...route.query, app: id || undefined } }); void loadOne().then(loadList)
})
onMounted(load)
useLive(() => `/merchant/branches/${props.bid}/events`, load, { quiet: true, aside: true, about: c => c.startsWith('hiring:') })

const at = computed(() => storeDeal(props.bid, openId.value))

// 标为未读 for the whole store, and 全部标为已读 (docs/READ_RECEIPT_DESIGN.md §6.3)
const rowMenu = ref<{ a: StoreApplication; x: number; y: number } | null>(null)
const isUnread = (a: StoreApplication) => a.unread > 0 || !!a.marked
const anyUnread = computed(() => (list.value ?? []).some(isUnread))
function openRowMenu(e: MouseEvent, a: StoreApplication) {
  rowMenu.value = { a, x: Math.min(e.clientX, window.innerWidth - 180), y: Math.min(e.clientY, window.innerHeight - 60) }
}
async function mark(a: StoreApplication) {
  rowMenu.value = null
  try {
    if (isUnread(a)) await readDeal(storeDeal(props.bid, a.id))
    else {
      // marked from the open conversation: it is left, or it would be read again at once
      if (openId.value === a.id) { leaveUnread(); openId.value = 0 }
      await markApp(props.bid, a.id, true)
    }
    await loadList()
  } catch (e) { error.value = hireError(e) }
}
const markTitle = (a: StoreApplication) => a.marked ? t('rcp.marked_by', { who: a.marked.by || '—', t: when(a.marked.at) }) : ''
async function readAll() {
  if (!confirm(t('rcp.read_all_q_store'))) return
  try { const r = await readAllApps(props.bid); note.value = t('rcp.read_all_n', { n: r.read }); await loadList() }
  catch (e) { error.value = hireError(e) }
}
// "N 个已读": said for a few seconds, and gone with the tab, the job or the
// search it was said under (it stayed over the list for as long as the desk
// was open; review 21f1e0c F11a+F11b-8)
const note = ref('')
let noteTimer = 0
watch(note, s => { clearTimeout(noteTimer); if (s) noteTimer = window.setTimeout(() => { note.value = '' }, 6000) })
onBeforeUnmount(() => clearTimeout(noteTimer))
const card = computed(() => open.value?.card ?? null)
const asking = computed(() => open.value?.status === 'asking') // they only asked: no card, and nothing to decide
const ended = computed(() => ['hired', 'rejected', 'withdrawn', 'closed'].includes(open.value?.status ?? ''))

// act answers whether the step itself went through: a reading after it that
// fails does not keep the sheet open to send it twice (F11b-16)
async function act(f: () => Promise<unknown>): Promise<boolean> {
  busy.value = true; error.value = ''
  let ok = false
  try { await f(); ok = true } catch (e) { error.value = hireError(e) }
  if (ok) { emit('changed'); await load() }
  busy.value = false
  return ok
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
  if (await act(() => setInterview(props.bid, id, new Date(iv.at).toISOString(), iv.who.trim(), iv.bring.trim()))) iv.open = false
}
const rj = reactive({ open: false, reason: '' })
async function sendReject() {
  const id = openId.value
  if (await act(() => rejectApp(props.bid, id, rj.reason))) rj.open = false
}
const hiring = ref(false)
function hired() { hiring.value = false; void load(); emit('changed') }
</script>

<template>
  <div class="desk" data-testid="apps-desk">
    <aside class="ox-rail">
      <div class="ox-rail-list">
        <button v-for="s in appTabs(counts, tab)" :key="s" type="button" class="ox-cat" :class="{ on: tab === s }" :data-status="s" @click="tab = s">
          <span class="nm">{{ t('hr.a.' + s) }}</span><span class="n" :data-count="s">{{ counts[s] ?? 0 }}</span></button>
      </div>
      <label class="jobsel"><select v-model.number="job" data-testid="apps-job"><option :value="0">{{ t('hr.a.all_jobs') }}</option>
        <option v-for="j in jobs" :key="j.id" :value="j.id">{{ j.title }}</option></select></label>
      <p class="ox-rail-tip">{{ t('hr.a.tip') }}</p>
    </aside>

    <section class="ox-panel flush lst">
      <div v-if="anyUnread" class="readall"><span v-if="note" class="muted" data-testid="apps-read-all-done">{{ note }}</span><button type="button" class="btn link small" data-testid="apps-read-all" @click="readAll">{{ t('rcp.read_all') }}</button></div>
      <div v-else-if="note" class="readall"><span class="muted" data-testid="apps-read-all-done">{{ note }}</span></div>
      <div v-if="list && !list.length" class="ox-empty" data-testid="apps-none">{{ t('hr.a.none') }}</div>
      <button v-for="a in list ?? []" :key="a.id" type="button" class="arow" :class="{ on: openId === a.id }" data-testid="app-row" :data-id="a.id" :data-marked="a.marked ? 1 : null"
        @click="openId = a.id" @contextmenu.prevent="openRowMenu($event, a)">
        <span class="ava">{{ appName(a).slice(0, 1) }}<i v-if="a.presence?.online" class="ix-on" data-testid="app-row-online" aria-hidden="true"></i></span>
        <span class="grow">
          <span class="l1"><b>{{ appName(a) }}</b><i v-if="a.status === 'new'" class="newm">{{ t('hr.a.new_mark') }}</i>
            <i v-if="a.unread" class="num">{{ a.unread }}</i><i v-else-if="a.marked" class="num dot" :title="markTitle(a)" data-testid="app-row-marked"></i><small class="muted">{{ dayAgo(a.last_at ?? a.at) }}</small></span>
          <small>{{ appAbout(a) }}</small>
          <small v-if="a.card?.wants.length" class="muted">{{ a.card.wants.map(catName).join('、') }}<template v-if="a.card.kinds.length"> · {{ a.card.kinds.map(k => t('jb.kind.' + k)).join('/') }}</template></small>
          <small v-if="a.card?.langs.length" class="muted">{{ a.card.langs.map(l => langName(l.code)).join(' · ') }}</small>
        </span>
      </button>
      <template v-if="rowMenu">
        <div class="rmask" @click="rowMenu = null" @contextmenu.prevent="rowMenu = null"></div>
        <div class="rmenu" role="menu" :style="{ left: rowMenu.x + 'px', top: rowMenu.y + 'px' }" data-testid="app-row-menu">
          <button type="button" role="menuitem" data-testid="app-row-mark" @click="mark(rowMenu.a)">{{ t(isUnread(rowMenu.a) ? 'rcp.mark_read' : 'rcp.mark_unread') }}</button>
        </div>
      </template>
    </section>

    <section class="ox-panel one">
      <div v-if="error" class="banner bad" data-testid="apps-error">{{ error }}</div>
      <div v-if="!open" class="ox-empty">{{ t('hr.a.pick') }}</div>
      <template v-else>
        <div class="who" data-testid="app-open" :data-status="open.status">
          <!-- the picture is on the card below -->
          <span v-if="!card || asking" class="ava big">{{ asking ? appName(open).slice(0, 1) : '?' }}</span>
          <div class="grow"><b class="nm">{{ appName(open) }}</b>
            <div class="small muted">{{ appAbout(open) }} · <span class="ox-pill plain info">{{ statusName(open.status) }}</span>
              <span v-if="open.reject_reason" class="small"> {{ t('hr.a.reason', { reason: t('hr.rj.' + open.reject_reason) }) }}</span></div></div>
          <div v-if="!ended && !asking" class="acts">
            <button type="button" class="btn small" :disabled="busy" data-testid="app-interview" @click="newInterview">📅 {{ t('hr.a.do_interview') }}</button>
            <button type="button" class="btn small" :disabled="busy" data-testid="app-reject" @click="rj.open = true; rj.reason = ''">{{ t('hr.a.do_reject') }}</button>
            <button type="button" class="btn primary small" :disabled="busy" data-testid="app-hire" @click="hiring = true">{{ t('hr.a.do_hire') }}</button>
          </div>
          <span v-else-if="open.hired_user_id" class="ox-tag gold">{{ t('hr.a.hired_staff') }}</span>
        </div>
        <!-- the card as the applicant sent it, as they saw it (docs/SEEKER_CARD_DESIGN.md §7) -->
        <p v-if="asking" class="banner info small" data-testid="app-only-asked">{{ t('hr.a.only_asked') }}</p>
        <SeekerCardFace v-else-if="card" :card="card" class="appface" data-testid="app-card" />
        <dl v-if="!asking" class="ox-kv cardkv">
          <template v-if="open.note"><dt>{{ t('hr.a.note') }}</dt><dd>{{ open.note }}</dd></template>
          <dt>{{ t('hr.a.phone') }}</dt>
          <dd><template v-if="open.phone"><a :href="'tel:' + open.phone" data-testid="app-phone">{{ open.phone }}</a></template>
            <template v-else>{{ t('hr.a.no_phone') }} <button v-if="!ended" type="button" class="btn link small" :disabled="busy" data-testid="app-ask-phone" @click="act(() => askPhone(bid, open!.id))">{{ t('hr.a.ask_phone') }}</button></template></dd>
          <template v-if="open.permit === 'have' && open.permit_ok"><dt></dt><dd class="small okc">✓ {{ t('hr.a.permit_ok') }}</dd></template>
        </dl>
        <DealChat v-if="open.deal" :deal="open.deal" side="store" :at="at" :typing-key="`job:${open.id}`" :title="appName(open)" @changed="load" />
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
.ava { position: relative; flex: none; width: 36px; height: 36px; border-radius: 50%; background: #3c6fd1; color: #fff; display: grid; place-items: center; font-weight: 700; }
.ava.big { width: 48px; height: 48px; font-size: 20px; }
.grow { flex: 1; min-width: 0; display: grid; gap: 2px; }
.l1 { display: flex; align-items: center; gap: 6px; }
.l1 small { margin-inline-start: auto; }
.newm { font-style: normal; font-size: 11px; background: var(--brand); color: #fff; border-radius: 4px; padding: 0 5px; }
.num { font-style: normal; font-size: 11px; min-width: 16px; height: 16px; border-radius: 8px; background: #d4380d; color: #fff; display: inline-grid; place-items: center; padding: 0 4px; }
.num.dot { min-width: 9px; width: 9px; height: 9px; padding: 0; border-radius: 50%; }
.readall { display: flex; justify-content: flex-end; align-items: center; gap: 8px; padding: 6px 12px; border-bottom: 1px solid var(--line); font-size: 12.5px; }
.rmask { position: fixed; inset: 0; z-index: 40; }
.rmenu { position: fixed; z-index: 41; background: #fff; border: 1px solid var(--line); border-radius: 10px; box-shadow: 0 8px 24px rgba(0,0,0,.14); padding: 4px; min-width: 140px; }
.rmenu button { display: block; width: 100%; text-align: start; border: 0; background: none; padding: 8px 12px; border-radius: 6px; font: inherit; cursor: pointer; color: var(--ink); }
.rmenu button:hover { background: var(--pink); }
.arow small { font-size: 12.5px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.one { display: grid; gap: 12px; }
.who { display: flex; gap: 12px; align-items: center; flex-wrap: wrap; }
.nm { font-size: 18px; }
.acts { display: flex; gap: 8px; flex-wrap: wrap; }
.appface { margin-bottom: 8px; }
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
