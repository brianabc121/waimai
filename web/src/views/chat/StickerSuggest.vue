<script setup lang="ts">
// The row over the box while typing (docs/STICKER_DESIGN.md §6.5, Q12): only
// when what was typed is exactly a sticker's name, tag or synonym. A tap
// sends that sticker and the words are not sent; "×" puts it away for these
// words. It can be switched off in the panel. With noGif (the conversation
// of an order, Q9) only stickers are suggested.
import { onBeforeUnmount, ref, watch } from 'vue'
import { t } from '../../i18n'
import { stickerPrefs, suggestStickers, type StickerSide, type StickerView } from '../../stickers'

const props = defineProps<{ side: StickerSide; text: string; noGif?: boolean }>()
const emit = defineEmits<{ pick: [v: StickerView, q: string] }>()
const items = ref<StickerView[]>([]), word = ref(''), away = ref('')
let timer = 0
watch(() => [props.text, stickerPrefs.suggest] as const, ([text, on]) => {
  clearTimeout(timer)
  const w = text.trim()
  if (!on || !w || [...w].length > 12 || /\s{2,}|\n/.test(w)) { items.value = []; word.value = ''; return }
  if (w !== word.value) items.value = []
  timer = window.setTimeout(async () => {
    try {
      const r = await suggestStickers(props.side, w)
      if (props.text.trim() === w) { items.value = props.noGif ? r.filter(v => v.kind === 'static') : r; word.value = w }
    } catch { items.value = [] }
  }, 250)
}, { immediate: true })
onBeforeUnmount(() => clearTimeout(timer))
const still = (v: StickerView) => v.kind === 'gif' ? v.still || v.panel : v.panel || v.url
</script>

<template>
  <div v-if="items.length && word && away !== word && text.trim() === word" class="sts" data-testid="sticker-suggest">
    <button v-for="v in items" :key="v.id" type="button" class="sts-cell" :class="{ gif: v.kind === 'gif' }" :title="v.name" data-testid="sticker-suggest-item" @click="emit('pick', v, word)">
      <img :src="still(v)" :alt="v.name" draggable="false" /></button>
    <button type="button" class="sts-x" :aria-label="t('stk.suggest_x')" :title="t('stk.suggest_x')" data-testid="sticker-suggest-x" @click="away = word">×</button>
  </div>
</template>

<style>
.sts { display: flex; gap: 4px; align-items: center; padding: 6px 10px; background: #fff; border-top: 1px solid #f0f0f0; overflow-x: auto; }
.sts-cell { flex: none; width: 56px; height: 56px; border: 0; background: #faf7f2; border-radius: 10px; padding: 3px; cursor: pointer; }
.sts-cell img { width: 100%; height: 100%; object-fit: contain; display: block; }
.sts-cell.gif img { object-fit: cover; border-radius: 7px; }
.sts-x { flex: none; margin-inline-start: auto; border: 0; background: none; color: #8a8f98; font-size: 20px; cursor: pointer; padding: 4px 8px; }
</style>
