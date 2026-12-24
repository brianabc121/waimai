<script setup lang="ts">
// "试压" (docs/PLAZA_VIDEO_DESIGN.md §16): how fast this very phone or
// computer makes a post's video, with a file of one's own. Nothing is sent
// anywhere; the result is a text to copy and pass on.
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { extend, t } from '../i18n'
import { session } from '../session'
import { openDesk, type Desk } from '../video/desk'
import { bytesText, clock, makeOf, type Info, type Room } from '../video/plan'
import { roomOf } from '../video/send'
import { timeText } from '../video/strings'

extend({
  'vt.title': ['试一下这台设备处理视频有多快', 'Try how fast this device makes a video'],
  'vt.sub': ['选一个手机拍的视频，最好 1 分钟以上。只在这台设备上算，不上传，也不发布。', 'Pick a video you filmed, best longer than a minute. It is worked on here only: nothing is sent or posted.'],
  'vt.pick': ['选一个视频', 'Pick a video'],
  'vt.busy': ['正在试，已经处理 {n} 秒…', 'Trying, {n} seconds made…'],
  'vt.copy': ['复制结果', 'Copy the result'], 'vt.copied': ['已复制', 'Copied'],
  'vt.good': ['这台设备可以：30 分钟的视频大约要处理 {time}。', 'This device can do it: half an hour of video takes about {time}.'],
  'vt.bad': ['这台设备处理不了这个视频，发的时候会改传原片。', 'This device cannot make this video: the file itself is sent instead.'],
  'vt.none': ['这个浏览器不支持在本机处理视频，发的时候会改传原片。用最新的 Chrome、Edge 或 Safari 试试。', 'This browser cannot make videos: the file itself is sent instead. Try the latest Chrome, Edge or Safari.'],
  'vt.unread': ['读不出这个视频，换一个试试。', 'This video cannot be read. Try another one.'],
  'vt.result': ['结果', 'The result'],
})

const room = ref<Pick<Room, 'side' | 'fps' | 'kbps'>>({ side: 720, fps: 30, kbps: 2000 })
onMounted(async () => { room.value = await roomOf(`/merchant/branches/${session.branchId}`).catch(() => room.value) })
const input = ref<HTMLInputElement | null>(null)
const busy = ref(false), made = ref(0), lines = ref<string[]>([]), verdict = ref(''), ok = ref(false), copied = ref(false)
let desk: Desk | null = null
onBeforeUnmount(() => desk?.end())

const nav = navigator as Navigator & { deviceMemory?: number; wakeLock?: unknown; connection?: { type?: string; effectiveType?: string } }
const about = () => [
  nav.userAgent,
  `cores ${nav.hardwareConcurrency ?? '?'} · memory ${nav.deviceMemory ?? '?'} GB · screen ${screen.width}×${screen.height}@${devicePixelRatio} · net ${nav.connection?.type ?? '?'}/${nav.connection?.effectiveType ?? '?'}`,
  `VideoEncoder ${typeof VideoEncoder !== 'undefined'} · VideoDecoder ${typeof VideoDecoder !== 'undefined'} · OffscreenCanvas ${typeof OffscreenCanvas !== 'undefined'} · OPFS ${!!nav.storage?.getDirectory} · wakeLock ${!!nav.wakeLock}`,
]
async function go(e: Event) {
  const el = e.target as HTMLInputElement, file = el.files?.[0]
  el.value = ''
  if (!file) return
  busy.value = true; made.value = 0; verdict.value = ''; copied.value = false; ok.value = false
  const out = lines.value = about()
  desk?.end()
  const d = desk = openDesk()
  try {
    const t0 = performance.now(), i: Info = await d.ask('open', { file })
    out.push(`file ${bytesText(file.size)} · ${clock(i.secs)} · ${i.w}×${i.h} rot ${i.rot} · ${i.fps} fps · ${i.codec || '?'} ${i.audio || '-'} · hdr ${i.hdr} · can ${i.can} · read in ${Math.round(performance.now() - t0)} ms`)
    if (!i.secs) { verdict.value = t('vt.unread'); return }
    const m = makeOf(i, room.value)
    out.push(`to ${m.w}×${m.h} ${Math.round(m.fps * 100) / 100} fps ${m.kbps} kbps`)
    const r = await d.ask('try', { ...m, at: Math.max(0, i.secs / 2 - 1.5), secs: Math.min(3, i.secs) })
    out.push(`try ok ${r.ok} · ${r.x.toFixed(2)}x · ${r.frames} frames in ${Math.round(r.ms)} ms${r.why ? ' · ' + r.why : ''}`)
    if (!r.ok) { verdict.value = t(typeof VideoEncoder === 'undefined' ? 'vt.none' : 'vt.bad'); return }
    // two pieces, one after the other: a phone that gets warm is slower the second time
    let x = 0
    for (let n = 0; n < 2; n++) {
      const start = n * 60, end = Math.min(i.secs, start + 60)
      if (end - start < (n ? 20 : 0.5)) break
      const s = await d.ask('seg', { ...m, start, end }, at => { made.value = Math.round(start + at) })
      x = s.secs / (s.ms / 1000)
      out.push(`piece ${n + 1}: ${clock(s.secs)} in ${(s.ms / 1000).toFixed(1)} s · ${x.toFixed(2)}x · ${Math.round(s.frames / (s.ms / 1000))} fps · ${bytesText(s.size)}`)
    }
    ok.value = true
    verdict.value = t('vt.good', { time: timeText(1800 / (x || r.x)) })
  } catch (err) {
    out.push('error ' + String((err as Error)?.message ?? err)); verdict.value = t('vt.bad')
  } finally { busy.value = false; d.end() }
}
const text = computed(() => [verdict.value, ...lines.value].join('\n'))
async function copy() { try { await navigator.clipboard.writeText(text.value); copied.value = true } catch { /* it can be selected by hand */ } }
</script>

<template>
  <div class="ox warm"><div class="page ox-page" data-testid="video-test">
    <div class="ox-head"><div><h1>{{ t('vt.title') }}</h1><p class="ox-sub">{{ t('vt.sub') }}</p></div></div>
    <section class="ox-panel vtp">
      <button type="button" class="btn primary" :disabled="busy" data-testid="vt-pick" @click="input?.click()">{{ t('vt.pick') }}</button>
      <input ref="input" type="file" accept="video/*,.mov,.mkv,.m4v" hidden data-testid="vt-input" @change="go" />
      <p v-if="busy" class="muted" data-testid="vt-busy">{{ t('vt.busy', { n: made }) }}</p>
      <template v-if="verdict">
        <div class="banner" :class="ok ? 'ok' : 'warn'" data-testid="vt-verdict" :data-ok="ok ? '1' : '0'">{{ verdict }}</div>
        <b>{{ t('vt.result') }}</b>
        <pre data-testid="vt-lines">{{ lines.join('\n') }}</pre>
        <button type="button" class="btn small" data-testid="vt-copy" @click="copy">{{ copied ? t('vt.copied') : t('vt.copy') }}</button>
      </template>
    </section>
  </div></div>
</template>

<style scoped>
.vtp { display: grid; gap: 12px; padding: 16px; justify-items: start; }
.vtp p { margin: 0; }
pre { margin: 0; width: 100%; box-sizing: border-box; white-space: pre-wrap; overflow-wrap: anywhere; background: #faf3e8; border: 1px solid var(--line); border-radius: 8px; padding: 10px 12px; font-size: 12.5px; line-height: 1.6; user-select: text; }
</style>
