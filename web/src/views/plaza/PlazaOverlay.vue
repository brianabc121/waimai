<script setup lang="ts">
// A post or a listing opened from the plaza on a computer (docs/PLAZA_PC_DESIGN.md
// §7, 效果图 03 and 07): a window over the list, which stays where it was
// under it. The address is its own (/p/<id>, /market/<id>), so it can be
// copied and shared; the same address opened afresh is its page. ✕, Esc, a
// click outside or the browser's back close it; ‹ › and the arrow keys go to
// the one before and after in the list, in the same window.
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { cardLink, type CardView } from '../../cards'
import { holdPage } from '../../holdPage'
import { t } from '../../i18n'
import { closeOver, over, overAt, stepOver, type OverKind } from '../../plazaOverlay'
import { communityError, postDetail, type FeedPost } from '../../posts'
import { postEvent, type PostSrc } from '../../postStats'
import { wideVideo } from '../../video/watch'
import FeedDialogs from '../feed/FeedDialogs.vue'
import { fx } from '../feed/feed'
import PostPanes from '../feed/PostPanes.vue'
import ListingBody from '../market/ListingBody.vue'

const props = defineProps<{ kind: OverKind; id: string }>()
const route = useRoute(), router = useRouter()
const post = ref<FeedPost | null>(null)
const error = ref('')
const from = String(route.query.from ?? '')
const src: PostSrc = from === 'plaza' || from === 'person' || from === 'store' || from === 'mix' ? from : 'detail'
const slug = computed(() => post.value?.author.slug ?? '')
const film = computed(() => props.kind === 'p' && !!post.value && wideVideo(post.value.media))
const solo = computed(() => props.kind === 'p' && !!post.value && !post.value.media.length)

let seq = 0
async function load() {
  if (props.kind !== 'p') return
  const n = ++seq
  error.value = ''
  try {
    const p = await postDetail(Number(props.id), src === 'plaza' || src === 'mix')
    if (n !== seq) return
    post.value = p
    postEvent(p.id, 'open', src)
  } catch (e) { if (n === seq) { post.value = null; error.value = communityError(e) } }
}
watch(() => props.id, load)

const at = computed(() => overAt(props.kind, Number(props.id)))
const hasPrev = computed(() => at.value > 0)
const hasNext = computed(() => at.value >= 0 && (at.value < over.ids.length - 1 || !!over.more))
const step = (by: -1 | 1) => stepOver(router, route, props.kind, Number(props.id), by)
const close = () => closeOver(router)
function card(v: CardView) { const to = cardLink(v); if (to) void router.push(to) }

// the keys, unless a sheet is open over the window or a box is being typed in
const sheet = () => !!(fx.write || fx.report || fx.gate || fx.view || document.querySelector('.ov-win .sheet-mask, .ov-win .menu'))
function keys(e: KeyboardEvent) {
  if (sheet() || e.altKey || e.ctrlKey || e.metaKey) return
  const el = e.target as HTMLElement | null
  if (el && (el.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(el.tagName))) return
  if (e.key === 'Escape') { e.preventDefault(); close() }
  else if (e.key === 'ArrowLeft' && hasPrev.value) { e.preventDefault(); void step(-1) }
  else if (e.key === 'ArrowRight' && hasNext.value) { e.preventDefault(); void step(1) }
}

// the page under it stays still; the focus comes into the window and goes back to the card after
const win = ref<HTMLElement | null>(null)
let before: Element | null = null
const root = document.documentElement
let letGo: (() => void) | null = null
onMounted(async () => {
  over.open = true
  before = document.activeElement
  const bar = window.innerWidth - root.clientWidth
  letGo = holdPage()
  if (bar > 0) root.style.paddingInlineEnd = `${bar}px`
  window.addEventListener('keydown', keys)
  void load()
  await nextTick()
  win.value?.focus({ preventScroll: true })
})
onBeforeUnmount(() => {
  over.open = false
  letGo?.()
  root.style.paddingInlineEnd = ''
  window.removeEventListener('keydown', keys)
  if (before instanceof HTMLElement && document.contains(before)) before.focus({ preventScroll: true })
})
</script>

<template>
  <div class="ov-mask mepage warm" :data-testid="kind === 'p' ? 'post-overlay' : 'listing-overlay'" :data-id="id" @click.self="close">
    <button v-if="hasPrev" type="button" class="ov-nav prev" :aria-label="t('pz.ov_prev')" :title="t('pz.ov_prev')" data-testid="overlay-prev" @click="step(-1)">‹</button>
    <div ref="win" class="ov-win" :class="{ solo, film }" role="dialog" aria-modal="true" tabindex="-1">
      <ListingBody v-if="kind === 'market'" :id="id" split />
      <PostPanes v-else-if="post" :post="post" :slug="slug" :src="src" @card="card" @gone="close" />
      <div v-else-if="error" class="ov-msg" data-testid="post-error">{{ error }}</div>
      <div v-else class="ov-msg muted">{{ t('loading') }}</div>
    </div>
    <button v-if="hasNext" type="button" class="ov-nav next" :aria-label="t('pz.ov_next')" :title="t('pz.ov_next')" data-testid="overlay-next" @click="step(1)">›</button>
    <button type="button" class="ov-x" :aria-label="t('close')" :title="t('close')" data-testid="overlay-close" @click="close">✕</button>
    <FeedDialogs v-if="kind === 'p'" />
  </div>
</template>

<style scoped>
.ov-mask { position: fixed; inset: 0; z-index: 60; background: rgba(36, 20, 12, .62); display: flex; align-items: center; justify-content: center; gap: 20px; padding: 32px 24px; }
.ov-win { width: min(1040px, calc(100vw - 160px)); height: min(780px, calc(100vh - 64px)); border-radius: 16px; overflow: hidden; background: var(--paper); box-shadow: 0 24px 60px rgba(30, 12, 4, .35); outline: none; display: grid; }
.ov-win.film { width: min(1320px, calc(100vw - 160px)); height: min(780px, calc(100vh - 64px)); }
.ov-win.solo { width: min(640px, calc(100vw - 160px)); }
.ov-msg { display: grid; place-items: center; padding: 40px; color: var(--muted); }
.ov-nav { flex: none; width: 44px; height: 44px; border: 0; border-radius: 50%; background: rgba(255, 250, 242, .92); color: var(--ink); font-size: 28px; line-height: 1; cursor: pointer; display: grid; place-items: center; box-shadow: 0 4px 12px rgba(0, 0, 0, .25); }
.ov-nav:hover { background: #fff; }
.ov-nav.prev { order: -1; }
.ov-x { position: absolute; top: 18px; inset-inline-end: 22px; width: 40px; height: 40px; border: 0; border-radius: 50%; background: rgba(255, 250, 242, .18); color: #fff; font-size: 18px; cursor: pointer; }
.ov-x:hover { background: rgba(255, 250, 242, .3); }
</style>
