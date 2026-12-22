<script setup lang="ts">
// The messages in a window over the page on a computer (imPop.ts, brian
// 2026-12-16): the top bar's message button opens it under the button, with
// the inbox on the left and the conversation on the right as on the messages
// page, which is what the window holds in its frame. "全屏" opens the
// messages page at the conversation open in the window in a new tab. The
// window goes away with ✕, Esc, a click on the page, another page or a
// screen too narrow for it, and stays as it was (hidden) for next time; put
// away, nothing in it is marked read.
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { extend, t } from '../../i18n'
import { POP_HEARD, POP_NAME, POP_TYPE, closeMessages, imPop, place, popAt, type PopNote } from '../../imPop'
import { countText, inboxCount, siteUnread } from '../../inboxBadge'
import { startCall } from '../../riderCall'
import { ownSite } from '../../site'
import { me } from '../me/me'

extend({
  'ixp.full': ['全屏', 'Full screen'],
  'ixp.full_t': ['在新标签页全屏打开消息', 'Open the messages full screen in a new tab'],
})

const route = useRoute(), router = useRouter()
const box = ref<HTMLElement | null>(null), frame = ref<HTMLIFrameElement | null>(null)
const loaded = ref(false)
const at = computed(() => ({ '--ixp-top': popAt.top + 'px', [popAt.rtl ? 'left' : 'right']: popAt.edge + 'px' }))

// 全屏: the messages page in a new tab, at the conversation open here
function full() {
  let to = '/messages'
  try {
    const l = frame.value?.contentWindow?.location
    if (l && l.origin === location.origin && l.pathname.startsWith('/')) to = l.pathname + l.search + l.hash
  } catch { /* not loaded yet: the inbox */ }
  window.open(to, '_blank', 'noopener')
  closeMessages()
}

// the page in the frame is told when the window shows and when it is put
// away, which it takes as its tab coming into sight and going out of it
function tellFrame() {
  try { frame.value?.contentWindow?.postMessage({ type: POP_TYPE, shown: imPop.open }, location.origin) } catch { /* not loaded */ }
}
watch(() => imPop.open, tellFrame)
function onLoad() { loaded.value = true; tellFrame() }

// what the page in the frame asks of this one
function onNote(e: MessageEvent) {
  if (e.origin !== location.origin || !frame.value || e.source !== frame.value.contentWindow) return
  const d = e.data as ({ type?: string } & PopNote) | null
  if (!d || d.type !== POP_TYPE) return
  if (d.esc === true && imPop.open) closeMessages()
  if (typeof d.go === 'string' && d.go.startsWith('/') && !d.go.startsWith('//')) {
    closeMessages()
    void router.push(d.go)
  }
  const c = d.call
  if (c && (c.side === 'customer' || c.side === 'rider') && typeof c.base === 'string' && c.base.startsWith('/')) {
    const port = e.ports[0]
    port?.postMessage(POP_HEARD) // heard: the answer may take as long as the person takes
    void startCall(c.side, c.base).then(n => port?.postMessage(n), () => port?.postMessage(''))
  }
  const u = d.unread
  if (u && typeof u.total === 'number') {
    if (ownSite()) siteUnread.value = u.total
    else if (me.profile) {
      me.profile.inbox_unread = u.total
      if (typeof u.notices === 'number') { me.profile.unread = u.notices; me.profile.chat_unread = Math.max(0, u.total - u.notices) }
    }
  }
}

// a click on the page outside the window (not on the button, which closes it itself)
function onDown(e: PointerEvent) {
  if (!imPop.open) return
  const el = e.target instanceof Element ? e.target : null
  if (!el || box.value?.contains(el) || el.closest('[data-im-pop-btn]')) return
  closeMessages()
}
function onKey(e: KeyboardEvent) { if (imPop.open && e.key === 'Escape' && !e.defaultPrevented) closeMessages() }
const mq = typeof window.matchMedia === 'function' ? window.matchMedia('(min-width: 1024px)') : null
function onResize() { if (mq && !mq.matches) closeMessages(); else place() }
onMounted(() => {
  window.addEventListener('message', onNote)
  document.addEventListener('pointerdown', onDown, true)
  window.addEventListener('keydown', onKey)
  window.addEventListener('resize', onResize)
})
onBeforeUnmount(() => {
  window.removeEventListener('message', onNote)
  document.removeEventListener('pointerdown', onDown, true)
  window.removeEventListener('keydown', onKey)
  window.removeEventListener('resize', onResize)
})
watch(() => route.fullPath, () => closeMessages())
// someone else signed in: their messages start afresh
watch(() => me.profile?.id, (id, was) => { if (was && id !== was) { imPop.open = false; imPop.ever = false } })
</script>

