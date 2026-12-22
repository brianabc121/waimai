<script setup lang="ts">
// 分享群二维码 (brian 2026-12-20): a group's QR card the store opens on the
// group desk and a member in the group's info. The card is one picture drawn
// here (poster.ts): saved, sent through the phone's own share sheet, or held
// down on a phone (save, or WeChat's 识别图中二维码). Scanning it opens
// /g/<code>, the group's page, where one button joins. Nothing is sent to the
// server until someone joins.
import { computed, onMounted, ref, watch } from 'vue'
import { t } from '../../i18n'
import { groupLink } from '../../groups'
import { drawShareCard } from './poster'

// a code to share; group and line, when given, stand on its card instead of the group's (the brand's code may lead to another group)
export interface ShareCode { code: string; label: string; hint: string; group?: string; line?: string }
const props = defineProps<{
  brand: string; logo?: string; group: string; line: string; gift?: string
  // the codes to choose from: the group's own first; the store may also have the brand's
  codes: ShareCode[]
  // where joins by this card come from: share for a member's card, none for the store's (qr)
  from?: string
  // the code chosen first
  start?: number
}>()
const emit = defineEmits<{ close: [] }>()

const pick = ref(props.start ?? 0)
const cur = computed(() => props.codes[Math.min(pick.value, props.codes.length - 1)])
const link = computed(() => cur.value ? groupLink(cur.value.code, props.from ?? '') : '')
const img = ref(''), imgFor = ref(''), error = ref(''), note = ref('')
// the picture of the code chosen now: a slower drawing of another code never
// lands, and while one is drawn there is none to save or send. The picture
// before it was only hidden: 保存 and 分享, pressed while the next code's
// card was still drawn, gave the other code's QR under this code's file
// name and link (review 21f1e0c F10b-3)
const ready = computed(() => !!img.value && !!cur.value && imgFor.value === cur.value.code)
let seq = 0
async function draw() {
  const c = cur.value
  if (!c) return
  const n = ++seq
  error.value = ''; imgFor.value = ''
  try {
    const url = await drawShareCard({ brand: props.brand, logo: props.logo, group: c.group ?? props.group, line: c.line ?? props.line, gift: props.gift ?? '', link: link.value, code: c.code })
    if (n !== seq) return
    img.value = url; imgFor.value = c.code
  } catch { if (n === seq) { img.value = ''; error.value = t('gsh.failed') } }
}
onMounted(draw)
watch(() => [cur.value?.code, cur.value?.group, cur.value?.line, props.gift, props.group, props.line], () => { note.value = ''; void draw() })

const fileName = computed(() => `group-${cur.value?.code ?? ''}.png`)
function save() {
  if (!ready.value) return
  const a = document.createElement('a')
  a.href = img.value; a.download = fileName.value; a.click()
  note.value = t('gsh.saved')
}
const canShare = typeof navigator !== 'undefined' && typeof navigator.share === 'function'
async function share() {
  const words = t('gsh.share_text', { group: cur.value?.group ?? props.group })
  try {
    const blob = ready.value ? await (await fetch(img.value)).blob() : null
    const f = blob ? new File([blob], fileName.value, { type: 'image/png' }) : null
    // the picture with the link in its words; without a picture the link as the link
    if (f && navigator.canShare?.({ files: [f] })) await navigator.share({ files: [f], text: `${words} ${link.value}` })
    else await navigator.share({ text: words, url: link.value })
  } catch (e) {
    // closed without sending: nothing to say; anything else: the link to copy
    if ((e as DOMException)?.name !== 'AbortError') await copy()
  }
}
async function copy() {
  try { await navigator.clipboard.writeText(link.value); note.value = t('gsh.copied') } catch { note.value = link.value }
}
</script>

