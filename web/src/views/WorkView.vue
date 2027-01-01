<script setup lang="ts">
// The staff workbench: one screen for people who work in the store or deliver.
// A person's posts decide which identities they have; they switch between
// "in store" (their stations, the packing counter) and "rider" (deliveries).
import LangButton from './LangButton.vue'
import HelperNav from '../help/HelperNav.vue'
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { dropHere, keepHere } from '../here'
import { useRoute, useRouter } from 'vue-router'
import { locale, pick, setLocale, t } from '../i18n'
import { currentRole, identities, logout, session, type Identity } from '../session'
import { featureOn } from '../features'
import type { Post } from '../types'
import WorkRider from './work/WorkRider.vue'
import WorkStore from './work/WorkStore.vue'
import MyShifts from './work/MyShifts.vue'
import MyServiceDay from './work/MyServiceDay.vue'
import MyCommission from './work/MyCommission.vue'
import WorkChecklist from './work/WorkChecklist.vue'
import WorkRequests from './work/WorkRequests.vue'
import MyLearning from './training/MyLearning.vue'
import WorkRota from './work/WorkRota.vue'
import WorkDiscipline from './work/WorkDiscipline.vue'
import WorkStock from './work/WorkStock.vue'
import WorkStockTodo from './work/WorkStockTodo.vue'
import { get, post } from '../api'
import { disablePush, enablePush, forgetPush, push, setupWorkbench } from './work/push'
import { native, platform } from './work/native'
import { duty, openAppSettings } from './work/duty'
import { dropKept, keptShelf } from './training/offline'
import type { TShelf } from '../training'
import './training/dueStrings'
import './training/examStrings2'
import './training/examStrings3'
import type { PDaily } from './training/practice'
import { dropQueue } from './work/offline'
import { dropCkQueue } from './work/ckOffline'
import './work/strings'
import '../parcel'
import '../officeNav'
import '../checklist'
import './checklist/strings'
import { loadWorkShifts, workShifts } from '../workShifts'
import FeeLockBar from './FeeLockBar.vue'

const router = useRouter()
const route = useRoute()
// 在线 (docs/IM_UX_DESIGN.md §6.18): the customer of an order sees its rider online
onMounted(() => keepHere('/work/presence'))
onBeforeUnmount(() => dropHere('/work/presence'))
const role = computed(() => currentRole())
const ids = computed(() => identities())
const posts = computed(() => role.value?.posts ?? [])
const KEY = computed(() => `work-identity-${session.branchId}`)
const saved = localStorage.getItem(KEY.value) as Identity | null
const identity = ref<Identity>(saved && ids.value.includes(saved) ? saved : ids.value[0] ?? 'store')
// A manager can take a post away while the workbench is open.
watch(ids, v => { if (v.length && !v.includes(identity.value)) identity.value = v[0] })
function become(i: Identity) { identity.value = i; localStorage.setItem(KEY.value, i); sheet.value = false; tab.value = 'tasks' }

