<script setup lang="ts">
// 分享 a home (docs/HOMES_DESIGN.md FY18): its link /homes/<code> to copy or
// hand to the phone's own sharing, its QR, a poster to save, its card copied
// for a chat with a store or the platform's support, and as a card to one of
// one's own groups. Anyone with the link reads it; the number and 聊一聊
// still need signing in (FY21).
import { computed, defineAsyncComponent, onMounted, ref } from 'vue'
import { t } from '../../i18n'
import { copyCard } from '../../cardClip'
import { copyText } from '../../voids'
import { houseCardTag } from '../../homesNav'
import { housePrice, houseShape, houseWhere, type HouseDetail } from '../../homes'
import { drawHomePoster, homeQR } from './homePoster'

const SendToGroup = defineAsyncComponent(() => import('../groups/SendToGroup.vue'))
const props = defineProps<{ h: HouseDetail }>()
const emit = defineEmits<{ close: [] }>()
const link = computed(() => `${location.origin}/homes/${props.h.code}`)
const qr = ref(''), note = ref(''), busy = ref(false), sending = ref(false)
const canShare = typeof navigator !== 'undefined' && !!navigator.share
// how far it is from the one sharing is nobody else's
const where = computed(() => houseWhere({ ...props.h, distance_km: undefined }))
const card = computed(() => ({ k: 'house' as const, id: props.h.card_id, n: props.h.code }))

onMounted(async () => { try { qr.value = await homeQR(link.value) } catch { /* the link still goes */ } })
function say(s: string) { note.value = s; window.setTimeout(() => { if (note.value === s) note.value = '' }, 2600) }
async function copy() { await copyText(link.value); say(t('fy.copied')) }
async function share() {
  try { await navigator.share({ title: props.h.title, text: `${props.h.title} · ${housePrice(props.h)}`, url: link.value }) } catch { /* closed */ }
}
async function poster() {
  if (busy.value) return
  busy.value = true
  try {
    const d = props.h
    const by = d.lister.kind === 'brand' ? d.lister.face.name : t('fy.sh.personal')
    const url = await drawHomePoster({ title: d.title, price: housePrice(d), shape: houseShape(d), where: where.value, by,
      tag: houseCardTag({ deal: d.deal, kind: d.kind, biz_deal: d.biz_deal, beds: d.beds, size_sqm: d.size_sqm }), link: link.value, cover: d.cover?.url })
    const a = document.createElement('a')
    a.href = url; a.download = `home-${d.code}.png`; a.click()
  } catch (e) { say((e as Error).message) }
  busy.value = false
}
async function copyIt() {
  const d = props.h
  await copyCard({ card: card.value, name: d.title, pic: d.cover?.url }, t('fy.sh.card_words', { title: d.title, price: housePrice(d) }))
  say(t('fy.copied'))
}
</script>

<template>
  <div class="sheet-mask hsh" @click.self="emit('close')">
    <div class="sheet" role="dialog" :aria-label="t('fy.sh.title')" data-testid="home-share-sheet">
      <div class="sheet-head"><b>{{ t('fy.sh.title') }}</b></div>
      <div class="sheet-body">
        <div class="lk"><input :value="link" readonly data-testid="home-share-link" @focus="($event.target as HTMLInputElement).select()" />
          <button type="button" class="btn small primary" data-testid="home-share-copy" @click="copy">{{ t('fy.sh.copy') }}</button></div>
        <p class="small muted">{{ t('fy.sh.note') }}</p>
        <img v-if="qr" :src="qr" class="qr" :alt="t('fy.sh.qr')" data-testid="home-share-qr" />
        <div class="acts">
          <button v-if="canShare" type="button" class="btn" @click="share">{{ t('fy.sh.system') }}</button>
          <button type="button" class="btn" :disabled="busy" data-testid="home-share-poster" @click="poster">{{ busy ? t('loading') : t('fy.sh.poster') }}</button>
          <button v-if="h.card_id && !h.ended" type="button" class="btn" data-testid="home-share-card" @click="copyIt">{{ t('fy.sh.card') }}</button>
          <button v-if="h.card_id && !h.ended" type="button" class="btn" data-testid="home-share-group" @click="sending = true">{{ t('fy.sh.group') }}</button>
        </div>
        <p v-if="note" class="ok small" data-testid="home-share-note">{{ note }}</p>
      </div>
    </div>
    <SendToGroup v-if="sending" :card="card" @close="sending = false" />
  </div>
</template>

<style scoped>
.hsh { z-index: 85; }
.lk { display: flex; gap: 8px; align-items: center; }
.lk input { flex: 1; min-width: 0; font: inherit; font-size: 14px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; background: #fffaf2; }
.qr { display: block; width: 200px; height: 200px; margin: 6px auto; border-radius: 12px; background: #fff; }
.acts { display: flex; flex-wrap: wrap; gap: 8px; justify-content: center; }
.ok { text-align: center; color: #23784b; margin: 8px 0 0; }
</style>
