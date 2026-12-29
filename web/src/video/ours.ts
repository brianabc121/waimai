// A post that is written while its video is on its way, as both writing
// pages keep it: the store's (views/feed/PostCompose.vue) and a customer's
// (views/plaza/PlazaCompose.vue). The video is sent while the rest is
// written, and goes on when the page is left; what was written is kept on
// this device until it is posted (docs/PLAZA_VIDEO_DESIGN.md §6).
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { t } from '../i18n'
import { secsOf, type Room } from './plan'
import { adopt, clear, job, onItsWay, pick, roomOf } from './send'
import { videoWhy } from './strings'

export interface OwnVideo<D> {
  base: string // /merchant/branches/7 or /customer
  draft: string // where what was written is kept
  editing: boolean // a post there already
  waits?: () => boolean // …which is not out yet: its video may be on its way still
  had?: () => number // the video the post has: another takes its place, sent or not
  plaza?: () => number // the city a customer writes in
  // taken: there are pictures in it already; alone: it passes something on (a
  // story, a group order). Neither takes up a video left from before, nor the
  // words that were with it (review d70f746 F12-8, F12-9)
  taken?: () => boolean
  alone?: boolean
  // only: takes up a video left from before only if its own draft names it,
  // never one of another form's (a post of the feed; review bea0966 F26a-5)
  only?: boolean
  words: () => D
  put: (d: D) => void
  say: (error: string) => void
}

export function useOwnVideo<D>(o: OwnVideo<D>) {
  const room = ref<Room | null>(null)
  const own = ref(false) // the video on its way is this post's
  const input = ref<HTMLInputElement | null>(null)
  const forget = () => { try { localStorage.removeItem(o.draft) } catch { /* not allowed */ } }
  const read = () => roomOf(o.base, o.plaza?.())
  // the city changed: its country may take videos, or not
  if (o.plaza) watch(o.plaza, async () => { room.value = await read().catch(() => room.value) })

  // begin finds one written and not posted: on its way still, or half sent
  // before the browser was closed
  const left = () => { try { return JSON.parse(localStorage.getItem(o.draft) ?? 'null') as { words?: D; video?: number } | null } catch { return null } }
  async function begin() {
    room.value = await read().catch(() => null)
    if (o.editing || o.alone || !room.value || o.taken?.()) return
    if (o.only) {
      const d = left()
      if (!d || (d.video ?? 0) !== (job.step ? job.id : room.value.open?.id)) return
    }
    const open = room.value.open
    if (job.step && job.base === o.base && !job.used) own.value = true
    // not while another post's (or another person's) is on its way here: that
    // one was taken for this post's (review d70f746 F22-11)
    else if (open && !open.post && !job.step) { void adopt(o.base, room.value, o.plaza?.()); own.value = job.id === open.id }
    if (!own.value) return
    try {
      const d = JSON.parse(localStorage.getItem(o.draft) ?? 'null')
      if (d?.words && !(d.video && job.id && d.video !== job.id)) o.put(d.words)
    } catch { /* nothing kept */ }
  }
  function store() {
    if (o.editing || !own.value || !job.step) return
    try { localStorage.setItem(o.draft, JSON.stringify({ words: o.words(), video: job.id })) } catch { /* no room */ }
  }
  watch([o.words, () => job.id], store, { deep: true })

  const shut = (r: Room) => r.off ? t('vdo.off') : r.why ? videoWhy(r.why, r.until) : ''
  // ask opens the phone's videos at once: the picker needs the press itself,
  // and after a question to the server it stayed shut (review d70f746 F22-12)
  function ask() {
    o.say('')
    if (onItsWay() && !own.value && !(job.used && job.id === o.had?.())) return o.say(t('vdo.other', { p: Math.floor(job.sent * 100 / (secsOf(job.cut) || 1)) }))
    const no = room.value && shut(room.value)
    if (no) return o.say(no)
    input.value?.click()
  }
  // picked answers whether there was a file, and it may be sent
  let away = false
  async function picked(e: Event): Promise<boolean> {
    const el = e.target as HTMLInputElement, file = el.files?.[0]
    el.value = ''
    if (!file) return false
    // what is left of the day may have changed since
    const r = await read().catch(() => room.value)
    if (away) return false
    if (!r) { o.say(t('vdo.e.OTHER')); return false }
    room.value = r
    const no = shut(r)
    if (no) { o.say(no); return false }
    own.value = true
    o.say('')
    void pick(o.base, file, r, o.plaza?.())
    return true
  }
  const dropped = () => { own.value = false; forget() }
  // a post that is out changes to a video once that one is ready, not before
  const ok = computed(() => !own.value || !(job.cover?.mine && job.cover.saving) && (job.plain ? true : job.id > 0 && ['run', 'sent', 'ready'].includes(job.step)
    && (!o.editing || !!o.waits?.() || (job.step === 'ready' && !job.way?.held))))
  const later = computed(() => own.value && !job.plain && job.step !== 'ready')
  // the post is with the server: its video goes out with it, or after it
  function posted() {
    if (!own.value) return
    forget()
    job.used = true
    if (job.step === 'ready') clear()
  }
  onMounted(begin)
  onBeforeUnmount(() => { away = true; if (own.value && !job.used && ['failed', 'cut', 'ask', 'busy', 'look', 'try'].includes(job.step) && !job.id) { clear(); forget() } })
  return { room, own, input, ask, picked, dropped, ok, later, posted }
}