type Tab = 'tasks' | 'checklist' | 'done' | 'learn' | 'me'
const tab = ref<Tab>(route.query.tab === 'checklist' ? 'checklist' : route.query.tab === 'learn' ? 'learn' : route.query.tab === 'me' ? 'me' : 'tasks')
// "学习" holds the manuals the person may read (docs/TRAINING_DESIGN.md §8.1)
watch(tab, (v, old) => { if (v === 'learn' || old === 'learn') router.replace({ query: v === 'learn' ? { tab: 'learn' } : {} }) })
// a request's push opens it on "我的" (docs/STAFF_REQUEST_DESIGN.md §9); the red dot: one sent back to the person
const rqOpen = ref<number | null>(Number(route.query.request) || null)
// a push about the rota opens its week (§6.2)
const roWeek = ref<string | null>(typeof route.query.rota === 'string' ? route.query.rota : null)
// a checklist item opens 库存 to count a sheet or take goods in (docs/INVENTORY_DESIGN.md §27.7)
const stockOpen = ref<string | null>(typeof route.query.stock === 'string' ? route.query.stock : null)
// 库存待办 on the task page (docs/INVENTORY_FORM_DESIGN.md §12, Q14): its number joins the tab's; a row opens its form under 我的 → 库存
const stockLeft = ref(0)
function openStock(what: string) { stockOpen.value = what; if (hasTasks.value || ck.any) tab.value = 'me' }
const rqTodo = ref(0)
// a warning or praise's push opens it (§8.2); the dot: letters to sign, rules to read again
const jgOpen = ref<number | null>(Number(route.query.action) || null)
const jgTodo = ref(0)
onMounted(async () => {
  if (!session.branchId || role.value?.role === 'owner' || !featureOn('requests')) return
  const [rq, jg] = await Promise.all([get<{ todo: number }>(`/work/requests?branch=${session.branchId}`).catch(() => null),
    get<{ to_ack: number; unread: number }>(`/work/actions?branch=${session.branchId}`).catch(() => null)])
  rqTodo.value = rq?.todo ?? 0
  jgTodo.value = (jg?.to_ack ?? 0) + (jg?.unread ?? 0)
})
// the daily checklists (docs/CHECKLIST_DESIGN.md §7.1): their own tab, its
// number the items to do now; someone with checklists and no post works here too
const ck = reactive({ any: false, ready: false, left: 0, late: 0, next: null as string | null })
// "no post" waits for the checklists to say whether there are any (or a few seconds)
onMounted(() => window.setTimeout(() => { ck.ready = true }, 4000))
const ckRun = ref<number | null>(Number(route.query.run) || null)
// the back office's code for a photo item opens that item (§7.5)
const ckMark = ref<number | null>(Number(route.query.mark) || null)
// a code stuck where an item is done, scanned with the phone's camera (§5.4)
const ckScan = ref<string | null>(typeof route.query.scan === 'string' ? route.query.scan : null)
// a reminder tapped while the workbench is open
watch(() => route.query, q => {
  if (q.tab === 'checklist') {
    tab.value = 'checklist'; ckRun.value = Number(q.run) || null; ckMark.value = Number(q.mark) || null
    ckScan.value = typeof q.scan === 'string' ? q.scan : null
  }
  if (q.tab === 'me') {
    tab.value = 'me'; rqOpen.value = Number(q.request) || null; roWeek.value = typeof q.rota === 'string' ? q.rota : null
    jgOpen.value = Number(q.action) || null
    stockOpen.value = typeof q.stock === 'string' ? q.stock : null
  }
  else if (q.tab === 'learn') tab.value = 'learn'
})
function onCk(n: number, late: number, next: string | null) { ck.left = n; ck.late = late; ck.next = next }
// someone who serves guests (docs/BOOKING_DESIGN.md §10.2) sees "我的今天" first
const serves = ref(false), svcLeft = ref(0)
onMounted(async () => { serves.value = !!(await get<{ staff_ids: number[] }>('/work/service-day').catch(() => null))?.staff_ids.length })
// the musts not learned yet: a number on "学习", and on starting work a line
// when one is due within three days (§8.1); it does not stand in the way
// with the exams to take (docs/TRAINING_EXAM_DESIGN.md §9): one line for both
const learn = reactive({ left: 0, musts: 0, exams: 0, next: null as string | null, soon: false, shut: false })
async function loadLearn() {
  // 学习 is 进阶功能 F10 (docs/MERCHANT_FEATURES_DESIGN.md GJ12): not on, nothing to read
  if (!featureOn('training')) return
  const s = await get<TShelf>(`/work/training?lang=${encodeURIComponent(locale.value)}`).catch(() => keptShelf())
  if (!s) return
  learn.musts = s.must_left ?? 0; learn.exams = s.exams_left ?? 0
  learn.left = learn.musts + learn.exams
  learn.soon = !!s.due_soon || !!s.exam_due_soon
  const days = [s.next_due, s.exam_next_due].filter((d): d is string => !!d).sort()
  learn.next = days[0] ?? null
}
const banner = computed(() => learn.musts && learn.exams ? t('exm.w.banner_both', { n: learn.musts, m: learn.exams, day: learnDay.value })
  : learn.exams ? t('exm.w.banner', { m: learn.exams, day: learnDay.value }) : t('trn.must.banner', { n: learn.musts, day: learnDay.value }))
