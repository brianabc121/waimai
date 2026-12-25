<script setup lang="ts">
// 分享 (docs/MEETUP_DESIGN.md HZ32, 效果图 05): its link /events/<code> to
// copy or hand to the phone's own sharing, its QR, a poster to save, and as
// a card to one of one's own groups. Anyone with the link signs in and signs
// up, no group needed.
import { computed, defineAsyncComponent, onMounted, ref } from 'vue'
import { t } from '../../i18n'
import { catLook, feeText, hostName, meetupPath, placeText, spanText, type MeetupCard } from '../../meetups'
import { drawMeetupPoster, meetupQR } from './meetupPoster'

const SendToGroup = defineAsyncComponent(() => import('../groups/SendToGroup.vue'))
const props = defineProps<{ m: MeetupCard }>()
const emit = defineEmits<{ close: [] }>()
const link = computed(() => location.origin + meetupPath(props.m))
const qr = ref(''), note = ref(''), busy = ref(false), sending = ref(false)
const canShare = typeof navigator !== 'undefined' && !!navigator.share

onMounted(async () => { try { qr.value = await meetupQR(link.value) } catch { /* the link still goes */ } })
function say(s: string) { note.value = s; window.setTimeout(() => { if (note.value === s) note.value = '' }, 2600) }
async function copy() {
  try { await navigator.clipboard.writeText(link.value); say(t('hz.s.copied')) } catch { say(link.value) }
}
async function share() {
  try { await navigator.share({ title: props.m.title, text: `${props.m.title} · ${spanText(props.m)}`, url: link.value }) } catch { /* closed */ }
}
async function poster() {
  if (busy.value) return
  busy.value = true
  try {
    const look = catLook(props.m.category)
    // how far it is from the one who made the poster is nobody else's (review d70f746 F20-15)
    const url = await drawMeetupPoster({ title: props.m.title, when: spanText(props.m), place: placeText({ ...props.m, distance_km: undefined }), fee: feeText(props.m),
      host: hostName(props.m), link: link.value, cover: props.m.cover, bg: look.bg, icon: look.icon })
    const a = document.createElement('a')
    a.href = url; a.download = `event-${props.m.code}.png`; a.click()
  } catch (e) { say((e as Error).message) }
  busy.value = false
}
</script>

<template>
  <div class="sheet-mask msh" @click.self="emit('close')">
    <div class="sheet" role="dialog" :aria-label="t('hz.s.title')" data-testid="meetup-share">
      <div class="sheet-head"><b>{{ t('hz.s.title') }}</b></div>
      <div class="sheet-body">
        <div class="lk"><input :value="link" readonly data-testid="meetup-share-link" @focus="($event.target as HTMLInputElement).select()" />
          <button type="button" class="btn small primary" data-testid="meetup-share-copy" @click="copy">{{ t('hz.s.copy') }}</button></div>
        <p class="small muted">{{ t('hz.s.link_note') }}</p>
        <img v-if="qr" :src="qr" class="qr" :alt="t('hz.s.qr')" data-testid="meetup-share-qr" />
        <div class="acts">
          <button v-if="canShare" type="button" class="btn" @click="share">{{ t('hz.s.system') }}</button>
          <button type="button" class="btn" :disabled="busy" data-testid="meetup-share-poster" @click="poster">{{ busy ? t('loading') : t('hz.s.poster') }}</button>
          <button type="button" class="btn" data-testid="meetup-share-group" @click="sending = true">{{ t('hz.s.group') }}</button>
        </div>
        <p v-if="note" class="ok small" data-testid="meetup-share-note">{{ note }}</p>
      </div>
    </div>
    <SendToGroup v-if="sending" :card="{ k: 'meetup', id: m.id, n: m.code }" @close="sending = false" />
  </div>
</template>

<style scoped>
.msh { z-index: 85; }
.lk { display: flex; gap: 8px; align-items: center; }
.lk input { flex: 1; min-width: 0; font: inherit; font-size: 14px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; background: #fffaf2; }
.qr { display: block; width: 200px; height: 200px; margin: 6px auto; border-radius: 12px; background: #fff; }
.acts { display: flex; flex-wrap: wrap; gap: 8px; justify-content: center; }
.ok { text-align: center; color: #23784b; margin: 8px 0 0; }
</style>
