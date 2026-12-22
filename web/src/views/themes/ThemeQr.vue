<script setup lang="ts">
// A preview link as a QR code, to look at a look on a phone for an hour
// (docs/STORE_THEME_DESIGN.md §7.2): only who has the link sees it.
import QRCode from 'qrcode'
import { ref, watchEffect } from 'vue'
import { t, whenText } from '../../i18n'
import type { ThemePreview } from '../../types'
import { previewPath } from './frame'

const props = defineProps<{ preview: ThemePreview }>()
defineEmits<{ close: [] }>()
const url = ref('')
const img = ref('')
// the code could not be drawn: said, the link below still works
const failed = ref(false)
watchEffect(async () => {
  const u = location.origin + previewPath(props.preview)
  url.value = u
  failed.value = false
  try {
    const data = await QRCode.toDataURL(u, { width: 360, margin: 1 })
    // an older link's code, drawn late, is not this link's
    if (url.value === u) img.value = data
  } catch {
    if (url.value === u) { img.value = ''; failed.value = true }
  }
})
const copied = ref(false)
async function copy() {
  try { await navigator.clipboard.writeText(url.value); copied.value = true; setTimeout(() => { copied.value = false }, 1500) } catch { /* the link is shown */ }
}
</script>

<template>
  <div class="modal-bg" @click.self="$emit('close')">
    <div class="modal card stack" role="dialog" data-test="qr-box">
      <h2 style="margin:0">{{ t('tm.qr.title') }}</h2>
      <img v-if="img" :src="img" alt="" class="qr" />
      <p v-else-if="failed" class="small bad-text" style="margin:0" data-test="qr-failed">{{ t('tm.qr.failed') }}</p>
      <p class="small muted" style="margin:0">{{ t('tm.qr.note', { time: whenText(preview.expires_at) }) }}</p>
      <input class="small" :value="url" readonly data-test="qr-url" @focus="($event.target as HTMLInputElement).select()" />
      <div class="row" style="gap:8px;justify-content:center">
        <button class="btn" @click="copy">{{ copied ? t('tm.qr.copied') : t('tm.qr.copy') }}</button>
        <button class="btn primary" @click="$emit('close')">{{ t('close') }}</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.modal-bg { position: fixed; inset: 0; background: rgba(0, 0, 0, .35); display: flex; align-items: center; justify-content: center; z-index: 300; padding: 16px; }
.modal { width: 100%; max-width: 380px; text-align: center; gap: 12px; }
.qr { width: 240px; height: 240px; margin: 0 auto; }
</style>
