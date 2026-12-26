<script setup lang="ts">
// 分享主页 (docs/FOLLOW_DESIGN.md GS88): the poster of a person's page or a
// store's, with their numbers (粉丝 first) and the page's QR. Saved, sent
// through the phone's own sharing, or held down on a phone; the link beside
// it to copy. Scanned, it opens the page: signed in, one taps 关注 there.
import { onMounted, ref } from 'vue'
import { t } from '../../i18n'
import { drawProfileCard, type ProfileCardIn } from './profilePoster'

const props = defineProps<{ card: ProfileCardIn; file: string }>()
const emit = defineEmits<{ close: [] }>()
const img = ref(''), error = ref(''), note = ref('')
onMounted(async () => {
  try { img.value = await drawProfileCard(props.card) } catch { error.value = t('fo.ps.failed') }
})
function save() {
  if (!img.value) return
  const a = document.createElement('a')
  a.href = img.value; a.download = props.file; a.click()
  note.value = t('fo.ps.saved')
}
const canShare = typeof navigator !== 'undefined' && typeof navigator.share === 'function'
async function share() {
  const words = t('fo.ps.text', { name: props.card.name })
  try {
    const blob = img.value ? await (await fetch(img.value)).blob() : null
    const f = blob ? new File([blob], props.file, { type: 'image/png' }) : null
    // the picture with the link in its words; without a picture the link as the link
    if (f && navigator.canShare?.({ files: [f] })) await navigator.share({ files: [f], text: `${words} ${props.card.link}` })
    else await navigator.share({ text: words, url: props.card.link })
  } catch (e) {
    // closed without sending: nothing to say; anything else: the link to copy
    if ((e as DOMException)?.name !== 'AbortError') await copy()
  }
}
async function copy() {
  try { await navigator.clipboard.writeText(props.card.link); note.value = t('fo.ps.copied') } catch { note.value = props.card.link }
}
</script>

<template>
  <div class="sheet-mask pfs-mask" @click.self="emit('close')">
    <div class="sheet pfs" role="dialog" aria-modal="true" :aria-label="t('fo.ps.title')" data-testid="profile-share">
      <div class="sheet-head row between"><b>{{ t('fo.ps.title') }}</b>
        <button type="button" class="btn link" data-testid="profile-share-close" @click="emit('close')">{{ t('close') }}</button></div>
      <div class="pfs-body">
        <div class="pfs-pic">
          <img v-if="img" :src="img" :alt="t('fo.ps.alt', { name: card.name })" data-testid="profile-share-img" :data-link="card.link" />
          <span v-else-if="error" class="bad small" data-testid="profile-share-error">{{ error }}</span>
          <span v-else class="muted small">{{ t('fo.ps.drawing') }}</span>
        </div>
        <p class="pfs-tip">{{ t('fo.ps.tip') }}</p>
        <div class="pfs-acts">
          <button type="button" class="btn primary" :disabled="!img" data-testid="profile-share-save" @click="save">{{ t('fo.ps.save') }}</button>
          <button v-if="canShare" type="button" class="btn" data-testid="profile-share-send" @click="share">{{ t('fo.ps.share') }}</button>
          <button type="button" class="btn" data-testid="profile-share-copy" @click="copy">{{ t('fo.ps.copy') }}</button>
        </div>
        <div class="pfs-link" data-testid="profile-share-link" dir="ltr">{{ card.link }}</div>
        <div v-if="note" class="pfs-note" role="status" data-testid="profile-share-note">{{ note }}</div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.pfs-mask { z-index: 80; }
.pfs { max-width: 440px; }
.pfs .sheet-head b { font-size: 16px; }
/* a column that scrolls: nothing in it is squeezed */
.pfs-body { padding: 12px 16px calc(16px + env(safe-area-inset-bottom)); display: flex; flex-direction: column; gap: 10px; overflow-y: auto; }
.pfs-body > * { flex: none; }
.pfs-pic { display: grid; place-items: center; min-height: 240px; background: #f6efe4; border-radius: 14px; padding: 12px; }
/* the whole poster and the buttons in sight on a phone */
.pfs-pic img { display: block; width: auto; height: auto; max-width: min(100%, 300px); max-height: 46vh; border-radius: 10px; box-shadow: 0 4px 16px rgba(90, 40, 15, .14); }
.pfs-tip { margin: 0; font-size: 12.5px; color: var(--muted, #7a6a5c); text-align: center; }
.pfs-acts { display: flex; gap: 8px; }
.pfs-acts .btn { flex: 1; }
.pfs-link { font-size: 12px; color: var(--muted, #7a6a5c); text-align: center; word-break: break-all; user-select: all; }
.pfs-note { font-size: 13px; text-align: center; color: #1d7a3e; }
</style>
