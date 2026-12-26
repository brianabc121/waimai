<script setup lang="ts">
// 分享 an entry (docs/YELLOW_PAGES_DESIGN.md HY16): its link /directory/<code>
// to copy or hand to the phone's own sharing, its QR, and as a card to one
// of one's own groups. Anyone with the link reads it; its numbers still
// show only to one signed in (HY12).
import { computed, defineAsyncComponent, onMounted, ref } from 'vue'
import QRCode from 'qrcode'
import { t } from '../../i18n'
import { copyText } from '../../voids'
import type { YpCard } from '../../yp'

const SendToGroup = defineAsyncComponent(() => import('../groups/SendToGroup.vue'))
const props = defineProps<{ e: YpCard; id: number }>()
const emit = defineEmits<{ close: [] }>()
const link = computed(() => `${location.origin}/directory/${props.e.code}`)
const qr = ref(''), note = ref(''), sending = ref(false)
const canShare = typeof navigator !== 'undefined' && !!navigator.share

onMounted(async () => {
  try { qr.value = await QRCode.toDataURL(link.value, { width: 480, margin: 1, color: { dark: '#3b2a1a', light: '#ffffff' } }) } catch { /* the link still goes */ }
})
function say(s: string) { note.value = s; window.setTimeout(() => { if (note.value === s) note.value = '' }, 2600) }
async function copy() { await copyText(link.value); say(t('yp.copied')) }
async function share() {
  try { await navigator.share({ title: props.e.name, text: [props.e.name, props.e.tagline].filter(Boolean).join(' · '), url: link.value }) } catch { /* closed */ }
}
</script>

<template>
  <div class="sheet-mask ypsh" @click.self="emit('close')">
    <div class="sheet" role="dialog" :aria-label="t('yp.share_h')" data-testid="yp-share">
      <div class="sheet-head"><b>{{ t('yp.share_h') }}</b></div>
      <div class="sheet-body">
        <div class="lk"><input :value="link" readonly data-testid="yp-share-link" @focus="($event.target as HTMLInputElement).select()" />
          <button type="button" class="btn small primary" data-testid="yp-share-copy" @click="copy">{{ t('yp.share') }}</button></div>
        <p class="small muted">{{ t('yp.share_note') }}</p>
        <img v-if="qr" :src="qr" class="qr" :alt="t('yp.share_qr')" data-testid="yp-share-qr" />
        <div class="acts">
          <button v-if="canShare" type="button" class="btn" @click="share">{{ t('yp.share_system') }}</button>
          <button v-if="id" type="button" class="btn" data-testid="yp-share-group" @click="sending = true">{{ t('yp.share_group') }}</button>
        </div>
        <p v-if="note" class="ok small" data-testid="yp-share-note">{{ note }}</p>
      </div>
    </div>
    <SendToGroup v-if="sending" :card="{ k: 'yp', id }" @close="sending = false" />
  </div>
</template>

<style scoped>
.ypsh { z-index: 85; }
.lk { display: flex; gap: 8px; align-items: center; }
.lk input { flex: 1; min-width: 0; font: inherit; font-size: 14px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; background: #fffaf2; }
.qr { display: block; width: 200px; height: 200px; margin: 6px auto; border-radius: 12px; background: #fff; }
.acts { display: flex; flex-wrap: wrap; gap: 8px; justify-content: center; }
.ok { text-align: center; color: #23784b; margin: 8px 0 0; }
</style>