onMounted(loadLearn)
watch(() => duty.on, (on, was) => { if (on && was === false && duty.loaded) { learn.shut = false; void loadLearn() } })
// the day's three questions (docs/TRAINING_EXAM_DESIGN.md §6.4): a line on
// top once at work; no push, closed it is gone for the day
const daily = ref<PDaily | null>(null)
async function loadDaily() {
  if (!duty.on || !featureOn('training')) { daily.value = null; return }
  daily.value = (await get<{ daily: PDaily | null }>('/work/practice/daily').catch(() => null))?.daily ?? null
}
watch(() => [duty.on, duty.loaded] as const, () => { void loadDaily() }, { immediate: true })
function closeDaily() {
  const d = daily.value
  daily.value = null
  if (d) void post('/work/practice/daily/close', { day: d.day }).catch(() => undefined)
}
// "我的 → 合格证": the exams of "学习"
function certs() { sessionStorage.setItem('trn-seg', 'exam'); tab.value = 'learn' }
// within three days of the store's today: the server says, the phone's day may not be the store's
const dueSoon = computed(() => learn.soon)
const learnDay = computed(() => learn.next ? learn.next.slice(5) : '')
const sheet = ref(false)
const counts = reactive<Record<Identity, number>>({ store: 0, rider: 0 })
const other = computed<Identity>(() => identity.value === 'store' ? 'rider' : 'store')
const postName = (p: Post) => p.kind === 'station' ? pick(p.station_name ?? '', p.station_name_en ?? '') : p.kind === 'packing' ? t('wk.packing') : p.kind === 'custom' ? p.custom_name ?? ''
  : p.kind === 'warehouse' || p.kind === 'pickup_point' ? t('jy.post.' + p.kind) : t('rider')
// the parcel posts open their pages (docs/PARCEL_DESIGN.md §5.9)
const parcelPages = computed(() => [
  ...(posts.value.some(p => p.kind === 'warehouse') ? ['desk', 'pack', 'batches'] : []),
  ...(posts.value.some(p => p.kind === 'pickup_point') ? ['arrivals'] : []),
])
const parcelName: Record<string, string> = { desk: 'jy.n.desk', pack: 'jy.n.pack', batches: 'jy.n.batches', arrivals: 'jy.n.arrivals' }
const storePosts = computed(() => posts.value.filter(p => p.kind === 'station' || p.kind === 'packing').map(postName).join('、'))
const office = computed(() => ['owner', 'manager', 'cashier'].includes(role.value?.role ?? ''))
// tasks of their own: a post, guests to serve, parcel pages
const hasTasks = computed(() => ids.value.length > 0 || serves.value || parcelPages.value.length > 0)
watch(() => [hasTasks.value, ck.any] as const, ([tasks, any]) => { if (!tasks && any && tab.value !== 'me' && tab.value !== 'learn') tab.value = 'checklist' }, { immediate: true })
const isOwner = computed(() => role.value?.role === 'owner')
async function out() {
  const user = session.user?.id
  if (!(await logout())) return
  void dropKept(user)
  await forgetPush()
  // What this person left on the phone is not the next person's business.
  // Unsent delivery steps stay under their own account (opqueue.ts) and are
  // neither shown to nor sent by whoever signs in next.
  dropQueue()
  dropCkQueue()
  for (const k of Object.keys(localStorage)) if (/^work-(points|tasks)/.test(k)) localStorage.removeItem(k)
  session.loaded = true; router.replace('/login')
}
onMounted(setupWorkbench)
// the store's running shift, when it has shifts (docs/SHIFT_DESIGN.md §7)
onMounted(() => { if (session.branchId) void loadWorkShifts(session.branchId) })
const pushError = ref('')
async function togglePush() {
  pushError.value = ''
  try { await (push.on ? disablePush() : enablePush()) } catch (e) { pushError.value = (e as Error).message }
}
const standalone = native || window.matchMedia('(display-mode: standalone)').matches
</script>