<template>
  <div class="sheet-mask gsh-mask" @click.self="emit('close')">
    <div class="sheet gsh" role="dialog" aria-modal="true" :aria-label="t('gsh.title')" data-testid="gsh">
      <div class="sheet-head row between"><b>{{ t('gsh.title') }}</b>
        <button type="button" class="btn link" data-testid="gsh-close" @click="emit('close')">{{ t('close') }}</button></div>
      <div class="gsh-body">
        <div v-if="codes.length > 1" class="gsh-seg" role="tablist">
          <button v-for="(c, i) in codes" :key="c.code" type="button" role="tab" :aria-selected="pick === i" :class="{ on: pick === i }"
            :data-testid="`gsh-pick-${i}`" @click="pick = i">{{ c.label }}</button>
        </div>
        <p v-if="cur?.hint" class="gsh-hint">{{ cur.hint }}</p>
        <div class="gsh-pic">
          <img v-if="ready" :src="img" :alt="t('gsh.alt', { group })" data-testid="gsh-img" :data-code="imgFor" :data-link="link" :data-gift="gift || undefined" />
          <span v-else-if="error" class="bad small">{{ error }}</span>
          <span v-else class="muted small">{{ t('gsh.drawing') }}</span>
        </div>
        <p class="gsh-tip">{{ t('gsh.tip') }}</p>
        <div class="gsh-acts">
          <button type="button" class="btn primary" :disabled="!ready" data-testid="gsh-save" @click="save">{{ t('gsh.save') }}</button>
          <button v-if="canShare" type="button" class="btn" :disabled="!ready" data-testid="gsh-share" @click="share">{{ t('gsh.share') }}</button>
          <button type="button" class="btn" data-testid="gsh-copy" @click="copy">{{ t('gsh.copy') }}</button>
        </div>
        <div class="gsh-link" data-testid="gsh-link" dir="ltr">{{ link }}</div>
        <div v-if="note" class="gsh-note" role="status" data-testid="gsh-note">{{ note }}</div>
        <!-- what the page adds under the card works with the code on it -->
        <slot :code="cur?.code ?? ''" />
      </div>
    </div>
  </div>
</template>

<style>
.gsh-mask { z-index: 80; }
.gsh { max-width: 440px; }
.gsh .sheet-head b { font-size: 16px; }
/* a column that scrolls: nothing in it is squeezed (a picture sized by % would be) */
.gsh-body { padding: 12px 16px calc(16px + env(safe-area-inset-bottom)); display: flex; flex-direction: column; gap: 10px; overflow-y: auto; }
.gsh-body > * { flex: none; }
.gsh-seg { display: flex; background: #f3ece2; border-radius: 10px; padding: 3px; gap: 3px; }
.gsh-seg button { flex: 1; border: 0; background: transparent; border-radius: 8px; padding: 7px 8px; font: inherit; font-size: 13.5px; color: var(--muted, #7a6a5c); cursor: pointer; }
.gsh-seg button.on { background: #fff; color: var(--ink, #3b1d14); font-weight: 600; box-shadow: 0 1px 3px rgba(60, 30, 10, .12); }
.gsh-hint { margin: 0; font-size: 12.5px; color: var(--muted, #7a6a5c); }
.gsh-pic { display: grid; place-items: center; min-height: 240px; background: #f6efe4; border-radius: 14px; padding: 12px; }
/* the whole card and the buttons in sight on a phone */
.gsh-pic img { display: block; width: auto; height: auto; max-width: min(100%, 300px); max-height: 44vh; border-radius: 10px; box-shadow: 0 4px 16px rgba(90, 40, 15, .14); }
.gsh-tip { margin: 0; font-size: 12.5px; color: var(--muted, #7a6a5c); text-align: center; }
.gsh-acts { display: flex; gap: 8px; }
.gsh-acts .btn { flex: 1; }
.gsh-link { font-size: 12px; color: var(--muted, #7a6a5c); text-align: center; word-break: break-all; user-select: all; }
.gsh-note { font-size: 13px; text-align: center; color: #1d7a3e; }
</style>
