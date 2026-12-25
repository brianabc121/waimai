// A chat page's videos (docs/CHAT_VIDEO_DESIGN.md §6): "视频" in its "+"
// opens the phone's videos; the one picked is looked at (ChatVideoPick.vue)
// and goes into the chat's queue (chatSend.ts); those on their way show as
// bubbles (ChatVideoBubble.vue). Opened, the chat finds its videos left half
// sent or that did not go.
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ApiError } from '../api'
import { t } from '../i18n'
import { adopt, full, of, pick, QUEUE_MOST, roomOf, shownChat, type Item, type To } from './chatSend'
import { chatVideoError } from './chatStrings'
import type { Room } from './plan'

export interface ChatVideoPage {
  base: () => string // the chat's address ('' while it is not known)
  title: () => string // who it goes to
  ping: () => (() => unknown) | undefined // "正在发送视频…"
  brand?: () => number | undefined
  reply?: () => string // the message it answers, read as the video is picked
  // answered: that video is sent. The box lets go of the message only now:
  // a video looked at and not sent leaves it there (review d70f746 F10b-12)
  answered?: (reply: string) => void
  blocked: () => boolean
  say: (s: string) => void
  on: () => boolean // this server makes videos at all
}

export function useChatVideos(o: ChatVideoPage) {
  const router = useRouter()
  const input = ref<HTMLInputElement | null>(null)
  const looking = shallowRef<Item | null>(null)
  const going = computed(() => of(o.base()))
  let room: Room | null = null, roomAt = 0
  const to = (): To => ({ base: o.base(), title: o.title(), back: router.currentRoute.value.fullPath, ping: o.ping(), brand: o.brand?.() })
  async function read(): Promise<Room> {
    room = await roomOf(o.base())
    roomAt = Date.now()
    return room
  }
  // off: the platform takes no videos now, or none for this kind of chat
  const shut = (r: Room) => !r.on || !!r.off

  watch(() => [o.base(), o.on()] as const, async ([b, on], was) => {
    shownChat.base = b
    if (b !== was?.[0]) room = null
    if (!b || !on) return
    const r = await read().catch(() => null)
    if (r && b === o.base()) adopt(to(), r)
  }, { immediate: true })
  onBeforeUnmount(() => { if (shownChat.base === o.base()) shownChat.base = '' })

  // ask opens the phone's videos at once: the picker needs the press itself
  function ask() {
    if (o.blocked()) return
    if (full()) return o.say(t('cv.full', { n: QUEUE_MOST }))
    if (room && Date.now() - roomAt < 60000 && shut(room)) return o.say(t('cv.off'))
    input.value?.click()
  }
  async function picked(e: Event) {
    const el = e.target as HTMLInputElement, f = el.files?.[0]
    el.value = ''
    if (!f || o.blocked() || !o.base()) return
    let r: Room
    try { r = await read() } catch (err) { return o.say(err instanceof ApiError ? chatVideoError(err.code, err.details) : t('vdo.e.OTHER')) }
    if (shut(r)) return o.say(t('cv.off'))
    if ((r.hour_left ?? 1) <= 0) return o.say(t('cv.e.CHAT_TOO_FAST'))
    looking.value = pick(to(), f, r, o.reply?.() ?? '')
  }
  const sent = () => { const r = looking.value?.reply; if (r) o.answered?.(r) }
  return { input, ask, picked, looking, going, sent }
}
