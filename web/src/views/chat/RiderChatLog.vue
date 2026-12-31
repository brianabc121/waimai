<script setup lang="ts">
// A rider conversation as someone outside it reads it: the store's
// "rider chats" page and the platform's. Nothing here writes.
import { nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { clock } from '../../chat'
import { t } from '../../i18n'
import { riderLine, type RiderMsg } from '../../riderChat'
import { deskCallLine } from '../../riderChatDesk'
import { locTitle } from '../../locations'
import { seedStickers, type StickerSide, type StickerView } from '../../stickers'
import LocationCard from './LocationCard.vue'
import LocationView from './LocationView.vue'
import StickerMsg from './StickerMsg.vue'
import LinkText from '../im/LinkText.vue'
import './chatpane.css'

// side is who reads (the store or the platform); stickers come with the messages
// readText: the platform's line under each message, when the other side read it (docs/READ_RECEIPT_DESIGN.md §10)
const props = defineProps<{ messages: RiderMsg[]; customer: string; rider: string; side: StickerSide; stickers?: Record<string, StickerView>; readText?: (m: RiderMsg) => string }>()
watch(() => props.stickers, vs => seedStickers(props.side, Object.values(vs ?? {})), { immediate: true })
const box = ref<HTMLElement | null>(null)
const gone = ref(new Set<number>())
const playing = ref(0)
const viewing = ref<RiderMsg | null>(null)
const whoAt = (m: RiderMsg) => t(m.sender === 'rider' ? 'lc.rider_at' : 'lc.customer_at')
let audio: HTMLAudioElement | null = null

function who(m: RiderMsg): string {
  if (m.sender === 'rider') return t('rcd.who_rider', { name: m.rider_name || props.rider })
  return t('rcd.who_customer', { name: props.customer })
}
function play(m: RiderMsg) {
  audio?.pause()
  if (playing.value === m.id) { playing.value = 0; return }
  audio = new Audio(m.url)
  playing.value = m.id
  audio.onended = () => { playing.value = 0 }
  audio.onerror = () => { gone.value.add(m.id); playing.value = 0 }
  void audio.play().catch(() => { playing.value = 0 })
}
// the voice stops with the log, and with another order's log (review 5b80f72 F10a-15)
function hush() { audio?.pause(); audio = null; playing.value = 0 }
onBeforeUnmount(hush)
watch(() => props.messages, l => { if (playing.value && !l.some(m => m.id === playing.value)) hush() })
function toBottom() { const el = box.value; if (el) el.scrollTop = el.scrollHeight }
let lastLen = 0
watch(() => props.messages.length, n => {
  const el = box.value
  const atEnd = !el || lastLen === 0 || el.scrollHeight - el.scrollTop - el.clientHeight < 80
  lastLen = n
  if (atEnd) void nextTick(toBottom)
}, { immediate: true })
</script>

<template>
  <div ref="box" class="cp-list rcl" data-testid="rcd-log">
    <div v-if="!messages.length" class="cp-note">{{ t('rc.none_yet') }}</div>
    <template v-for="m in messages" :key="m.id">
      <div v-if="m.kind === 'event'" class="ch-tip" data-testid="rcd-event">{{ t('rc.ev.' + m.body) }} · {{ clock(m.sent_at) }}</div>
      <div v-else class="cp-msg rcl-msg" :class="{ me: m.sender === 'rider' }" data-testid="rcd-msg" :data-sender="m.sender" :data-kind="m.kind">
        <small class="rcl-who">{{ who(m) }} · {{ clock(m.sent_at) }}<i v-if="m.recalled" class="rcl-rtag" data-testid="rcd-recalled">{{ t('ix.recalled_tag') }}</i></small>
        <div v-if="m.kind === 'sticker'" class="cp-stk" data-testid="rcd-sticker"><StickerMsg :id="Number(m.body)" :side="side" :mine="m.sender === 'rider'" /></div>
        <div v-else class="cp-bub">
          <a v-if="m.kind === 'image'" class="cp-img" :href="m.url" target="_blank" rel="noopener"><img v-small.asis :src="m.url" :alt="t('ch.kind_image')" @load="toBottom" /></a>
          <span v-else-if="(m.kind === 'voice' || m.kind === 'video') && (gone.has(m.id) || !m.url)" class="rc-gone">{{ riderLine(m.kind, m.body) }} {{ t('rc.gone') }}</span>
          <button v-else-if="m.kind === 'voice'" type="button" class="rc-voice" :class="{ on: playing === m.id }" :aria-label="t(playing === m.id ? 'rc.stop' : 'rc.play')" data-testid="rcd-voice" @click="play(m)">
            <svg viewBox="0 0 24 24" width="18" height="18" fill="currentColor"><path v-if="playing === m.id" d="M7 6h4v12H7zM13 6h4v12h-4z" /><path v-else d="M8 5.500v13l10.500-6.500z" /></svg>
            <span>{{ m.sec }}″</span></button>
          <video v-else-if="m.kind === 'video'" class="rc-video" :src="m.url" :poster="m.poster_url" controls playsinline preload="none" @error="gone.add(m.id)"></video>
          <span v-else-if="m.kind === 'call'" data-testid="rcd-call" :data-result="m.body">{{ deskCallLine(m) }}</span>
          <LocationCard v-else-if="m.kind === 'location'" :loc="m.loc" :who="whoAt(m)" :when="clock(m.sent_at)" @open="viewing = m" />
          <span v-else-if="m.recalled && !m.body" class="muted">{{ t('ix.recalled_tag') }}</span>
          <template v-else>
            <span v-if="m.reply" class="rcl-quote">{{ m.reply.recalled ? t('ix.quote_gone') : riderLine(m.reply.kind, m.reply.text ?? '') }}</span>
            <LinkText v-if="side.kind === 'platform' && m.kind === 'text'" :text="m.body" orders />
            <span v-else>{{ riderLine(m.kind, m.body) }}</span>
            <small v-if="m.tr" class="rc-tr" data-testid="rcd-tr"><i>{{ t('rc.tr') }}</i>{{ m.tr }}</small>
          </template>
        </div>
        <small v-if="readText && (m.sender === 'customer' || m.sender === 'rider')" class="rcl-read" :class="{ no: !m.read }" data-testid="rcd-read" :data-read="m.read ? 1 : null">{{ readText(m) }}</small>
      </div>
    </template>
    <LocationView v-if="viewing?.loc" :loc="viewing.loc" :title="locTitle(viewing.loc, whoAt(viewing))" :when="t('lc.at', { t: clock(viewing.sent_at) })"
      mode="driving" @close="viewing = null" />
  </div>
</template>

<style>
.rcl-msg { flex-direction: column; align-items: flex-start; gap: 3px; }
.rcl-msg.me { align-items: flex-end; }
.rcl-who { font-size: 12px; color: var(--muted); padding: 0 4px; }
.rcl-read { font-size: 11.5px; color: #a0782a; padding: 0 4px; }
.rcl-read.no { color: #98a2b3; }
.rcl-rtag { font-style: normal; margin-inline-start: 6px; padding: 0 5px; border-radius: 4px; background: #f2ebe0; color: #8a5a00; }
.rcl-quote { display: block; font-size: 12.5px; opacity: .8; border-inline-start: 3px solid #d9b25f; padding-inline-start: 6px; margin-bottom: 4px; }
.rcl .rc-voice { display: flex; align-items: center; gap: 6px; border: 0; background: none; color: inherit; font: inherit; padding: 2px 0; cursor: pointer; min-width: 76px; }
.rcl .rc-video { display: block; max-width: min(240px, 62vw); max-height: 320px; border-radius: 10px; background: #000; }
.rcl .rc-gone { opacity: .7; font-size: 13px; }
.rcl .rc-tr { display: block; margin-top: 6px; padding-top: 6px; border-top: 1px solid rgba(0,0,0,.08); font-size: 14px; color: var(--muted); }
.rcl .rc-tr i { font-style: normal; font-size: 11px; border: 1px solid currentColor; border-radius: 4px; padding: 0 3px; margin-inline-end: 5px; opacity: .8; }
</style>
