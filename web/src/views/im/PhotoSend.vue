<script setup lang="ts">
// Pictures picked, before they go (docs/IM_UX_DESIGN.md §6.10, mockup 04):
// up to 9, one big and the others in a row to take out or add to, and a line
// of words that goes after them as a message of its own.
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { t } from '../../i18n'
import { PHOTO_MAX } from '../../im/msgs'

const props = defineProps<{ files: File[]; to?: string; noCaption?: boolean }>()
const emit = defineEmits<{ close: []; send: [files: File[], caption: string] }>()

const list = ref<{ f: File; u: string }[]>([])
const cur = ref(0), words = ref('')
watch(() => props.files, fs => {
  for (const x of list.value) URL.revokeObjectURL(x.u)
  list.value = fs.slice(0, PHOTO_MAX).map(f => ({ f, u: URL.createObjectURL(f) }))
  cur.value = 0
}, { immediate: true })
onBeforeUnmount(() => { for (const x of list.value) URL.revokeObjectURL(x.u) })
const over = computed(() => props.files.length > PHOTO_MAX)

function drop(n: number) {
  const x = list.value[n]
  if (!x) return
  URL.revokeObjectURL(x.u)
  list.value.splice(n, 1)
  if (!list.value.length) { emit('close'); return }
  cur.value = Math.min(cur.value, list.value.length - 1)
}
function add(e: Event) {
  const input = e.target as HTMLInputElement
  const more = [...(input.files ?? [])].filter(f => f.type.startsWith('image/'))
  input.value = ''
  for (const f of more.slice(0, PHOTO_MAX - list.value.length)) list.value.push({ f, u: URL.createObjectURL(f) })
}
function send() { if (list.value.length) emit('send', list.value.map(x => x.f), words.value.trim()) }
function key(e: KeyboardEvent) {
  if (e.key !== 'Enter' || e.shiftKey || e.isComposing || e.keyCode === 229) return
  e.preventDefault(); send()
}
</script>

<template>
  <Teleport to="body">
    <div class="ix-photos" role="dialog" aria-modal="true" :aria-label="t('ix.photos_n', { n: list.length })" data-testid="photo-send">
      <header class="ixv-top">
        <button type="button" class="ixv-ic" :aria-label="t('close')" data-testid="photo-close" @click="emit('close')">
          <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M6 6l12 12M18 6 6 18" /></svg></button>
        <div class="ixv-ttl"><b data-testid="photo-count">{{ to ? t('ix.photos_to', { n: list.length, to }) : t('ix.photos_n', { n: list.length }) }}</b>
          <small v-if="over">{{ t('ix.photos_max', { n: PHOTO_MAX }) }}</small></div>
        <button type="button" class="ixv-ic" :aria-label="t('ix.photo_drop')" :title="t('ix.photo_drop')" data-testid="photo-drop" @click="drop(cur)">
          <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M5 7h14M10 7V4.5h4V7M7 7l1 13h8l1-13M10.5 11v5.5M13.5 11v5.5" /></svg></button>
      </header>
      <div class="ixv-stage"><img v-if="list[cur]" :src="list[cur].u" :alt="t('ch.kind_image')" data-testid="photo-big" /></div>
      <div class="ixv-thumbs">
        <button v-for="(x, n) in list" :key="x.u" type="button" :class="{ on: n === cur }" data-testid="photo-thumb" @click="cur = n"><img :src="x.u" alt="" /></button>
        <label v-if="list.length < PHOTO_MAX" class="ixp-add" :title="t('ix.photo_add')" :aria-label="t('ix.photo_add')">
          <input type="file" accept="image/*" multiple hidden data-testid="photo-more" @change="add" />+</label>
      </div>
      <form class="ixp-box" @submit.prevent="send">
        <input v-if="!noCaption" v-model="words" maxlength="1000" :placeholder="t('ix.photo_caption')" data-testid="photo-caption" @keydown="key" />
        <span v-else class="ixp-gap"></span>
        <button class="ixp-send" :aria-label="t('ch.send')" data-testid="photo-go">
          <svg class="rtl-flip" viewBox="0 0 24 24" width="22" height="22" fill="currentColor"><path d="M3.4 20.4 21 12 3.4 3.6 3.4 10l12.6 2-12.6 2z" /></svg></button>
      </form>
    </div>
  </Teleport>
</template>