<template>
  <Transition name="ixp" appear>
    <section v-show="imPop.open" ref="box" class="ixp warm" :style="at" role="dialog" :aria-label="t('ix.title')" data-testid="im-pop">
      <header class="ixp-head">
        <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 4.500c4.7 0 8.5 3.1 8.5 7s-3.8 7-8.5 7c-1 0-2-.150-2.9-.400L5 20l.9-3.300C4.400 15.400 3.500 13.600 3.500 11.500c0-3.900 3.800-7 8.500-7z" /><path d="M8.5 11.500h.01M12 11.500h.01M15.5 11.500h.01" /></svg>
        <b>{{ t('ix.title') }}</b>
        <i v-if="inboxCount" class="ixp-n" data-testid="im-pop-count">{{ countText(inboxCount) }}</i>
        <span class="ixp-grow"></span>
        <button type="button" class="ixp-btn" :title="t('ixp.full_t')" data-testid="im-pop-full" @click="full">
          <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M14 4h6v6M20 4l-7 7M10 20H4v-6M4 20l7-7" /></svg>
          <span>{{ t('ixp.full') }}</span>
        </button>
        <button type="button" class="ixp-btn x" :aria-label="t('close')" :title="t('close')" data-testid="im-pop-close" @click="closeMessages">
          <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" aria-hidden="true"><path d="M6 6l12 12M18 6 6 18" /></svg>
        </button>
      </header>
      <div class="ixp-body">
        <iframe ref="frame" :name="POP_NAME" src="/messages" :title="t('ix.title')" data-testid="im-pop-frame" @load="onLoad"></iframe>
        <div v-if="!loaded" class="ixp-wait">{{ t('loading') }}</div>
      </div>
    </section>
  </Transition>
</template>

<style scoped>
.ixp { position: fixed; z-index: 80; top: var(--ixp-top); width: min(920px, calc(100vw - 32px)); height: min(680px, calc(100dvh - var(--ixp-top) - 16px)); min-height: 360px;
  display: flex; flex-direction: column; border-radius: 14px; overflow: hidden; border: 1px solid rgba(143, 37, 27, .28);
  box-shadow: 0 24px 64px rgba(59, 31, 20, .3), 0 4px 14px rgba(59, 31, 20, .14); transform-origin: top right; }
[dir="rtl"] .ixp { transform-origin: top left; }
.ixp-head { flex: none; height: 46px; display: flex; align-items: center; gap: 8px; padding-inline: 16px 8px; background: var(--red-bg); color: #fff; }
.ixp-head > svg { flex: none; color: var(--gold); }
.ixp-head b { font-size: 15px; font-weight: 600; letter-spacing: .5px; color: #fff3da; white-space: nowrap; }
.ixp-n { min-width: 18px; height: 18px; padding: 0 5px; border-radius: 9px; background: var(--gold); color: var(--red); font-style: normal; font-size: 11px; font-weight: 700; display: grid; place-items: center; }
.ixp-grow { flex: 1 0 0; }
.ixp-btn { flex: none; height: 30px; display: inline-flex; align-items: center; gap: 5px; padding: 0 11px; border: 0; border-radius: 8px; background: rgba(255, 255, 255, .16);
  color: #fff; font-size: 13px; cursor: pointer; white-space: nowrap; }
.ixp-btn:hover { background: rgba(255, 255, 255, .26); }
.ixp-btn:focus-visible { outline: 2px solid var(--gold); outline-offset: 1px; }
.ixp-btn.x { width: 30px; padding: 0; justify-content: center; }
.ixp-body { position: relative; flex: 1; min-height: 0; background: var(--bg); }
.ixp-body iframe { display: block; width: 100%; height: 100%; border: 0; background: var(--bg); }
.ixp-wait { position: absolute; inset: 0; display: grid; place-items: center; color: var(--muted); font-size: 13px; background: var(--bg); }
.ixp-enter-active, .ixp-leave-active { transition: opacity .16s ease, transform .16s ease; }
.ixp-enter-from, .ixp-leave-to { opacity: 0; transform: translateY(-6px) scale(.985); }
@media (prefers-reduced-motion: reduce) { .ixp-enter-active, .ixp-leave-active { transition: none; } }
</style>
