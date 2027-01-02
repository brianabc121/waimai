<script setup lang="ts">
// The frame of the back office is on every one of its pages, so it brings no
// page's words or code with it: what the menu says and its red numbers are in
// officeNav.ts, a dialog comes down when it is opened (docs/MERCHANT_PERF_DESIGN.md
// SD4; tests/officenav.test.mjs).
import LangButton from './LangButton.vue'
import { computed, defineAsyncComponent, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { get, post } from '../api'
import { dropHere, keepHere } from '../here'
import { locale, setLocale, t } from '../i18n'
import { can, currentRole, hqOfStore, logout, openHQ, reloadUser, sellsGoods, sellsParcel, sellsServices, session, setAdminView } from '../session'
import { pagePerms } from '../perms'
import { hireOnly as hireOnlyNow, hireOnlyPage, homesOnly as homesOnlyNow, homesOnlyPage, parcelOnly, storeShows } from '../help/reach'
import { featureFresh, featureKept, featureLink, featureOn, featureSeen, featureTipHere, pageFeature, pagesOff } from '../features'
import type { FeatureTip } from '../types'
import HelperNav from '../help/HelperNav.vue'
import HelperAsk from '../help/HelperAsk.vue'
import { isDesk } from '../help/side'
import { onReveal } from '../help/walk'
import { useShell } from '../shell'
import { aboutSome, type LiveHint } from '../live'
import { useBadges, type BadgePart, type Badges } from '../badges'
import { featureName, hireNew, homesBadge, intentName, meetupsHereNew, postsNew, ypFlagged } from '../officeNav'
import '../orderKind'
import { OUTSIDE_COLOR, loadWorkShifts, workShifts } from '../workShifts'
import './parcel/parcelBrief'
import PrepBanner from './prep/PrepBanner.vue'
import FeeLockBar from './FeeLockBar.vue'
import { guide, loadGuide } from '../onboarding'
import { loadMemberBrief, memberBrief, memberDay } from '../stickers'
import { tones } from '../tones'
import { todo } from '../help/todo'
import { keepGet } from '../keep'

const ApprovePinDialog = defineAsyncComponent(() => import('./ApprovePinDialog.vue'))
const GuideTips = defineAsyncComponent(() => import('./start/GuideTips.vue'))
const FeatureTipBar = defineAsyncComponent(() => import('./features/FeatureTip.vue'))
const PhoneBindDialog = defineAsyncComponent(() => import('./prep/PhoneBindDialog.vue'))
const ShiftCountSheet = defineAsyncComponent(() => import('./ShiftCountSheet.vue'))
const TwoStepDialog = defineAsyncComponent(() => import('./TwoStepDialog.vue'))

const router = useRouter(), route = useRoute()
// the hints of the opening guide are fetched once a link asks for them (?guide=…)
const guided = ref(false)
watch(() => route.query.guide, g => { if (g) guided.value = true }, { immediate: true })
// a page marked fresh is a page of its own for every address: a copy opened
// from the manual's editor edits the copy (review 5b80f72 F09a-1). 'brand':
// by the path and ?brand= only (the template pages: another channel, template
// or brand typed into the address is another page, while ?channel= changing
// on a template's page is not: review 21f1e0c F16-10)
const viewKey = computed(() => {
  const f = route.meta.fresh
  if (f === 'brand') return `${session.branchId}|${route.path}|${String(route.query.brand ?? '')}`
  return f === 'full' ? `${session.branchId}|${route.fullPath}` : f ? `${session.branchId}|${route.path}` : String(session.branchId)
})
const shell = useShell('store')
const role = computed(() => currentRole()?.role ?? '')
// a page the person's role may not open (docs/STAFF_ACCESS_DESIGN.md §6.4)
const blocked = computed(() => { const p = pagePerms(route.path); return !!p && !can(...p) })
// what the menu shows: the rules live in help/reach.ts, which the helper
// answers by too (docs/HELPER_DESIGN.md 18.1)
const hireOnly = computed(() => hireOnlyNow())
// a real estate agent's slim back office (docs/HOMES_DESIGN.md FY55)
const homesOnly = computed(() => homesOnlyNow())
const show = storeShows
// any other page of the back office takes it to its guide
watch(() => [route.path, hireOnly.value, homesOnly.value] as const, ([p, ho, hm]) => {
  if ((ho && p.startsWith('/merchant') && !hireOnlyPage(p)) || (hm && p.startsWith('/merchant') && !homesOnlyPage(p))) void router.replace('/merchant/start')
  // a store that only sells services opens on its service orders
  else if (p === '/merchant/orders' && !sellsGoods() && sellsServices()) void router.replace('/merchant/service-orders')
  // and one that only sends parcels on its shipments
  else if (p === '/merchant/orders' && parcelOnly()) void router.replace('/merchant/parcel/orders')
}, { immediate: true })
// "开通点单": it starts selling, and the opening guide takes it from there
const opening = ref(false), openModes = ref<string[]>(['delivery', 'pickup']), openBusy = ref(false), openErr = ref('')
async function openOrdering() {
  if (!session.branchId || !openModes.value.length) return
  openBusy.value = true; openErr.value = ''
  try {
    await post(`/merchant/branches/${session.branchId}/open-ordering`, { modes: openModes.value })
    await reloadUser()
    opening.value = false
    void loadGuide(session.branchId)
    void router.push('/merchant/start')
  } catch (e) { openErr.value = (e as Error).message }
  openBusy.value = false
}
// 平台下单 only once the store is on a delivery platform (docs/ORDER_TYPES_DESIGN.md §7.1)
// the running shift in the side bar opens the count of the drawer for who may count (docs/SHIFT_DESIGN.md §5.5)
const counting = ref(false)
const mayCount = computed(() => can('cash.count', 'reconcile'))
const showPlatform = computed(() => show('/merchant/order/platform') && !!currentRole()?.platforms)
// Menu groups with pages under them fold; all start folded except the one the
// open page is in, which opens by itself. 员工 and 设置 are pages themselves with
// an arrow beside them (like 服务订单): only the pages under them open the group.
const groupPages: Record<string, string[]> = {
  staff: ['/merchant/hiring', '/merchant/training', '/merchant/checklists', '/merchant/rota', '/merchant/requests'],
  set: ['/merchant/open-api'],
  pos: ['/merchant/order/', '/merchant/queue'], orders: ['/merchant/orders', '/merchant/progress', '/merchant/voids'], svc: ['/merchant/service-desk', '/merchant/venues', '/merchant/home-visits', '/merchant/classes', '/merchant/booking', '/merchant/schedule'],
  msg: ['/merchant/messages', '/merchant/groups', '/merchant/rider-chats', '/merchant/support', '/merchant/assistant', '/merchant/telegram'],
  deco: ['/merchant/media', '/merchant/templates'], fin: ['/merchant/cash', '/merchant/bills', '/merchant/reconcile', '/merchant/shifts', '/merchant/commission', '/merchant/credit', '/merchant/fees'],
  dlv: ['/merchant/dispatch', '/merchant/riders', '/merchant/addresses'], stock: ['/merchant/stock'], parcel: ['/merchant/parcel/'], mk: ['/merchant/marketing', '/merchant/packs', '/merchant/promos', '/merchant/item-promos', '/merchant/card-sends', '/merchant/posts', '/merchant/group-runs', '/merchant/meetups', '/merchant/tg', '/merchant/yp', '/merchant/homes'],
  fy: ['/merchant/homes'],
}
const openGrps = ref<Record<string, boolean>>({})
const isOpen = (g: string) => !!openGrps.value[g]
function toggleGrp(g: string) { openGrps.value = { ...openGrps.value, [g]: !openGrps.value[g] } }
function openFor(p: string) {
  for (const [g, pages] of Object.entries(groupPages))
    if (pages.some(x => p === x || p.startsWith(x.endsWith('/') ? x : x + '/'))) openGrps.value = { ...openGrps.value, [g]: true }
}
watch(() => route.path, openFor, { immediate: true })
// 进阶功能 (docs/MERCHANT_FEATURES_DESIGN.md): a group with one page left is
// that page (GJ4); a page of a feature just turned on says 新 till it is
// opened (§6), and its group opens
const many = (...paths: string[]) => paths.filter(p => show(p)).length > 1
// 堂食下单 hides when it is off (§22.2); its desk without ordering is kept
// for 扫码下单, opened from 桌台
const dineShown = computed(() => show('/merchant/order/dine') && featureOn('dine_orders'))
const posMany = computed(() => [dineShown.value, show('/merchant/order/delivery'), showPlatform.value, show('/merchant/queue'), show('/merchant/order/topup')].filter(Boolean).length > 1)
const ordersMany = computed(() => many('/merchant/orders', '/merchant/progress', '/merchant/voids'))
const dlvAny = computed(() => show('/merchant/dispatch') || show('/merchant/riders') || show('/merchant/addresses'))
const dlvMany = computed(() => many('/merchant/dispatch', '/merchant/riders', '/merchant/addresses'))
const staffSubs = computed(() => ['/merchant/hiring', '/merchant/training', '/merchant/checklists', '/merchant/rota', '/merchant/requests'].some(p => show(p)))
const fresh = featureFresh
watch(() => [route.path, currentRole()?.features?.fresh] as const, ([p]) => {
  featureSeen(p)
  for (const [g, pages] of Object.entries(groupPages))
    if (pages.some(x => x.endsWith('/') ? false : fresh(x))) openGrps.value = { ...openGrps.value, [g]: true }
}, { immediate: true })
const feats = computed(() => currentRole()?.features ?? null)
// a page of a feature that is off, opened by its address (GJ8)
const featOff = computed(() => pagesOff(pageFeature(route.path), route.path))
// a page kept though its features are off, for the money still there (GJ7):
// looked at and paid back, nothing new sold
const featKept = computed(() => {
  const ks = pageFeature(route.path).split('|').filter(Boolean)
  return ks.length && !ks.some(featureOn) ? ks.find(featureKept) ?? '' : ''
})
// the helper's 看看在哪 and 带我去 (docs/HELPER_DESIGN.md ZS15, ZS16): the
// group the page is in opens, and on a phone the drawer
let unReveal: (() => void) | null = null
onMounted(() => { unReveal = onReveal((p, drawer) => { openFor(p); if (drawer && shell.narrow.value) shell.open.value = true }) })
onBeforeUnmount(() => unReveal?.())
const posts = computed(() => currentRole()?.posts ?? [])
const inStore = computed(() => posts.value.some(p => p.kind !== 'rider'))

// Clocking on and off from the back office: the same shift as in the workbench.
const shift = ref<{ on_duty: boolean } | null>(null)
onMounted(async () => { if (role.value) shift.value = await get<{ on_duty: boolean }>('/work/shift').catch(() => null) })
// someone with no post who has daily checklists (sent to managers, say) does them on the workbench;
// at the desk, "我的清单" opens them in a drawer (docs/CHECKLIST_DESIGN.md §7.5)
const ckMine = ref(false), ckLeft = ref(0), ckLate = ref(0), ckOpen = ref(false)
const WorkChecklist = defineAsyncComponent(() => import('./work/WorkChecklist.vue'))
// the number on "每日清单": items overdue and answers abnormal no manager looked at (§8.2)
const ckBadge = ref(0)
// the number on "申请审批": requests waiting for the reader (docs/STAFF_REQUEST_DESIGN.md §10);
// "我的申请" opens the person's own in a drawer, as on the workbench (§9)
const rqBadge = ref(0), rqOpen = ref(false), rqTodo = ref(0), jgTodo = ref(0)
const WorkRequests = defineAsyncComponent(() => import('./work/WorkRequests.vue'))
// the person's warnings and the store's rules sit in the same drawer (§8)
const WorkDiscipline = defineAsyncComponent(() => import('./work/WorkDiscipline.vue'))
const rqMine = computed(() => !!role.value && role.value !== 'owner' && !session.user?.is_platform_admin && !!session.branchId && featureOn('requests'))
function onCk(n: number, late: number) { ckLeft.value = n; ckLate.value = late }
// a clock-on that did not go through says so: the button alone not moving
// was read as clocked on (review 5b80f72 F03-18)
const shiftErr = ref('')
async function toggleShift() {
  if (!shift.value) return
  shiftErr.value = ''
  try { shift.value = await post<{ on_duty: boolean }>('/work/shift', { on_duty: !shift.value.on_duty, branch_id: session.branchId }) }
  catch (e) { shiftErr.value = t('shift_failed', { e: (e as Error).message }) }
}

// The number on "messages": customers' chat messages nobody at the desk has
// read. When it grows while another page is open, a line across the top says
// so (with a soft tone, unless the order sound is switched off).
const chatUnread = ref(0), chatNew = ref(false)
// and the platform's answers on "platform support"
const supportUnread = ref(0)
let chatKnown = -1, supportKnown = -1
function tone() {
  if (keepGet('order-sound') === 'off') return
  tones([[660, 0, 0.4, 0.2]])
}
// A request the message assistant wrote up rings its own two notes and says
// what kind it is, red when urgent (docs/MESSAGE_ASSISTANT_DESIGN.md §7.2).
const need = ref<{ kind: string; urgent: boolean } | null>(null)
let needKnown = -1
function needTone() {
  if (keepGet('order-sound') === 'off') return
  tones([[880, 0, 0.32, 0.18], [1175, 0.18, 0.32, 0.18]])
}
function onChats(r: NonNullable<Badges['chat']>) {
  const nd = r.needs
  if (nd && needKnown >= 0 && nd.latest > needKnown && nd.pending > 0) {
    need.value = { kind: intentName(nd.intent || 'other'), urgent: nd.urgent > 0 }
    chatNew.value = false
    needTone()
  }
  if (nd) { needKnown = nd.latest; if (!nd.pending) need.value = null }
  const n = r.unread + (r.telegram_unread ?? 0) // the customers on Telegram stand in the same list
  if (chatKnown >= 0 && n > chatKnown && route.path !== '/merchant/messages' && !need.value) { chatNew.value = true; tone() }
  if (!n) chatNew.value = false
  chatKnown = chatUnread.value = n
  if (supportKnown >= 0 && r.support_unread > supportKnown && route.path !== '/merchant/support') tone()
  supportKnown = supportUnread.value = r.support_unread
}
// new comments under the store's posts (docs/FEED_PLAZA_DESIGN.md §5.3),
// customers' meetups held at the store since it last looked
// (docs/MEETUP_DESIGN.md HZ49), the customer groups' @me, in red and counted
// in the groups' number (docs/CUSTOMER_GROUP_DESIGN.md §9.1), new applications
// to the store's jobs (docs/SECONDHAND_JOBS_DESIGN.md §7.5), the store's
// directory entries people said are wrong (docs/YELLOW_PAGES_DESIGN.md HY49)
const groupAts = ref(0)
// the platform's fees, for the bar over the pages
const fees = ref<Badges['fees']>()
// all the menu's numbers come in one request, the ones this person may see
// of the features the store has on (docs/MERCHANT_FEATURES_DESIGN.md §13,
// GJ19: the basics ask 客户消息 and 服务费 only)
const count = useBadges(() => session.branchId, () => {
  const w: BadgePart[] = []
  if (can('chat.reply')) w.push('chat')
  if (can('chat.reply') && show('/merchant/groups')) w.push('groups')
  if (can('checklist.view') && featureOn('checklists')) w.push('checklists')
  if (can('request.approve', 'discipline.manage') && featureOn('requests')) w.push('requests')
  if (role.value && !session.user?.is_platform_admin && featureOn('checklists')) w.push('mine')
  if (can('post.write') && featureOn('posts')) w.push('comments')
  if (can('post.write') && featureOn('meetups')) w.push('meetups')
  if (can('hire.manage') && featureOn('hiring')) w.push('hires')
  if (can('post.write') && show('/merchant/yp')) w.push('yp')
  if (show('/merchant/homes')) w.push('homes')
  w.push('fees')
  return w
}, b => {
  if (b.chat) onChats(b.chat)
  if (b.groups) groupAts.value = b.groups.ats
  if (b.checklists) ckBadge.value = b.checklists.overdue + b.checklists.unseen
  if (b.requests != null) rqBadge.value = b.requests
  // 我的清单 goes with 每日清单 (docs/MERCHANT_FEATURES_DESIGN.md GJ15)
  if (b.mine) { ckMine.value = b.mine.any && featureOn('checklists'); onCk(b.mine.left, b.mine.late) }
  if (b.comments != null) postsNew.value = b.comments
  if (b.meetups != null) meetupsHereNew.value = b.meetups
  if (b.hires != null) hireNew.value = b.hires
  if (b.yp != null) ypFlagged.value = b.yp
  if (b.homes) homesBadge.value = b.homes
  if (b.fees) fees.value = b.fees
})
// 房源's red number: conversations not read and homes about to end (FY53)
const homesNew = computed(() => homesBadge.value.unread + homesBadge.value.ending)
const requestsChanged = () => void count('requests')
// 每日清单 turned off meanwhile: 我的清单 goes with it (it is not asked any more)
watch(() => featureOn('checklists'), on => { if (!on) ckMine.value = false })
// a change of the store's role permissions or of this person's role comes as a
// refresh of the store: re-read what this person may do
let chatSoon = 0, permSoon = 0
// a hint that names conversations moves the number of their kind alone (docs/IM_PERF_DESIGN.md LT8)
const PART: Record<string, BadgePart> = { store: 'chat', support: 'chat', hiring: 'hires', house: 'homes' }
const parts = new Set<BadgePart>()
const countSoon = (e: Event) => {
  for (const c of (e as CustomEvent<LiveHint>).detail?.convs ?? []) { const p = PART[c.split(':')[0]]; if (p) parts.add(p) }
  if (!aboutSome(e)) parts.add('chat').add('groups')
  if (!parts.size) return
  clearTimeout(chatSoon); chatSoon = window.setTimeout(() => { void count(...parts); parts.clear() }, 400)
  if (aboutSome(e)) return
  clearTimeout(permSoon); permSoon = window.setTimeout(reloadUser, 1500)
}
// the running work shift under the role (docs/SHIFT_DESIGN.md §7); read again now and then, as shifts change with the clock;
// not read while 班次 is off (docs/MERCHANT_FEATURES_DESIGN.md GJ19), read at once when it is turned on
let shiftTimer = 0
const readShifts = () => { if (session.branchId && role.value && featureOn('work_shifts')) void loadWorkShifts(session.branchId) }
onMounted(() => { readShifts(); shiftTimer = window.setInterval(readShifts, 300000) })
watch(() => featureOn('work_shifts'), on => { if (on) readShifts() })
// 在线 (docs/IM_UX_DESIGN.md §6.18): the store's customers see "店员在线"
// while someone who answers them has the back office in view (the server
// says which of the store's desks this person counts at)
const herePath = computed(() => session.branchId ? `/merchant/branches/${session.branchId}/presence` : null)
watch(herePath, (p, was) => { if (was) dropHere(was); keepHere(p) }, { immediate: true })
onBeforeUnmount(() => { if (herePath.value) dropHere(herePath.value) })
onBeforeUnmount(() => window.clearInterval(shiftTimer))
onMounted(() => { window.addEventListener('live-refresh', countSoon); window.addEventListener('requests-changed', requestsChanged) })
onBeforeUnmount(() => {
  clearTimeout(chatSoon); clearTimeout(permSoon)
  window.removeEventListener('live-refresh', countSoon); window.removeEventListener('requests-changed', requestsChanged)
})
watch(() => route.path, p => { if (p === '/merchant/messages') chatNew.value = false })
async function out() { if (!(await logout())) return; session.loaded = true; router.replace('/login') }
const viewing = computed(() => !!session.user?.is_platform_admin)
// Managers and owners keep their own approval code (docs/STAFF_ACCESS_DESIGN.md §7).
const pinOpen = ref(false)
// the number the account signs in with and resets its password with (docs/MERCHANT_SIGNUP_DESIGN.md §10.1)
const phoneOpen = ref(false)
// two-step sign-in, which owners and managers may turn on (docs/SECURITY_DESIGN.md SEC-6)
const twoStepOpen = ref(false)
const officePage = computed(() => route.path === '/merchant' || route.path.startsWith('/merchant/'))
// the opening guide (docs/MERCHANT_SIGNUP_DESIGN.md §7.4): the owner's, first
// in the menu while the store gets ready and for a month after opening, then
// under the settings; kept fresh as the owner goes from page to page
const owner = computed(() => role.value === 'owner' && !viewing.value)
// 系统建议 (docs/MERCHANT_FEATURES_DESIGN.md §8.1, GJ9): none worked out for
// the store today, the owner's back office asks once; the one to tell is
// shown on its page (全部订单、商品、员工)
watch(() => owner.value && !!currentRole()?.features?.tip_due, async due => {
  const f = currentRole()?.features, bid = session.branchId
  if (!due || !f || !bid) return
  f.tip_due = false
  const r = await post<{ tip: FeatureTip | null }>(`/merchant/branches/${bid}/features/tip`).catch(() => null)
  if (r?.tip && !r.tip.page_seen && session.branchId === bid) f.tip = r.tip
}, { immediate: true })
const tipHere = computed(() => owner.value ? featureTipHere(route.path) : null)
const myGuide = computed(() => owner.value && guide.branch === session.branchId ? guide.info : null)
const guidePinned = computed(() => !!myGuide.value?.pinned)
// 员工 and 设置 fold like the groups above. Folded, 员工 carries the numbers of
// the pages under it, so nothing waiting is hidden; 设置 gets an arrow only when
// something is under it, and the guide under it opens it too.
const staffBadge = computed(() => (show('/merchant/hiring') ? hireNew.value : 0) + (show('/merchant/checklists') ? ckBadge.value : 0) + (show('/merchant/requests') ? rqBadge.value : 0))
const guideUnder = computed(() => !!myGuide.value?.listed && !guidePinned.value)
// what the helper's hippo may remind of (docs/HELPER_DESIGN.md ZS42 ①): the
// opening guide's required steps before the store opens, the requests
// waiting, today's checklist tasks left
watch(() => [myGuide.value, rqBadge.value, ckMine.value, ckLeft.value] as const, ([g, rq, mine, left]) => {
  todo.guide = g?.preparing && g.pinned ? g.steps.filter(x => x.required && !x.done && !x.skipped).length : 0
  todo.requests = rq
  todo.checklists = mine ? left : 0
}, { immediate: true })
const settingsSubs = computed(() => show('/merchant/open-api') || guideUnder.value)
watch(() => guideUnder.value && route.path === '/merchant/start', on => { if (on) openGrps.value = { ...openGrps.value, set: true } }, { immediate: true })
watch([() => session.branchId, owner, () => route.path], ([b, o], old) => {
  if (!b || !o) return
  const sameStore = old && old[0] === b && old[1] === o
  // a store that never had the guide is asked once
  if (!sameStore || guide.info?.listed) void loadGuide(b)
}, { immediate: true })
// the store membership ends within 7 days (docs/STICKER_DESIGN.md Q25): a line
// over the pages for the owner and the managers, once a day
const memberHidden = ref('')
const memberKey = computed(() => memberBrief.state?.ends_at ? `mb-hide-${memberBrief.bid}-${memberBrief.state.ends_at}-${new Date().toDateString()}` : '')
watch([() => session.branchId, role], ([b, r]) => {
  if (b && (r === 'owner' || r === 'manager') && !viewing.value) void loadMemberBrief(b)
}, { immediate: true })
const memberSoon = computed(() => {
  const s = memberBrief.state
  if (!s?.soon || memberBrief.bid !== session.branchId || !(role.value === 'owner' || role.value === 'manager') || viewing.value) return null
  try { if (memberHidden.value === memberKey.value || localStorage.getItem(memberKey.value)) return null } catch { /* shown */ }
  return s
})
function hideMemberBanner() { memberHidden.value = memberKey.value; try { localStorage.setItem(memberKey.value, '1') } catch { /* this page only */ } }
const onOpened = () => { if (session.branchId && owner.value) void loadGuide(session.branchId) }
onMounted(() => window.addEventListener('store-opened', onOpened))
onBeforeUnmount(() => window.removeEventListener('store-opened', onOpened))
function backToAdmin() { setAdminView(null); location.href = '/admin/merchants' }
// the head office of this store's chain, one click away (docs/CHAIN_DESIGN.md §5.2)
const myHQ = computed(() => viewing.value ? null : hqOfStore())
</script>

<template>
  <div class="shell" :class="{ drawer: shell.drawer.value, open: shell.open.value }">
    <header class="shell-top no-print">
      <button class="shell-menu" data-testid="nav-open" :aria-label="t('nav_menu')" @click="shell.show()"><i></i><i></i><i></i></button>
      <b class="grow shell-name">{{ currentRole()?.branch_name }}</b>
      <HelperAsk v-if="isDesk(route.path)" />
      <button v-if="ckMine" class="shiftbtn" @click="ckOpen = true">{{ t('dk.desk.mine') }}<template v-if="ckLeft"> {{ ckLeft }}</template></button>
      <button v-if="shift" class="shiftbtn" :class="{ on: shift.on_duty }" :title="t(shift.on_duty ? 'shift_end' : 'shift_start')" @click="toggleShift">
        <i></i>{{ t(shift.on_duty ? 'shift_on' : 'shift_start') }}</button>
    </header>
    <div v-if="ckOpen" class="ckdesk-mask no-print" data-testid="desk-checklists" @click.self="ckOpen = false">
      <aside class="ckdesk">
        <div class="row between ckdesk-h"><b>{{ t('dk.desk.mine') }}</b><button class="btn link" :aria-label="t('close')" @click="ckOpen = false">×</button></div>
        <p class="small muted ckdesk-s">{{ t('dk.desk.hint') }}</p>
        <WorkChecklist desk :active="ckOpen" @count="onCk" />
      </aside>
    </div>
    <div v-if="rqOpen" class="ckdesk-mask no-print" data-testid="desk-requests" @click.self="rqOpen = false">
      <aside class="ckdesk">
        <div class="row between ckdesk-h"><b>{{ t('rq.desk.mine') }}</b><button class="btn link" :aria-label="t('close')" @click="rqOpen = false">×</button></div>
        <p class="small muted ckdesk-s">{{ t('rq.desk.hint') }}</p>
        <WorkRequests desk @count="rqTodo = $event" />
        <WorkDiscipline desk @count="jgTodo = $event" />
      </aside>
    </div>
    <div class="shell-mask no-print" @click="shell.open.value = false"></div>
    <nav class="staffbar no-print">
      <div class="shell-brand">
        <b class="grow">{{ currentRole()?.branch_name }}</b>
        <button v-if="!shell.narrow.value" class="shell-fold" data-testid="nav-fold" :title="t('nav_fold')" :aria-label="t('nav_fold')" @click="shell.fold()">«</button>
        <button v-else class="shell-fold" :aria-label="t('close')" @click="shell.open.value = false">×</button>
      </div>
      <HelperNav v-if="!shell.narrow.value" part="search" />
      <button v-if="myHQ" class="hq-back" data-testid="nav-hq-back" @click="openHQ(myHQ.merchant_id)"><span class="rtl-flip">‹</span> {{ t('ls.back') }}</button>
      <div v-if="role && !viewing" class="shell-role" data-testid="nav-role"><span class="rtag" :class="role">{{ t('role.' + role) }}</span><span class="who">{{ session.user?.display_name }}<small v-if="currentRole()?.via" class="muted"> · {{ t('ls.from_hq') }}</small></span></div>
      <component :is="mayCount ? 'button' : 'div'" v-if="workShifts?.now && !viewing && featureOn('work_shifts')" class="shell-shift" :class="{ act: mayCount }" data-testid="nav-shift"
        :title="mayCount ? t('wc.title') : t('ws.now')" @click="mayCount && (counting = true)">
        <i :style="{ background: workShifts.now.shift?.color || OUTSIDE_COLOR }"></i>
        <span class="who">{{ workShifts.now.shift ? `${workShifts.now.shift.name} ${workShifts.now.shift.start}–${workShifts.now.shift.end}` : t('ws.outside') }}</span>
      </component>
      <div class="shell-links">
        <router-link v-if="guidePinned" to="/merchant/start" class="navstart" data-testid="nav-start"><span class="grow">{{ t(hireOnly ? 'ho.guide' : homesOnly ? 'fy.sm.guide' : 'og.nav') }}</span>
          <span class="navprog">{{ myGuide!.done }}/{{ myGuide!.total }}</span></router-link>
        <router-link v-else-if="hireOnly || homesOnly" to="/merchant/start" data-testid="nav-home">{{ t('ho.home') }}</router-link>
        <template v-if="hireOnly">
          <router-link v-if="show('/merchant/hiring')" to="/merchant/hiring" data-testid="nav-hiring">{{ t('hr.nav') }}<span v-if="hireNew" class="navnum" data-testid="nav-hiring-new">{{ hireNew > 99 ? '99+' : hireNew }}</span></router-link>
          <router-link v-if="show('/merchant/tg')" :to="{ path: '/merchant/tg', query: { tab: 'plan', ch: 'jobs' } }" data-testid="nav-jobs-tg">{{ t('tg.ch.nav_jobs') }}</router-link>
          <router-link v-if="show('/merchant/staff')" to="/merchant/staff" data-testid="nav-staff">{{ t('staff') }}</router-link>
          <router-link v-if="show('/merchant/messages')" to="/merchant/messages" data-testid="nav-messages" @click="count('chat')">{{ t('msg.nav') }}<span v-if="chatUnread + supportUnread" class="navnum">{{ chatUnread + supportUnread > 99 ? '99+' : chatUnread + supportUnread }}</span></router-link>
          <router-link v-if="show('/merchant/settings')" :to="{ path: '/merchant/settings', hash: '#set-pictures' }" data-testid="nav-profile">{{ t('ho.profile') }}</router-link>
          <router-link v-if="show('/merchant/settings')" to="/merchant/settings">{{ t('settings') }}</router-link>
        </template>
        <template v-else-if="homesOnly">
          <template v-if="show('/merchant/homes')">
            <button class="navgrp" :class="{ open: isOpen('fy') }" :aria-expanded="isOpen('fy')" data-testid="nav-fy" @click="toggleGrp('fy')"><span class="grow">{{ t('fy.sm.nav') }}</span><span v-if="!isOpen('fy') && homesNew" class="navnum">{{ homesNew > 99 ? '99+' : homesNew }}</span><i class="caret"></i></button>
            <template v-if="isOpen('fy')">
              <router-link to="/merchant/homes" class="navsub" exact-active-class="router-link-active" data-testid="nav-homes">{{ t('fy.sm.nav_list') }}<span v-if="homesBadge.ending" class="navnum">{{ homesBadge.ending }}</span></router-link>
              <router-link to="/merchant/homes/talks" class="navsub" data-testid="nav-homes-talks">{{ t('fy.sm.nav_talks') }}<span v-if="homesBadge.unread" class="navnum" data-testid="nav-homes-unread">{{ homesBadge.unread > 99 ? '99+' : homesBadge.unread }}</span></router-link>
              <router-link to="/merchant/homes/stats" class="navsub" data-testid="nav-homes-stats">{{ t('fy.sm.nav_stats') }}</router-link>
              <router-link v-if="show('/merchant/tg')" :to="{ path: '/merchant/tg', query: { tab: 'plan', ch: 'homes' } }" class="navsub" data-testid="nav-homes-tg">{{ t('tg.ch.nav_homes') }}</router-link>
            </template>
          </template>
          <router-link v-if="show('/merchant/hiring')" to="/merchant/hiring" data-testid="nav-hiring">{{ t('hr.nav') }}<span v-if="hireNew" class="navnum" data-testid="nav-hiring-new">{{ hireNew > 99 ? '99+' : hireNew }}</span></router-link>
          <router-link v-if="show('/merchant/staff')" to="/merchant/staff" data-testid="nav-staff">{{ t('staff') }}</router-link>
          <router-link v-if="show('/merchant/messages')" to="/merchant/messages" data-testid="nav-messages" @click="count('chat')">{{ t('msg.nav') }}<span v-if="chatUnread + supportUnread" class="navnum">{{ chatUnread + supportUnread > 99 ? '99+' : chatUnread + supportUnread }}</span></router-link>
          <router-link v-if="show('/merchant/settings')" :to="{ path: '/merchant/settings', hash: '#set-pictures' }" data-testid="nav-profile">{{ t('fy.sm.profile') }}</router-link>
          <router-link v-if="show('/merchant/settings')" to="/merchant/settings">{{ t('settings') }}</router-link>
        </template>
        <template v-else>
        <template v-if="dineShown || show('/merchant/order/delivery') || showPlatform || show('/merchant/queue') || show('/merchant/order/topup')">
          <button v-if="posMany" class="navgrp" :class="{ open: isOpen('pos') }" :aria-expanded="isOpen('pos')" data-testid="nav-pos" @click="toggleGrp('pos')"><span class="grow">{{ t('pos.nav') }}</span><i class="caret"></i></button>
          <template v-if="isOpen('pos') || !posMany">
            <router-link v-if="dineShown" to="/merchant/order/dine" :class="{ navsub: posMany }" data-testid="nav-pos-dine">{{ t('pos.dine') }}</router-link>
            <router-link v-if="show('/merchant/order/delivery')" to="/merchant/order/delivery" :class="{ navsub: posMany }" data-testid="nav-pos-delivery" :title="t('pos.delivery_hint')">{{ t('pos.delivery') }}</router-link>
            <router-link v-if="showPlatform" to="/merchant/order/platform" :class="{ navsub: posMany }" data-testid="nav-pos-platform" :title="t('pos.platform_hint')">{{ t('pos.platform') }}<i v-if="fresh('/merchant/order/platform')" class="navnew">{{ t('gj.new') }}</i></router-link>
            <router-link v-if="show('/merchant/queue')" to="/merchant/queue" :class="{ navsub: posMany }" data-testid="nav-queue">{{ t('qu.nav') }}<i v-if="fresh('/merchant/queue')" class="navnew">{{ t('gj.new') }}</i></router-link>
            <router-link v-if="show('/merchant/order/topup')" to="/merchant/order/topup" :class="{ navsub: posMany }" data-testid="nav-topup">{{ t('sv.desk') }}</router-link>
          </template>
        </template>
        <button v-if="show('/merchant/orders') && ordersMany" type="button" class="navgrp" :class="{ open: isOpen('orders') }"
          :aria-expanded="isOpen('orders')" data-testid="nav-orders-fold" @click="toggleGrp('orders')">
          <span class="grow">{{ t('ok.order_list') }}</span><i class="caret" aria-hidden="true"></i>
        </button>
        <router-link v-else-if="show('/merchant/orders')" to="/merchant/orders" data-testid="nav-orders" @click="shell.open.value = false">{{ t('ok.order_list') }}</router-link>
        <template v-if="(isOpen('orders') && ordersMany) || !show('/merchant/orders')">
          <router-link v-if="show('/merchant/orders')" to="/merchant/orders" class="navsub" data-testid="nav-orders"
            @click="shell.open.value = false">{{ t('bl.f.all') }}</router-link>
          <router-link v-if="show('/merchant/progress')" to="/merchant/progress" :class="{ navsub: show('/merchant/orders') }" data-testid="nav-progress">{{ t('kp.nav') }}<i v-if="fresh('/merchant/progress')" class="navnew">{{ t('gj.new') }}</i></router-link>
          <router-link v-if="show('/merchant/voids')" to="/merchant/voids" :class="{ navsub: show('/merchant/orders') }" data-testid="nav-voids">{{ t('vd.log.title') }}<i v-if="fresh('/merchant/voids')" class="navnew">{{ t('gj.new') }}</i></router-link>
        </template>
        <template v-if="show('/merchant/service-orders')">
          <div class="navrow">
            <router-link to="/merchant/service-orders" data-testid="nav-service-orders">{{ t('ok.service_orders') }}</router-link>
            <button class="navfold" :class="{ open: isOpen('svc') }" :aria-expanded="isOpen('svc')"
              :aria-label="t(isOpen('svc') ? 'nav.collapse' : 'nav.expand')" data-testid="nav-svc-fold" @click="toggleGrp('svc')"><i class="caret"></i></button>
          </div>
          <template v-if="isOpen('svc')">
            <router-link to="/merchant/service-desk" class="navsub" data-testid="nav-service-desk">{{ t('bk.dk.title') }}</router-link>
            <router-link v-if="currentRole()?.tables" to="/merchant/venues" class="navsub" data-testid="nav-venues">{{ t('vn.nav') }}</router-link>
            <router-link v-if="show('/merchant/home-visits')" to="/merchant/home-visits" class="navsub" data-testid="nav-home-visits">{{ t('hv.d.nav') }}</router-link>
            <router-link v-if="currentRole()?.classes && show('/merchant/classes')" to="/merchant/classes" class="navsub" data-testid="nav-classes">{{ t('cl.d.nav') }}</router-link>
            <router-link to="/merchant/booking" class="navsub" data-testid="nav-booking">{{ t('bk.cal.nav') }}</router-link>
            <router-link to="/merchant/schedule" class="navsub" data-testid="nav-schedule">{{ t('bk.sch.nav') }}</router-link>
          </template>
        </template>
        <template v-if="sellsParcel() && (show('/merchant/parcel/desk') || show('/merchant/parcel/orders') || show('/merchant/parcel/arrivals') || show('/merchant/parcel/setup') || show('/merchant/parcel/claims'))">
          <button class="navgrp" :class="{ open: isOpen('parcel') }" :aria-expanded="isOpen('parcel')" data-testid="nav-parcel" @click="toggleGrp('parcel')"><span class="grow">{{ t('jy.nav') }}</span><i class="caret"></i></button>
          <template v-if="isOpen('parcel')">
            <router-link v-if="show('/merchant/parcel/desk')" to="/merchant/parcel/desk" class="navsub" data-testid="nav-parcel-desk">{{ t('jy.n.desk') }}</router-link>
            <router-link v-if="show('/merchant/parcel/pack')" to="/merchant/parcel/pack" class="navsub" data-testid="nav-parcel-pack">{{ t('jy.n.pack') }}</router-link>
            <router-link v-if="show('/merchant/parcel/orders')" to="/merchant/parcel/orders" class="navsub" data-testid="nav-parcel-orders">{{ t('jy.n.orders') }}</router-link>
            <router-link v-if="show('/merchant/parcel/batches')" to="/merchant/parcel/batches" class="navsub" data-testid="nav-parcel-batches">{{ t('jy.n.batches') }}</router-link>
            <router-link v-if="show('/merchant/parcel/arrivals')" to="/merchant/parcel/arrivals" class="navsub" data-testid="nav-parcel-arrivals">{{ t('jy.n.arrivals') }}</router-link>
            <router-link v-if="show('/merchant/parcel/desk')" :to="{ path: '/merchant/parcel/desk', query: { view: 'unknown' } }" class="navsub" data-testid="nav-parcel-unknown">{{ t('jy.n.unknown') }}</router-link>
            <router-link v-if="show('/merchant/parcel/claims')" to="/merchant/parcel/claims" class="navsub" data-testid="nav-parcel-claims">{{ t('jy.n.claims') }}</router-link>
            <router-link v-if="show('/merchant/parcel/setup')" to="/merchant/parcel/setup" class="navsub" data-testid="nav-parcel-setup">{{ t('jy.n.settings') }}</router-link>
          </template>
        </template>
        <router-link v-if="show('/merchant/members')" to="/merchant/members" data-testid="nav-members">{{ t('cm.members') }}<i v-if="fresh('/merchant/members')" class="navnew">{{ t('gj.new') }}</i></router-link>
        <router-link v-if="show('/merchant/tables')" to="/merchant/tables">{{ t('tables') }}</router-link>
        <router-link v-if="show('/kitchen')" to="/kitchen" data-testid="nav-kitchen">{{ t('kitchen') }}<i v-if="fresh('/kitchen')" class="navnew">{{ t('gj.new') }}</i></router-link>
        <template v-if="show('/merchant/messages') || show('/merchant/groups') || show('/merchant/rider-chats') || show('/merchant/support')">
          <button class="navgrp" :class="{ open: isOpen('msg') }" :aria-expanded="isOpen('msg')" data-testid="nav-msg" @click="toggleGrp('msg')"><span class="grow">{{ t('msg.nav') }}</span><span v-if="!isOpen('msg') && chatUnread + supportUnread + groupAts" class="navnum" data-testid="nav-msg-unread">{{ chatUnread + supportUnread + groupAts > 99 ? '99+' : chatUnread + supportUnread + groupAts }}</span><i class="caret"></i></button>
          <template v-if="isOpen('msg')">
            <router-link v-if="show('/merchant/messages')" to="/merchant/messages" class="navsub" data-testid="nav-messages" @click="count('chat')">{{ t('msg.customer') }}<span v-if="chatUnread" class="navnum" data-testid="nav-chat-unread">{{ chatUnread > 99 ? '99+' : chatUnread }}</span></router-link>
            <router-link v-if="show('/merchant/groups')" to="/merchant/groups" class="navsub" data-testid="nav-groups" @click="count('groups')">{{ t('grpd.nav') }}<i v-if="fresh('/merchant/groups')" class="navnew">{{ t('gj.new') }}</i><span v-if="groupAts" class="navnum" data-testid="nav-group-ats">{{ groupAts > 99 ? '99+' : groupAts }}</span></router-link>
            <router-link v-if="show('/merchant/rider-chats')" to="/merchant/rider-chats" class="navsub" data-testid="nav-rider-chats">{{ t('rcd.nav') }}<i v-if="fresh('/merchant/rider-chats')" class="navnew">{{ t('gj.new') }}</i></router-link>
            <router-link v-if="show('/merchant/support')" to="/merchant/support" class="navsub" data-testid="nav-support" @click="count('chat')">{{ t('msg.platform') }}<span v-if="supportUnread" class="navnum" data-testid="nav-support-unread">{{ supportUnread > 99 ? '99+' : supportUnread }}</span></router-link>
            <router-link v-if="show('/merchant/assistant')" to="/merchant/assistant" class="navsub" data-testid="nav-assistant">{{ t('ast.nav') }}<i v-if="fresh('/merchant/assistant')" class="navnew">{{ t('gj.new') }}</i></router-link>
          </template>
        </template>
        <router-link v-if="show('/merchant/menu')" to="/merchant/menu">{{ t('menu_admin') }}</router-link>
        <template v-if="show('/merchant/stock')">
          <button class="navgrp" :class="{ open: isOpen('stock') }" :aria-expanded="isOpen('stock')" data-testid="nav-stock" @click="toggleGrp('stock')"><span class="grow">{{ t('kc.nav') }}</span><i v-if="fresh('/merchant/stock')" class="navnew">{{ t('gj.new') }}</i><i class="caret"></i></button>
          <template v-if="isOpen('stock')">
            <router-link to="/merchant/stock" class="navsub" active-class="nav-under" exact-active-class="router-link-active" data-testid="nav-stock-home">{{ t('kc.n.home') }}</router-link>
            <router-link to="/merchant/stock/receive" class="navsub" data-testid="nav-stock-receive">{{ t('kc.n.receive') }}</router-link>
            <router-link v-if="can('inventory.purchase') || can('inventory.return_confirm')" to="/merchant/stock/buy" class="navsub" data-testid="nav-stock-buy">{{ t('kc.n.buy') }}</router-link>
            <router-link to="/merchant/stock/count" class="navsub" data-testid="nav-stock-count">{{ t('kc.n.count') }}</router-link>
            <router-link to="/merchant/stock/waste" class="navsub" data-testid="nav-stock-waste">{{ t('kc.n.waste') }}</router-link>
            <router-link to="/merchant/stock/make" class="navsub" data-testid="nav-stock-make">{{ t('kc.n.make') }}</router-link>
            <router-link v-if="can('inventory.manage')" to="/merchant/stock/templates" class="navsub" data-testid="nav-stock-templates">{{ t('kc.n.templates') }}</router-link>
            <router-link to="/merchant/stock/moves" class="navsub" data-testid="nav-stock-moves">{{ t('kc.n.moves') }}</router-link>
            <router-link v-if="can('inventory.manage')" to="/merchant/stock/report" class="navsub" data-testid="nav-stock-report">{{ t('kc.n.report') }}</router-link>
            <router-link to="/merchant/stock/settings" class="navsub" data-testid="nav-stock-settings">{{ t('kc.n.settings') }}</router-link>
          </template>
        </template>
        <template v-if="show('/merchant/media') || show('/merchant/templates')">
          <button class="navgrp" :class="{ open: isOpen('deco') }" :aria-expanded="isOpen('deco')" data-testid="nav-deco" @click="toggleGrp('deco')"><span class="grow">{{ t('deco.nav') }}</span><i v-if="fresh('/merchant/templates')" class="navnew">{{ t('gj.new') }}</i><i class="caret"></i></button>
          <template v-if="isOpen('deco')">
            <router-link v-if="show('/merchant/media')" to="/merchant/media" class="navsub" data-testid="nav-media">{{ t('promo_media') }}</router-link>
            <router-link v-if="show('/merchant/templates')" to="/merchant/templates" class="navsub" data-testid="nav-templates">{{ t('templates') }}</router-link>
          </template>
        </template>
        <template v-if="show('/merchant/marketing') || show('/merchant/packs') || show('/merchant/promos') || show('/merchant/item-promos') || show('/merchant/card-sends') || show('/merchant/posts') || show('/merchant/group-runs') || show('/merchant/meetups') || show('/merchant/tg') || show('/merchant/yp') || show('/merchant/homes')">
          <button class="navgrp" :class="{ open: isOpen('mk') }" :aria-expanded="isOpen('mk')" data-testid="nav-mk" @click="toggleGrp('mk')"><span class="grow">{{ t('mk.nav') }}</span><span v-if="!isOpen('mk') && postsNew + meetupsHereNew + ypFlagged + homesNew" class="navnum">{{ postsNew + meetupsHereNew + ypFlagged + homesNew > 99 ? '99+' : postsNew + meetupsHereNew + ypFlagged + homesNew }}</span><i class="caret"></i></button>
          <template v-if="isOpen('mk')">
            <router-link v-if="show('/merchant/marketing')" to="/merchant/marketing" class="navsub" data-testid="nav-marketing">{{ t('mk.campaigns') }}</router-link>
            <router-link v-if="show('/merchant/packs')" to="/merchant/packs" class="navsub" data-testid="nav-packs">{{ t('pk.title') }}</router-link>
            <router-link v-if="show('/merchant/item-promos')" to="/merchant/item-promos" class="navsub" data-testid="nav-item-promos">{{ t('ip.page') }}</router-link>
            <router-link v-if="show('/merchant/promos')" to="/merchant/promos" class="navsub" data-testid="nav-promos">{{ t('promos') }}</router-link>
            <router-link v-if="show('/merchant/tg')" to="/merchant/tg" class="navsub" data-testid="nav-tg">{{ t('tg.nav') }}</router-link>
            <router-link v-if="show('/merchant/group-runs')" to="/merchant/group-runs" class="navsub" data-testid="nav-group-runs">{{ t('gr.nav') }}</router-link>
            <router-link v-if="show('/merchant/card-sends')" to="/merchant/card-sends" class="navsub" data-testid="nav-card-sends">{{ t('sd.nav') }}<i v-if="fresh('/merchant/card-sends')" class="navnew">{{ t('gj.new') }}</i></router-link>
            <router-link v-if="show('/merchant/posts')" to="/merchant/posts" class="navsub" data-testid="nav-posts">{{ t('ps.nav') }}<i v-if="fresh('/merchant/posts')" class="navnew">{{ t('gj.new') }}</i><span v-if="postsNew" class="navnum" data-testid="nav-posts-new">{{ postsNew > 99 ? '99+' : postsNew }}</span></router-link>
            <router-link v-if="show('/merchant/meetups')" to="/merchant/meetups" class="navsub" data-testid="nav-meetups">{{ t('hz.sm.nav') }}<i v-if="fresh('/merchant/meetups')" class="navnew">{{ t('gj.new') }}</i><span v-if="meetupsHereNew" class="navnum" data-testid="nav-meetups-new">{{ meetupsHereNew > 99 ? '99+' : meetupsHereNew }}</span></router-link>
            <router-link v-if="show('/merchant/yp')" to="/merchant/yp" class="navsub" data-testid="nav-yp">{{ t('yp.sm.nav') }}<i v-if="fresh('/merchant/yp')" class="navnew">{{ t('gj.new') }}</i><span v-if="ypFlagged" class="navnum" data-testid="nav-yp-flagged">{{ ypFlagged }}</span></router-link>
            <router-link v-if="show('/merchant/homes')" to="/merchant/homes" class="navsub" data-testid="nav-homes">{{ t('fy.sm.nav') }}<i v-if="fresh('/merchant/homes')" class="navnew">{{ t('gj.new') }}</i><span v-if="homesNew" class="navnum" data-testid="nav-homes-new">{{ homesNew > 99 ? '99+' : homesNew }}</span></router-link>
          </template>
        </template>
        <router-link v-if="show('/merchant/stats')" to="/merchant/stats" data-testid="nav-stats">{{ t('tj.nav') }}<i v-if="fresh('/merchant/stats')" class="navnew">{{ t('gj.new') }}</i></router-link>
        <template v-if="show('/merchant/cash') || show('/merchant/bills') || show('/merchant/reconcile') || show('/merchant/commission') || show('/merchant/credit') || show('/merchant/fees')">
          <button class="navgrp" :class="{ open: isOpen('fin') }" :aria-expanded="isOpen('fin')" data-testid="nav-fin" @click="toggleGrp('fin')"><span class="grow">{{ t('fin.nav') }}</span><i class="caret"></i></button>
          <template v-if="isOpen('fin')">
            <router-link v-if="show('/merchant/cash')" to="/merchant/cash" class="navsub" data-testid="nav-cash">{{ t('cash') }}</router-link>
            <router-link v-if="show('/merchant/bills')" to="/merchant/bills" class="navsub" data-testid="nav-bills">{{ t('bl.nav') }}</router-link>
            <router-link v-if="show('/merchant/reconcile')" to="/merchant/reconcile" class="navsub" data-testid="nav-reconcile">{{ t('rc.nav') }}</router-link>
            <router-link v-if="show('/merchant/shifts') && workShifts?.ever" to="/merchant/shifts" class="navsub" data-testid="nav-shifts">{{ t('wr.nav') }}<i v-if="fresh('/merchant/shifts')" class="navnew">{{ t('gj.new') }}</i></router-link>
            <router-link v-if="show('/merchant/commission')" to="/merchant/commission" class="navsub" data-testid="nav-commission">{{ t('pc.title') }}<i v-if="fresh('/merchant/commission')" class="navnew">{{ t('gj.new') }}</i></router-link>
            <router-link v-if="show('/merchant/credit')" to="/merchant/credit" class="navsub" data-testid="nav-credit">{{ t('sc.p.title') }}</router-link>
            <router-link v-if="show('/merchant/fees')" to="/merchant/fees" class="navsub" data-testid="nav-fees">{{ t('fw.nav') }}</router-link>
          </template>
        </template>
        <template v-if="dlvAny">
          <button v-if="dlvMany" class="navgrp" :class="{ open: isOpen('dlv') }" :aria-expanded="isOpen('dlv')" data-testid="nav-dlv" @click="toggleGrp('dlv')"><span class="grow">{{ t('dlv.nav') }}</span><i class="caret"></i></button>
          <template v-if="isOpen('dlv') || !dlvMany">
            <router-link v-if="show('/merchant/dispatch')" to="/merchant/dispatch" :class="{ navsub: dlvMany }" data-testid="nav-dispatch">{{ t('dsp.nav') }}<i v-if="fresh('/merchant/dispatch')" class="navnew">{{ t('gj.new') }}</i></router-link>
            <router-link v-if="show('/merchant/riders')" to="/merchant/riders" :class="{ navsub: dlvMany }" data-testid="nav-riders">{{ t('riders') }}<i v-if="fresh('/merchant/riders')" class="navnew">{{ t('gj.new') }}</i></router-link>
            <router-link v-if="show('/merchant/addresses')" to="/merchant/addresses" :class="{ navsub: dlvMany }" data-testid="nav-addresses">{{ t('cm.addresses') }}<i v-if="fresh('/merchant/addresses')" class="navnew">{{ t('gj.new') }}</i></router-link>
          </template>
        </template>
        <div v-if="show('/merchant/staff')" class="navrow" data-testid="nav-staff-row">
          <router-link to="/merchant/staff" data-testid="nav-staff">{{ t('staff') }}<span v-if="!isOpen('staff') && staffBadge" class="navnum" data-testid="nav-staff-n">{{ staffBadge > 99 ? '99+' : staffBadge }}</span></router-link>
          <button v-if="staffSubs" type="button" class="navfold" :class="{ open: isOpen('staff') }" :aria-expanded="isOpen('staff')"
            :aria-label="t(isOpen('staff') ? 'nav.collapse' : 'nav.expand')" data-testid="nav-staff-fold" @click="toggleGrp('staff')"><i class="caret"></i></button>
        </div>
        <template v-if="isOpen('staff') || !show('/merchant/staff')">
          <router-link v-if="show('/merchant/hiring')" to="/merchant/hiring" :class="{ navsub: show('/merchant/staff') }" data-testid="nav-hiring">{{ t('hr.nav') }}<i v-if="fresh('/merchant/hiring')" class="navnew">{{ t('gj.new') }}</i><span v-if="hireNew" class="navnum" data-testid="nav-hiring-new">{{ hireNew > 99 ? '99+' : hireNew }}</span></router-link>
          <router-link v-if="show('/merchant/training')" to="/merchant/training" :class="{ navsub: show('/merchant/staff') }" data-testid="nav-training">{{ t('trn.nav') }}<i v-if="fresh('/merchant/training')" class="navnew">{{ t('gj.new') }}</i></router-link>
          <router-link v-if="show('/merchant/checklists')" to="/merchant/checklists" class="navsub" data-testid="nav-checklists" @click="count('checklists')">{{ t('dk.nav') }}<i v-if="fresh('/merchant/checklists')" class="navnew">{{ t('gj.new') }}</i><span v-if="ckBadge" class="navnum" data-testid="nav-checklists-n">{{ ckBadge > 99 ? '99+' : ckBadge }}</span></router-link>
          <router-link v-if="show('/merchant/rota')" to="/merchant/rota" class="navsub" data-testid="nav-rota">{{ t('ro.nav') }}<i v-if="fresh('/merchant/rota')" class="navnew">{{ t('gj.new') }}</i></router-link>
          <router-link v-if="show('/merchant/requests')" to="/merchant/requests" class="navsub" data-testid="nav-requests" @click="count('requests')">{{ t('rq.nav') }}<i v-if="fresh('/merchant/requests')" class="navnew">{{ t('gj.new') }}</i><span v-if="rqBadge" class="navnum" data-testid="nav-requests-n">{{ rqBadge > 99 ? '99+' : rqBadge }}</span></router-link>
        </template>
        <router-link v-if="show('/merchant/brands')" to="/merchant/brands" data-testid="nav-brands">{{ t('br.nav') }}<i v-if="fresh('/merchant/brands')" class="navnew">{{ t('gj.new') }}</i></router-link>
        <div v-if="show('/merchant/settings')" class="navrow" data-testid="nav-settings-row">
          <router-link to="/merchant/settings" data-testid="nav-settings">{{ t('settings') }}</router-link>
          <button v-if="settingsSubs" type="button" class="navfold" :class="{ open: isOpen('set') }" :aria-expanded="isOpen('set')"
            :aria-label="t(isOpen('set') ? 'nav.collapse' : 'nav.expand')" data-testid="nav-settings-fold" @click="toggleGrp('set')"><i class="caret"></i></button>
        </div>
        <template v-if="isOpen('set') || !show('/merchant/settings')">
          <router-link v-if="show('/merchant/open-api')" to="/merchant/open-api" class="navsub" data-testid="nav-open-api">{{ t('oa.nav') }}<i v-if="fresh('/merchant/open-api')" class="navnew">{{ t('gj.new') }}</i></router-link>
          <router-link v-if="guideUnder" to="/merchant/start" class="navsub" data-testid="nav-start-under">{{ t('og.nav') }}</router-link>
        </template>
        <!-- always the last line (docs/MERCHANT_FEATURES_DESIGN.md §5, Q9) -->
        <router-link v-if="feats" to="/merchant/features" class="navfeat" data-testid="nav-features"><span class="grow">＋ {{ t('gj.nav') }}</span>
          <span class="navprog" data-testid="nav-features-n">{{ feats.on }}/{{ feats.total }}</span></router-link>
        </template>
        <router-link v-if="posts.length || ckMine" to="/work">{{ t('my_workbench') }}</router-link>
        <button v-if="ckMine" class="ckmine" :class="{ late: ckLate }" data-testid="my-checklists" @click="ckOpen = true; shell.open.value = false">
          {{ t('dk.desk.mine') }}<span v-if="ckLeft" class="navnum">{{ ckLeft }}</span></button>
        <button v-if="rqMine" class="ckmine" :class="{ late: rqTodo + jgTodo }" data-testid="my-requests-open" @click="rqOpen = true; shell.open.value = false">
          {{ t('rq.desk.mine') }}<span v-if="rqTodo + jgTodo" class="navnum">{{ rqTodo + jgTodo }}</span></button>
      </div>
      <div class="shell-foot">
        <button v-if="shift" class="shiftbtn" :class="{ on: shift.on_duty }" data-testid="office-shift" :data-on="shift.on_duty" :title="t(shift.on_duty ? 'shift_end' : 'shift_start')" @click="toggleShift">
          <i></i>{{ t(shift.on_duty ? 'shift_on' : 'shift_start') }}</button>
        <div class="row between">
          <span class="small grow who">{{ session.user?.display_name }}</span>
          <LangButton class="lang" />
        </div>
        <HelperNav part="row" />
        <button data-help="pin-open" v-if="!viewing && (role === 'owner' || role === 'manager')" class="btn link" data-testid="pin-open" @click="pinOpen = true">{{ t('ap.my') }}<span v-if="!session.user?.has_approve_pin" class="small muted"> · {{ t('ap.not_set') }}</span></button>
        <button v-if="!viewing && (role === 'owner' || role === 'manager')" class="btn link" data-testid="two-step-open" @click="twoStepOpen = true; shell.open.value = false">{{ t('ts.menu') }}<span v-if="!session.user?.two_step" class="small tsuggest"> · {{ t('ts.suggest') }}</span></button>
        <button v-if="!viewing && session.user?.entry !== 'work'" class="btn link" data-testid="phone-open" @click="phoneOpen = true; shell.open.value = false">{{ t('pb.title') }}<span v-if="!session.user?.phone_verified" class="small muted"> · {{ t('ap.not_set') }}</span></button>
        <router-link v-if="!viewing" class="btn link" to="/login/pick" data-testid="switch-identity">{{ t('lg.switch') }}</router-link>
        <button class="btn link" @click="out">{{ t('sign_out') }}</button>
      </div>
    </nav>
    <main class="shell-main">
      <div v-if="need" class="chat-toast" :class="{ urgent: need.urgent }" data-testid="assist-toast" :data-urgent="need.urgent || null">
        <span>{{ t(need.urgent ? 'ast.toast_urgent' : 'ast.toast', { kind: need.kind }) }}</span>
        <router-link :to="{ path: '/merchant/messages', query: { f: 'need' } }" @click="need = null">{{ t('ch.new_msg_go') }}</router-link>
        <button :aria-label="t('close')" @click="need = null">×</button></div>
      <div v-if="shiftErr" class="chat-toast urgent" data-testid="shift-err"><span>{{ shiftErr }}</span>
        <button :aria-label="t('close')" @click="shiftErr = ''">×</button></div>
      <div v-if="chatNew" class="chat-toast" data-testid="chat-toast"><span>{{ t('ch.new_msg') }}</span>
        <router-link to="/merchant/messages" @click="chatNew = false">{{ t('ch.new_msg_go') }}</router-link>
        <button :aria-label="t('close')" @click="chatNew = false">×</button></div>
      <FeeLockBar v-if="session.branchId" mode="store" :told="fees" :ask="() => count('fees')" />
      <div v-if="viewing" class="banner info no-print" style="border-radius:0" data-testid="admin-viewing">
        {{ t('admin_viewing') }} <button class="btn small" style="margin-inline-start:8px" @click="backToAdmin">{{ t('admin_back') }}</button></div>
      <div v-if="memberSoon" class="banner warn no-print mb-banner" data-testid="membership-banner">
        <span>{{ t('mbr.banner', { day: memberDay(memberSoon.ends_at), n: memberSoon.days_left ?? 0 }) }}</span>
        <router-link v-if="role === 'owner'" to="/merchant/membership">{{ t('mbr.banner_go') }}</router-link>
        <button type="button" class="btn link small" @click="hideMemberBanner">{{ t('mbr.banner_x') }}</button></div>
      <div v-if="hireOnly" class="banner info no-print mb-banner" data-testid="hire-only-bar">
        <span class="grow">{{ t('ho.bar') }}</span>
        <button v-if="owner" type="button" class="btn small" data-testid="open-ordering" @click="opening = true">{{ t('ho.open') }} ›</button></div>
      <div v-else-if="homesOnly" class="banner info no-print mb-banner" data-testid="homes-only-bar"><span class="grow">{{ t('fy.sm.bar') }}</span></div>
      <PrepBanner v-else-if="session.branchId && officePage && route.path !== '/merchant/start'" :branch="session.branchId" :owner="owner" />
      <div v-if="!session.branchId" class="page"><div class="banner warn">{{ t('not_found') }}</div></div>
      <div v-else-if="blocked" class="page"><div class="banner warn" data-testid="no-perm">{{ t('rp.no_page') }}</div></div>
      <div v-else-if="featOff" class="page"><div class="banner warn" data-testid="feature-off" :data-feature="featOff">{{ t('gj.page_off', { name: featureName(featOff) }) }}
        <router-link v-if="owner" :to="featureLink(featOff)" data-testid="feature-off-open">{{ t('gj.page_open') }} ›</router-link>
        <template v-else>{{ t('gj.page_ask') }}</template></div></div>
      <template v-else>
        <div v-if="featKept" class="banner info no-print mb-banner" data-testid="feature-kept" :data-feature="featKept">
          <span class="grow">{{ t('gj.page_kept', { name: featureName(featKept) }) }}</span>
          <router-link v-if="owner" :to="featureLink(featKept)" class="small" data-testid="feature-kept-open">{{ t('gj.page_open') }} ›</router-link></div>
        <FeatureTipBar v-if="tipHere" :key="tipHere.feature" :tip="tipHere" />
        <router-view :key="viewKey" />
      </template>
    </main>
    <div v-if="opening" class="sheet-mask" @click.self="opening = false">
      <form class="sheet" data-testid="open-ordering-sheet" @submit.prevent="openOrdering">
        <div class="sheet-head"><h2>{{ t('ho.open_title') }}</h2></div>
        <div class="sheet-body stack">
          <p class="muted small">{{ t('ho.open_sub') }}</p>
          <label v-for="m in ['delivery', 'pickup', 'dine_in']" :key="m" class="opt"><input v-model="openModes" type="checkbox" :value="m" :data-mode="m" />
            <span class="grow"><b>{{ t('su.m.' + m) }}</b><br /><small class="muted">{{ t('su.m.' + m + '_sub') }}</small></span></label>
          <div v-if="openErr" class="banner bad">{{ openErr }}</div>
        </div>
        <div class="sheet-foot row">
          <button type="button" class="btn grow" @click="opening = false">{{ t('cancel') }}</button>
          <button class="btn primary grow" :disabled="openBusy || !openModes.length" data-testid="open-ordering-go">{{ t('ho.open_go') }}</button>
        </div>
      </form>
    </div>
    <ApprovePinDialog v-if="pinOpen" @close="pinOpen = false" />
    <PhoneBindDialog v-if="phoneOpen" @close="phoneOpen = false" />
    <TwoStepDialog v-if="twoStepOpen" @close="twoStepOpen = false; reloadUser()" />
    <ShiftCountSheet v-if="counting" @close="counting = false" />
    <GuideTips v-if="guided && owner && session.branchId" />
  </div>
</template>

<style>
.tsuggest { color: #c2410c; }
.hq-back { display: flex; align-items: center; gap: 6px; width: 100%; margin: 0 0 10px; background: none; border: 1px dashed #6e5a3e; border-radius: 9px; color: #f3c969;
  font: inherit; font-weight: 600; padding: 7px 10px; cursor: pointer; }
.hq-back:hover { background: #262c34; }
.mb-banner { border-radius: 0; display: flex; gap: 10px; align-items: center; flex-wrap: wrap; }
.navstart { display: flex !important; align-items: center; gap: 8px; background: rgba(248, 210, 122, .14); border-radius: 8px; font-weight: 600; }
.navstart .navprog { font-size: 12px; background: #f8d27a; color: #5c1a0f; border-radius: 99px; padding: 1px 8px; font-weight: 700; }
/* ＋ 进阶功能, the last line of the menu, and 新 on a page just turned on (docs/MERCHANT_FEATURES_DESIGN.md §5, §6) */
.navfeat { display: flex !important; align-items: center; gap: 8px; margin-top: 6px; border: 1px dashed #6e5a3e; border-radius: 8px; color: #f3c969 !important; font-weight: 600; }
.navfeat .navprog { font-size: 12px; color: #f3c969; font-variant-numeric: tabular-nums; }
.navnew { margin-inline-start: 6px; padding: 0 5px; border-radius: 6px; background: #f8d27a; color: #5c1a0f; font-size: 10.5px; font-style: normal; font-weight: 700; line-height: 16px; }
.shiftbtn { background: none; border: 1px solid #8b949e; color: #fff; border-radius: 999px; padding: 4px 12px; font-size: 12.5px; cursor: pointer; white-space: nowrap; }
.shiftbtn i { display: inline-block; width: 7px; height: 7px; border-radius: 50%; background: #8b949e; margin-inline-end: 5px; }
.shiftbtn.on { border-color: #3fb950; } .shiftbtn.on i { background: #3fb950; }
.ckmine { display: flex; align-items: center; gap: 6px; width: 100%; background: none; border: 0; color: #c9ced6; font: inherit; font-weight: 600; text-align: start; padding: 9px 10px; border-radius: 8px; cursor: pointer; }
.ckmine:hover { background: #262c34; }
.ckmine.late .navnum { background: #d92d20; }
.ckdesk-mask { position: fixed; inset: 0; background: rgba(0, 0, 0, .35); z-index: 60; display: flex; justify-content: flex-end; }
.ckdesk { width: min(440px, 100vw); height: 100%; overflow-y: auto; background: var(--bg, #faf6f0); box-shadow: -4px 0 18px rgba(0, 0, 0, .15); }
.ckdesk-h { padding: 14px 16px 0; font-size: 17px; } .ckdesk-s { padding: 0 16px; margin: 4px 0 0; }
</style>

<style scoped>
.staffbar { scrollbar-width: none; }
.staffbar::-webkit-scrollbar { display: none; }
</style>
