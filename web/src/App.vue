<script setup lang="ts">
// The call layer sits beside the pages, so a voice call goes on while its
// two sides move around the site (views/chat/CallLayer.vue); "copy card"
// says where to paste it, whichever page it was copied on; an iPhone's three
// steps to the home screen (docs/IM_UX_DESIGN.md §7.1). They load beside
// the page rather than in the entry script, so that the first screen comes
// sooner (docs/SEO_DESIGN.md §12).
//
// The plaza's lists are kept while one looks at what is in them, so the way
// back finds them where they were (docs/PLAZA_PC_DESIGN.md §13). On a
// computer a post opened from a list opens over it (§7): the list under the
// window is the page the history entry remembers (plazaOverlay.ts). A job
// opened from the jobs' list is shown beside it the same way (§10).
//
// On a computer the top bar's message button opens the messages in a window
// over the page (imPop.ts); the window stays, hidden, once opened.
import { computed, defineAsyncComponent, h, onMounted, ref, type Component, type VNode } from 'vue'
import { useRoute, useRouter, type RouteLocationNormalizedLoaded } from 'vue-router'
import { OVER_PATH, overFrom } from './plazaOverlay'
import { storeKey } from './storeKey'
import { viewAsk } from './viewReason'
import { imPop, popped } from './imPop'
import { get } from './api'
import { feeRefused } from './feeRefused'
import { chatVideoOn, videoOn } from './video/shown'
import { sideOf } from './help/side'

const CallLayer = defineAsyncComponent(() => import('./views/chat/CallLayer.vue'))
const ClipToast = defineAsyncComponent(() => import('./views/chat/ClipToast.vue'))
const HomeGuide = defineAsyncComponent(() => import('./views/im/HomeGuide.vue'))
const MessagesPopup = defineAsyncComponent(() => import('./views/im/MessagesPopup.vue'))
const PlazaOverlay = defineAsyncComponent(() => import('./views/plaza/PlazaOverlay.vue'))
// the platform says why it opens a conversation (docs/SECURITY_DESIGN.md SEC-8)
const ViewReasonDialog = defineAsyncComponent(() => import('./views/admin/ViewReasonDialog.vue'))
// the open API's sandbox says so on every page (docs/OPEN_API_DESIGN.md §10)
const SandboxBar = defineAsyncComponent(() => import('./views/sandbox/SandboxBar.vue'))
// a write refused while the merchant can only look for its platform fees (docs/PLATFORM_FEE_DESIGN.md §4.9)
const FeeLockDialog = defineAsyncComponent(() => import('./views/FeeLockDialog.vue'))
// a video on its way, on whichever page (docs/PLAZA_VIDEO_DESIGN.md §6.3)
const VideoPill = defineAsyncComponent(() => import('./video/VideoPill.vue'))
const ChatVideoPill = defineAsyncComponent(() => import('./video/ChatVideoPill.vue'))
// the helper, on the pages that have one, once the page is up and only where
// the platform has it on: none of it is downloaded elsewhere (docs/HELPER_DESIGN.md §5);
// first only its button, the rest once it is needed (HelperStub)
const HelperStub = defineAsyncComponent(() => import('./help/HelperStub.vue'))
const helperOn = ref<Record<string, boolean>>({})
const helperLook = ref('')
// and only once the router is at the first page: until then the path is "/",
// and the customer's helper would start on a back-office page
const routed = ref(false)
const helperSide = computed(() => { const s = sideOf(route.path); return routed.value && !popped && !!s && !!helperOn.value[s] })
const settled = ref(false)
onMounted(() => {
  const w = window as Window & { requestIdleCallback?: (f: () => void, o?: { timeout: number }) => number }
  if (w.requestIdleCallback) w.requestIdleCallback(() => { settled.value = true }, { timeout: 2500 })
  else setTimeout(() => { settled.value = true }, 1200)
})
const sandbox = ref(false)
get<{ sandbox?: boolean; helper?: Record<string, boolean>; helper_look?: string }>('/config').then(c => { sandbox.value = !!c.sandbox; helperOn.value = c.helper ?? {}; helperLook.value = c.helper_look ?? '' }, () => {})

// the lists kept: the four channels of the plaza and a person's page
const KEEP = ['PlazaHome', 'FollowingHome', 'NewsHome', 'MarketHome', 'JobsHome', 'PersonPage']
const nameOf = (c: unknown) => c && typeof c === 'object' ? String((c as { name?: string; __name?: string }).name || (c as { __name?: string }).__name || '') : ''
function keyOf(path: string, c: unknown, q: Record<string, unknown> = {}): string | undefined {
  const n = nameOf(c)
  // 换分店 goes from one outlet's page to another's: a page of its own (docs/CHAIN_DESIGN.md §8.3)
  if (n === 'StoreShell') return storeKey(path, q)
  if (!KEEP.includes(n)) return undefined
  // one plaza, whichever city's address it is at; one page per person
  return n === 'PersonPage' ? path : n
}

const route = useRoute(), router = useRouter()
void router.isReady().then(() => { routed.value = true }, () => { routed.value = true })
// the list under the window: its page, as it was, if it was opened already
// (a page loaded afresh at the post's address has no list to show under it)
const under = computed(() => {
  if (!OVER_PATH.test(route.path)) return null
  const from = overFrom()
  if (!from) return null
  const r = router.resolve(from)
  const rec = r.matched[r.matched.length - 1]
  const c = rec?.components?.default
  if (!c || typeof c !== 'object') return null
  const p = rec.props?.default
  const props = p === true ? r.params : typeof p === 'function' ? p(r as unknown as RouteLocationNormalizedLoaded) : p && typeof p === 'object' ? p : {}
  return { path: r.path, c: c as Component, props: props as Record<string, unknown> }
})
// a post or a listing opens in a window; a job is shown beside its list by the list itself
const overKind = computed(() => /^\/(p|market)\//.exec(route.path)?.[1] as 'p' | 'market' | undefined)
const view = (page: VNode | undefined) => under.value ? h(under.value.c, under.value.props) : page
const pageKey = (page: VNode | undefined, r: RouteLocationNormalizedLoaded) => under.value ? keyOf(under.value.path, under.value.c) : freshKey(r) ?? keyOf(r.path, page?.type, r.query)
// a page of its own for every address of a page marked fresh, when it is not
// in a layout (the layouts key their own): the next try of an exam is not
// the last one's page (review 5b80f72 F09a-5)
function freshKey(r: RouteLocationNormalizedLoaded): string | undefined {
  const f = r.matched.length === 1 ? r.matched[0].meta.fresh : undefined
  return f === 'full' ? r.fullPath : f ? r.path : undefined
}
</script>

<template>
  <router-view v-slot="{ Component, route: r }">
    <KeepAlive :include="KEEP" :max="6">
      <component :is="view(Component)" :key="pageKey(Component, r)" />
    </KeepAlive>
  </router-view>
  <PlazaOverlay v-if="under && overKind" :kind="overKind" :id="String(route.params.id)" />
  <ViewReasonDialog v-if="viewAsk.open" />
  <MessagesPopup v-if="imPop.ever && !popped" />
  <CallLayer /><ClipToast /><HomeGuide />
  <SandboxBar v-if="sandbox" />
  <FeeLockDialog v-if="feeRefused.lock" />
  <VideoPill v-if="videoOn" />
  <ChatVideoPill v-if="chatVideoOn" />
  <HelperStub v-if="settled && helperSide" :on="helperOn" :look="helperLook" />
</template>
