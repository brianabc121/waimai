<script setup lang="ts">
// Sharing a rates page on a computer (§4 分享): a QR code to open it on a
// phone, the link to copy, and the number it is about. A phone uses its own
// share sheet instead (RatesView). The QR code is drawn here, in the browser.
import { ref } from 'vue'
import { t } from '../../i18n'

const props = defineProps<{ url: string; line: string }>()
const emit = defineEmits<{ close: [] }>()
const qr = ref('')
const copied = ref(false)
import('qrcode').then(m => m.default.toDataURL(props.url, { width: 360, margin: 1 })).then(d => { qr.value = d }, () => {})
async function copy() {
  try {
    await navigator.clipboard.writeText(props.url)
    copied.value = true
    setTimeout(() => { copied.value = false }, 1800)
  } catch { /* no clipboard: the link is there to select */ }
}
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <div class="sheet xr-sheet xr-share" role="dialog" aria-modal="true" :aria-label="t('xr.share')" data-testid="rate-share-sheet">
      <div class="sheet-head"><b>{{ t('xr.share') }}</b>
        <button class="xr-ib" :aria-label="t('close')" @click="emit('close')"><svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M6 6l12 12M18 6 6 18" /></svg></button>
      </div>
      <div class="sheet-body">
        <p v-if="line" class="xr-share-line">{{ line }}</p>
        <img v-if="qr" :src="qr" width="180" height="180" alt="" data-testid="rate-share-qr" />
        <p class="xr-fine">{{ t('xr.qr_t') }}</p>
        <input :value="url" readonly data-testid="rate-share-url" @focus="($event.target as HTMLInputElement).select()" />
        <button class="xr-b" data-testid="rate-share-copy" @click="copy">{{ copied ? t('xr.copied') : t('xr.copy') }}</button>
      </div>
    </div>
  </div>
</template>