<template>
  <div class="phone wk" :data-identity="identity">
    <div class="topbar row between">
      <div><h1 style="font-size:18px">{{ t('wk.title') }}</h1>
        <div class="small" style="opacity:.85">{{ session.user?.display_name }} · {{ role?.branch_name }}<template v-if="workShifts?.now && featureOn('work_shifts')">
          · <span data-testid="wk-shift">{{ workShifts.now.shift ? `${workShifts.now.shift.name} ${workShifts.now.shift.start}–${workShifts.now.shift.end}` : t('ws.outside') }}</span></template></div></div>
      <button v-if="ids.length > 1" class="idsw" data-testid="identity" @click="sheet = true">{{ t('wk.id.' + identity) }}</button>
      <span v-else-if="ids.length" class="idsw solo" data-testid="identity">{{ t('wk.id.' + identity) }}</span>
    </div>
    <FeeLockBar mode="work" />

    <!-- mounted whatever the tab, so that its number and its reminders stay current -->
    <WorkChecklist v-if="featureOn('checklists')" v-show="tab === 'checklist'" :active="tab === 'checklist'" :open-run="ckRun" :open-mark="ckMark" :scan="ckScan" @count="onCk" @any="ck.any = $event; ck.ready = true" />

    <div v-if="!hasTasks && !ck.any && tab !== 'learn'" v-show="ck.ready" class="section stack" data-testid="no-posts">
      <div class="card stack" style="text-align:center;padding:28px 18px">
        <h2>{{ t('wk.no_posts') }}</h2><p class="muted">{{ t('wk.no_posts_hint') }}</p></div>
      <WorkRequests v-if="!isOwner && featureOn('requests')" :open-id="rqOpen" />
      <WorkDiscipline v-if="!isOwner && featureOn('requests')" :open-id="jgOpen" />
      <WorkStockTodo v-if="role?.stock_daily" active @open="openStock" />
      <WorkStock v-if="role?.stock_daily" :open="stockOpen" @opened="stockOpen = null" />
      <button v-if="featureOn('training')" class="btn block" data-testid="no-posts-learn" @click="tab = 'learn'">{{ t('trn.learn') }}</button>
      <router-link v-if="office" class="btn block" to="/merchant/orders">{{ t('wk.back_office') }}</router-link>
      <button class="btn block" @click="out">{{ t('sign_out') }}</button>
    </div>

    <template v-else>
      <div v-if="ck.left && tab === 'tasks'" class="section" style="padding-bottom:0">
        <button class="ckstrip" :class="{ late: ck.late }" data-testid="ck-strip" @click="tab = 'checklist'">
          <span>{{ ck.late ? t('dk.w.banner_late', { n: ck.left, late: ck.late }) : t('dk.w.strip', { n: ck.left }) }}</span><span class="rtl-flip">›</span></button>
      </div>
      <div v-if="tab === 'tasks' && duty.on && learn.left && dueSoon && !learn.shut" class="section" data-testid="must-banner">
        <div class="banner warn row between wk-must"><button class="grow" @click="tab = 'learn'">📖 {{ banner }}</button>
          <button class="x" :aria-label="t('close')" @click="learn.shut = true">×</button></div>
      </div>
      <div v-if="daily && (tab === 'tasks' || (!hasTasks && tab === 'checklist'))" class="section" data-testid="daily-strip">
        <div class="wk-daily"><router-link class="grow" to="/work/practice?mode=daily" data-act="daily-go">📝 {{ t('exm.d.strip') }}</router-link>
          <router-link class="btn small primary" to="/work/practice?mode=daily">{{ t('exm.d.go') }}</router-link>
          <button class="x" :aria-label="t('exm.d.close')" :title="t('exm.d.close')" data-act="daily-close" @click="closeDaily">×</button></div>
      </div>
      <!-- someone with checklists and no post: under the checklists -->
      <WorkStockTodo v-if="role?.stock_daily" v-show="tab === (hasTasks ? 'tasks' : 'checklist')" :active="tab === (hasTasks ? 'tasks' : 'checklist')"
        @open="openStock" @count="stockLeft = $event" />
      <MyServiceDay v-if="serves" v-show="tab === 'tasks'" @count="svcLeft = $event" />
      <div v-if="parcelPages.length" v-show="tab === 'tasks'" class="section" data-testid="work-parcel-links">
        <div class="card parcel-links">
          <b>{{ t('jy.nav') }}</b>
          <router-link v-for="p in parcelPages" :key="p" class="btn block" :to="`/work/parcel/${p}`" :data-page="p">{{ t(parcelName[p]) }}</router-link>
        </div>
      </div>
      <!-- Both identities stay mounted so each keeps its live stream and its count. -->
      <WorkStore v-if="ids.includes('store')" v-show="identity === 'store' && (tab === 'tasks' || tab === 'done')" :tab="tab === 'done' ? 'done' : 'tasks'"
        :rider-tasks="ids.includes('rider') ? counts.rider : 0" @count="counts.store = $event" @switch="become('rider')" />
      <WorkRider v-if="ids.includes('rider')" v-show="identity === 'rider' && (tab === 'tasks' || tab === 'done')" :tab="tab === 'done' ? 'done' : 'tasks'"
        :active="identity === 'rider'" @count="counts.rider = $event" />

      <div v-if="tab === 'learn' && featureOn('training')" class="section" data-testid="learn"><MyLearning mode="work" @count="learn.left = $event" /></div>

      <div v-if="tab === 'me'" class="section stack" data-testid="me">
        <WorkStock v-if="role?.stock_daily" :open="stockOpen" @opened="stockOpen = null" />
        <WorkRequests v-if="!isOwner && featureOn('requests')" :open-id="rqOpen" @count="rqTodo = $event" />
        <WorkDiscipline v-if="!isOwner && featureOn('requests')" :open-id="jgOpen" @count="jgTodo = $event" />
        <WorkRota v-if="featureOn('rota')" :open-week="roWeek" />
        <div class="card stack">
          <div class="row between"><span class="muted">{{ t('display_name') }}</span><b>{{ session.user?.display_name }}</b></div>
          <div v-if="ids.length" class="row between"><span class="muted">{{ t('wk.identity') }}</span><b>{{ t('wk.id.' + identity + '_long') }}</b></div>
          <div class="row between" style="align-items:flex-start"><span class="muted">{{ t('wk.posts') }}</span>
            <span style="text-align: end" data-testid="my-posts"><span v-for="p in posts" :key="p.kind + (p.station_id ?? '') + (p.custom_post_id ?? '')" class="tag" style="margin:0 0 4px 4px">{{ postName(p) }}</span></span></div>
        </div>
        <button data-help="wk-certs" class="card row between wk-certs" data-testid="my-certs" @click="certs"><span>🏅 {{ t('exm.my.certs') }}</span><span class="rtl-flip muted">›</span></button>
        <MyShifts />
        <MyCommission v-if="serves && featureOn('commission')" />
        <div class="card stack">
          <div class="row between"><span>{{ t('wk.language') }}</span>
            <LangButton data-help="wk-lang" class="btn small" /></div>
          <HelperNav part="switch" />
          <router-link v-if="ids.includes('store')" class="row between" to="/kitchen"><span>{{ t('wk.kitchen_screen') }}</span><span><span class="rtl-flip">›</span></span></router-link>
          <router-link v-if="office" class="row between" to="/merchant/orders"><span>{{ t('wk.back_office') }}</span><span><span class="rtl-flip">›</span></span></router-link>
        </div>
        <div v-if="ids.includes('rider') && push.supported" class="card stack" data-testid="push-card">
          <div class="row between"><span>{{ t('wk.push') }} <span v-if="push.on" class="tag ok">{{ t('wk.push.on') }}</span></span>
            <button class="btn small" :disabled="push.busy || (push.denied && !native)" data-act="push" @click="togglePush">{{ push.on ? t('wk.push.disable') : t('wk.push.enable') }}</button></div>
          <div class="small muted">{{ push.denied ? t(native ? 'wk.push.denied_app' : 'wk.push.denied') : t('wk.push.hint') }}</div>
          <div v-if="pushError" class="banner bad small">{{ pushError }}</div>
        </div>
        <div v-if="native && platform === 'android' && ids.includes('rider')" class="card stack" data-testid="battery-card">
          <b>{{ t('wk.battery') }}</b>
          <div class="small muted">{{ t('wk.battery_hint') }}</div>
          <button class="btn small" @click="openAppSettings">{{ t('wk.app_settings') }}</button>
        </div>
        <p v-if="!standalone" class="muted small" style="text-align:center">{{ t('wk.install') }}</p>
        <button class="btn block" data-testid="sign-out" @click="out">{{ t('sign_out') }}</button>
      </div>

      <nav class="wk-tabs">
        <button v-if="hasTasks" :class="{ on: tab === 'tasks' }" data-testid="tab-tasks" @click="tab = 'tasks'">{{ t('wk.tab.tasks') }}<em v-if="counts[identity] + svcLeft + stockLeft">{{ counts[identity] + svcLeft + stockLeft }}</em></button>
        <button data-help="wk-checklist" v-if="ck.any && featureOn('checklists')" :class="{ on: tab === 'checklist' }" data-testid="tab-checklist" @click="tab = 'checklist'">{{ t('dk.w.tab') }}<em v-if="ck.left" :class="{ late: ck.late }">{{ ck.left }}</em></button>
        <button data-help="wk-done" v-if="hasTasks" :class="{ on: tab === 'done' }" data-testid="tab-done" @click="tab = 'done'">{{ t('wk.tab.done') }}</button>
        <button data-help="wk-learn" v-if="featureOn('training')" :class="{ on: tab === 'learn' }" data-testid="tab-learn" @click="tab = 'learn'">{{ t('trn.learn') }}<em v-if="learn.left">{{ learn.left }}</em></button>
        <button data-help="wk-me" :class="{ on: tab === 'me' }" data-testid="tab-me" @click="tab = 'me'">{{ t('wk.tab.me') }}<i v-if="rqTodo || jgTodo" class="wk-dot"></i></button>
      </nav>
    </template>

    <div v-if="sheet" class="sheet-mask" @click.self="sheet = false">
      <div class="sheet" data-testid="identity-sheet">
        <div class="sheet-body stack">
          <h2>{{ t('wk.switch') }}</h2>
          <button v-for="i in ids" :key="i" class="idopt" :class="{ on: i === identity }" :data-id="i" @click="become(i)">
            <span class="row between"><b>{{ t('wk.id.' + i + '_long') }}</b>
              <span v-if="i === identity" class="tag ok">{{ t('wk.current') }}</span>
              <span v-else-if="counts[i]" class="tag brand">{{ counts[i] }}</span></span>
            <span class="muted small">{{ i === 'store' ? t('wk.posts') + '：' + storePosts + ' · ' : '' }}{{ counts[i] ? t('wk.n_tasks', { n: counts[i] }) : (i === 'rider' && i !== identity ? t('wk.rider_hint') : t('wk.no_tasks_now')) }}</span>
          </button>
          <p class="muted small">{{ t('wk.switch_note') }}</p>
          <button class="btn primary block big" data-testid="switch-go" @click="become(other)">{{ t('wk.switch_to', { name: t('wk.id.' + other) }) }}</button>
        </div>
      </div>
    </div>
  </div>
