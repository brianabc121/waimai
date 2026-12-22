<script setup lang="ts">
// A sticker or a GIF shown big (docs/STICKER_DESIGN.md §6.2, §6.7): from a
// long press in the panel, or a tap on one in the conversation. It can be
// kept in the favourites, and sent ("send this too") by a side that may.
// Nothing is sent without a tap on the button.
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { t } from '../../i18n'
import { isFav, panelOf, loadPanel, setFav, stickerError, type StickerSide, type StickerView } from '../../stickers'

const props = defineProps<{ view: StickerView; side: StickerSide; send?: boolean; sendLabel?: string }>()
const emit = defineEmits<{ send: [v: StickerView]; locked: [v: StickerView]; close: [] }>()
const calm = (() => { try { return matchMedia('(prefers-reduced-motion: reduce)').matches } catch { return false } })()
const playing = ref(!calm)
const src = computed(() => props.view.kind === 'gif' ? (playing.value ? props.view.url : props.view.still || props.view.url) : props.view.url || props.view.panel)
const fav = computed(() => isFav(props.side, props.view.id))
const busy = ref(false), error = ref('')
async function toggleFav() {
  busy.value = true; error.value = ''
  try { await setFav(props.side, props.view.id, !fav.value) } catch (e) { error.value = stickerError(e) } finally { busy.value = false }
}
function sendIt() {
  if (props.view.lock) { emit('locked', props.view); return }
  emit('send', props.view)
}
const key = (e: KeyboardEvent) => { if (e.key === 'Escape') { e.preventDefault(); emit('close') } } // taken: not also the messages window's (imPop.ts)
onMounted(() => {
  document.addEventListener('keydown', key)
  // whether it is a favourite comes with the panel
  if (!panelOf(props.side)) void loadPanel(props.side).catch(() => null)
})
onBeforeUnmount(() => document.removeEventListener('keydown', key))
</script>

<template>
  <div class="stb-bg" data-testid="sticker-big" @click.self="emit('close')">
    <div class="stb" role="dialog" :aria-label="view.name">
      <button type="button" class="stb-x" :aria-label="t('close')" @click="emit('close')">×</button>
      <div class="stb-pic" :class="{ gif: view.kind === 'gif' }" @click="view.kind === 'gif' && (playing = !playing)">
        <img :src="src" :alt="view.meaning || view.name" draggable="false" />
        <i v-if="view.kind === 'gif' && !playing" class="stm-play">▶</i>
      </div>
      <b class="stb-name" data-testid="sticker-big-name">{{ view.name }}</b>
      <div v-if="view.off" class="small muted">{{ t('stk.off_note') }}</div>
      <div v-if="error" class="small bad">{{ error }}</div>
      <div class="stb-acts">
        <button type="button" class="btn" :disabled="busy" data-testid="sticker-fav" :data-on="fav || null" @click="toggleFav">{{ fav ? '★ ' + t('stk.unfav') : '☆ ' + t('stk.fav') }}</button>
        <button v-if="send && !view.off" type="button" class="btn primary" data-testid="sticker-big-send" @click="sendIt">{{ view.lock ? '🔒 ' : '' }}{{ sendLabel || t('stk.send') }}</button>
      </div>
    </div>
  </div>
</template>

<style>
.stb-bg { position: fixed; inset: 0; z-index: 80; background: rgba(0, 0, 0, .35); display: grid; place-items: center; padding: 16px; }
.stb { position: relative; background: #fff; border-radius: 16px; padding: 18px 18px 14px; width: min(320px, 100%); display: flex; flex-direction: column; align-items: center; gap: 8px; box-shadow: 0 12px 40px rgba(0, 0, 0, .2); }
.stb-x { position: absolute; top: 6px; inset-inline-end: 8px; border: 0; background: none; font-size: 22px; color: #8a8f98; cursor: pointer; line-height: 1; padding: 4px 6px; }
.stb-pic { position: relative; width: 220px; height: 220px; display: grid; place-items: center; }
.stb-pic img { max-width: 100%; max-height: 100%; object-fit: contain; }
.stb-pic.gif { cursor: pointer; } .stb-pic.gif img { border-radius: 12px; }
.stb-name { font-size: 15px; text-align: center; overflow-wrap: anywhere; }
.stb-acts { display: flex; gap: 8px; flex-wrap: wrap; justify-content: center; margin-top: 4px; }
</style>