</template>

<style>
.wk { padding-bottom: 76px; }
.wk .idsw { border: 0; background: rgba(255,255,255,.22); color: #fff; border-radius: 999px; padding: 6px 12px; font-weight: 700; font-size: 13px; cursor: pointer; white-space: nowrap; }
.wk .idsw::after { content: " ▾"; font-size: 11px; } .wk .idsw.solo::after { content: ""; }
.wk-tabs { position: fixed; inset-inline-start: 0; inset-inline-end: 0; bottom: 0; z-index: 20; max-width: 520px; margin: 0 auto; display: flex; background: #fff; border-top: 1px solid var(--line); padding-bottom: env(safe-area-inset-bottom); }
.wk-tabs button { flex: 1; border: 0; background: none; padding: 13px 0; color: var(--muted); font-size: 13.5px; cursor: pointer; }
.wk-tabs button.on { color: var(--brand); font-weight: 700; }
@media (min-width: 768px) {
  .phone.wk { max-width: none; }
  .phone.wk > .topbar { padding: 16px max(20px, calc((100% - 760px) / 2)); }
  .phone.wk > .section, .phone.wk > div > .section, .phone.wk .subbar { max-width: 800px; margin-inline-start: auto; margin-inline-end: auto; padding-inline-start: 20px; padding-inline-end: 20px; }
  .wk-tabs { max-width: 420px; bottom: 16px; border: 1px solid var(--line); border-radius: 999px; overflow: hidden; box-shadow: 0 6px 20px rgba(0,0,0,.12); padding-bottom: 0; }
  .wk { padding-bottom: 96px; }
}
.wk-tabs em { font-style: normal; background: var(--brand); color: #fff; border-radius: 999px; font-size: 11px; padding: 0 6px; margin-inline-start: 4px; }
.wk-tabs em.late { background: var(--bad); }
.wk-tabs .wk-dot { display: inline-block; width: 7px; height: 7px; border-radius: 50%; background: var(--bad); margin-inline-start: 3px; vertical-align: top; }
.wk .ckstrip { display: flex; justify-content: space-between; gap: 10px; width: 100%; border: 1px solid #f1c3a6; background: #fff4ec; color: #a23d0b; border-radius: 12px;
  padding: 9px 14px; font: inherit; font-weight: 600; cursor: pointer; text-align: start; }
.wk .ckstrip.late { border-color: #efb4ab; background: #fdecea; color: #b42318; }
.wk .idopt { display: grid; gap: 3px; width: 100%; text-align: start; border: 1.5px solid var(--line); border-radius: 14px; padding: 12px 14px; background: #fff; cursor: pointer; }
.wk .idopt.on { border-color: var(--brand); background: var(--brand-soft); } .wk .idopt b { font-size: 16px; }
.wk .chips { display: flex; gap: 6px; flex-wrap: wrap; }
.wk .chips button { padding: 6px 12px; border-radius: 999px; background: #fff; border: 1px solid var(--line); font-size: 13px; color: var(--muted); cursor: pointer; }
.wk .chips button.on { background: var(--brand); border-color: var(--brand); color: #fff; font-weight: 700; }
.wk .task { display: grid; grid-template-columns: 1fr auto; gap: 4px 10px; align-items: center; }
.wk .task .q { font-size: 17px; font-weight: 700; } .wk .task .src { font-size: 12.5px; color: var(--muted); }
.wk .task.preparing { border-inline-start: 4px solid var(--info); } .wk .late { color: var(--bad); font-weight: 600; }
.wk .card.fresh { border: 2px solid var(--brand); box-shadow: 0 2px 10px rgba(217,72,15,.15); }
.wk .no { font-size: 18px; } .wk .line { display: flex; gap: 8px; align-items: baseline; }
.wk .pt { width: 9px; height: 9px; border-radius: 50%; flex: none; background: var(--info); } .wk .pt.s { background: var(--brand); }
.wk .k { font-size: 12px; color: var(--muted); } .wk .amt { font-size: 22px; color: var(--brand-dark); font-weight: 700; }
.wk .subbar { position: sticky; top: 0; z-index: 5; background: #fff; border-bottom: 1px solid var(--line); padding: 10px 16px; }
.wk .back { border: 0; background: none; color: var(--ink); font-size: 17px; font-weight: 700; padding: 0; cursor: pointer; }
.wk .quick { display: flex; gap: 8px; flex-wrap: wrap; }
.wk .quick button { border: 1px solid var(--line); border-radius: 999px; padding: 5px 12px; font-size: 13px; background: #fff; cursor: pointer; }
.wk .quick button.on { border-color: var(--brand); color: var(--brand-dark); background: var(--brand-soft); font-weight: 600; }
.wk .seg { display: flex; border: 1px solid var(--line); border-radius: 10px; overflow: hidden; }
.wk .seg button { flex: 1; min-height: 40px; border: 0; background: #fff; font: inherit; cursor: pointer; }
.wk .seg button + button { border-inline-start: 1px solid var(--line); }
.wk .seg button.on { background: var(--brand-soft); color: var(--brand-dark); font-weight: 600; }
.wk-must { gap: 8px; align-items: center; } .wk-must button { border: 0; background: none; font: inherit; color: inherit; text-align: start; cursor: pointer; padding: 0; }
.wk-must .x { font-size: 18px; padding: 0 4px; opacity: .7; }
.wk-daily { display: flex; align-items: center; gap: 8px; background: #eef4fc; border: 1px solid #c9daf3; border-radius: 12px; padding: 8px 10px; }
.wk-daily a.grow { color: #1f4f8f; font-weight: 600; text-decoration: none; }
.wk-daily .x { border: 0; background: none; font-size: 20px; line-height: 1; color: var(--muted); cursor: pointer; padding: 0 4px; }
.wk-certs { width: 100%; font: inherit; text-align: start; cursor: pointer; border: 1px solid var(--line); }
.wk .duty { display: grid; gap: 6px; border-inline-start: 4px solid var(--line); } .wk .duty.on { border-inline-start-color: var(--ok); }
.wk .cash input { font-size: 26px; font-weight: 700; border: 2px solid var(--brand); }
.parcel-links { display: grid; gap: 8px; }
</style>
