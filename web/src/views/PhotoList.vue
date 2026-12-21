<script setup lang="ts">
// More pictures of a dish, for its dish page: upload and crop each one like
// the main picture, move it earlier or later, or take it out.
import { nextTick, onBeforeUnmount, reactive, ref, useId } from 'vue'
import { ApiError } from '../api'
import { t } from '../i18n'
import '../media'
import MediaCropper, { type CropResult } from './MediaCropper.vue'
import { cropUpload, PICTURE_TYPES } from './cropUpload'

const props = defineProps<{ modelValue: string[]; base: string; ratio: number; width: number; max: number; label: string; hint?: string; testid?: string
  manage?: boolean; cover?: string }>()
const emit = defineEmits<{ 'update:modelValue': [v: string[]]; 'make-cover': [index: number] }>()

const picker = ref<HTMLInputElement | null>(null)
const replacePicker = ref<HTMLInputElement | null>(null)
const preview = ref<HTMLDialogElement | null>(null)
const previewTitle = useId()
const previewIndex = ref<number | null>(null)
const crop = reactive({ src: '', index: null as number | null, busy: false, error: '' })
const error = ref('')

async function showPreview(index: number) {
  if (!props.modelValue[index]) return
  error.value = ''
  previewIndex.value = index
  await nextTick()
  preview.value?.showModal()
}

function closePreview() {
  preview.value?.close()
  previewIndex.value = null
  error.value = ''
}

function picked(e: Event, index: number | null = null) {
  const input = e.target as HTMLInputElement
  const f = input.files?.[0]
  input.value = ''
  if (!f || crop.src) return
  error.value = ''
  if (!PICTURE_TYPES.test(f.type)) { error.value = t('pm.bad_type'); return }
  if (index !== null) closePreview()
  Object.assign(crop, { src: URL.createObjectURL(f), index, error: '' })
}
function clearCrop() {
  if (crop.src) URL.revokeObjectURL(crop.src)
  crop.src = ''
  crop.index = null
}
onBeforeUnmount(clearCrop)

function finishCrop() {
  const index = crop.index
  clearCrop()
  if (index !== null) void showPreview(index)
}

async function save(r: CropResult) {
  if (crop.busy) return
  const { src, index } = crop
  crop.busy = true; crop.error = ''
  try {
    const url = await cropUpload(src, r, props.base, props.ratio, props.width)
    if (crop.src !== src) return
    const photos = [...props.modelValue]
    if (index === null) photos.push(url)
    else photos[index] = url
    emit('update:modelValue', photos)
    finishCrop()
  } catch (e) { crop.error = e instanceof ApiError || e instanceof Error ? e.message : String(e) }
  finally { crop.busy = false }
}
function remove(i: number) { emit('update:modelValue', props.modelValue.filter((_, j) => j !== i)) }
function move(i: number, by: number) {
  const l = [...props.modelValue]
  const j = i + by
  if (j < 0 || j >= l.length) return
  ;[l[i], l[j]] = [l[j], l[i]]
  emit('update:modelValue', l)
}
</script>

<template>
  <div class="field photos" :data-testid="testid">
    <span>{{ label }} <span class="muted small">{{ modelValue.length }}/{{ max }}<template v-if="hint"> · {{ hint }}</template></span></span>
    <div class="tiles">
      <div v-for="(p, i) in modelValue" :key="i + p" class="tile" :style="{ aspectRatio: String(ratio) }" data-role="photo">
        <button v-if="manage" type="button" class="tile-preview" :aria-label="`${t('preview')} ${i + 1}`" aria-haspopup="dialog" @click="showPreview(i)">
          <img :src="p" alt="" />
        </button>
        <img v-else :src="p" alt="" />
        <button type="button" class="rm" :aria-label="t('im.remove')" data-role="remove" @click="remove(i)">×</button>
        <div v-if="modelValue.length > 1" class="mv">
          <button type="button" :disabled="i === 0" :aria-label="t('im.earlier')" @click="move(i, -1)"><span class="rtl-flip">‹</span></button>
          <button type="button" :disabled="i === modelValue.length - 1" :aria-label="t('im.later')" @click="move(i, 1)"><span class="rtl-flip">›</span></button>
        </div>
      </div>
      <button v-if="modelValue.length < max" type="button" class="tile add" :style="{ aspectRatio: String(ratio) }" data-role="add" :aria-label="t('im.upload')" @click="picker?.click()">＋</button>
    </div>
    <div v-if="error && previewIndex === null" class="small" style="color:var(--bad, #c92a2a)">{{ error }}</div>
    <input ref="picker" type="file" data-role="add-file" hidden accept="image/jpeg,image/png,image/webp,image/gif" @change="picked($event)" />
    <dialog v-if="manage" ref="preview" class="photo-preview" :aria-labelledby="previewTitle" data-testid="item-photo-preview"
      @click.self="closePreview" @cancel.prevent="closePreview" @keydown.esc.stop @keydown.tab.stop>
      <div v-if="previewIndex !== null" class="photo-preview-panel">
        <header class="photo-preview-head">
          <h3 :id="previewTitle">{{ t('preview') }} <span class="muted small">{{ previewIndex + 1 }}/{{ modelValue.length }}</span></h3>
          <button type="button" class="btn small photo-preview-close" :aria-label="t('close')" autofocus @click="closePreview">×</button>
        </header>
        <div class="photo-preview-body"><img :src="modelValue[previewIndex]" :alt="`${label} ${previewIndex + 1}`" /></div>
        <div v-if="error" class="banner bad photo-preview-error" role="alert">{{ error }}</div>
        <footer class="photo-preview-actions">
          <button type="button" class="btn danger" @click="remove(previewIndex); closePreview()">{{ t('im.remove') }}</button>
          <button type="button" class="btn" @click="replacePicker?.click()">{{ t('im.change') }}</button>
          <button type="button" class="btn primary" :disabled="modelValue[previewIndex] === cover"
            @click="emit('make-cover', previewIndex); closePreview()">{{ t('im.set_cover') }}</button>
        </footer>
        <input ref="replacePicker" type="file" data-role="replace-file" hidden accept="image/jpeg,image/png,image/webp,image/gif"
          @change="picked($event, previewIndex)" />
      </div>
    </dialog>
    <Teleport to="body">
      <MediaCropper v-if="crop.src" :key="crop.src" kind="image" plain :ratio="ratio" :src="crop.src" :busy="crop.busy" :error="crop.error"
        @save="save" @cancel="!crop.busy && finishCrop()" />
    </Teleport>
  </div>
</template>

<style scoped>
.photos { margin-bottom: 12px; }
.tiles { display: flex; flex-wrap: wrap; gap: 8px; }
.tile { position: relative; width: 76px; border-radius: 10px; overflow: hidden; background: #fafafa; }
.tile img { width: 100%; height: 100%; object-fit: cover; display: block; }
.tile-preview { width: 100%; height: 100%; display: block; padding: 0; border: 0; background: none; cursor: zoom-in; }
.tile-preview:focus-visible { outline-offset: -3px; }
.tile.add { border: 1px dashed #c9ccd1; color: #9aa0a8; font-size: 26px; cursor: pointer; padding: 0; display: grid; place-items: center; }
.rm { position: absolute; top: 3px; inset-inline-end: 3px; width: 22px; height: 22px; border: 0; border-radius: 50%; background: rgba(0, 0, 0, .55); color: #fff; font-size: 15px; line-height: 1; cursor: pointer; padding: 0; }
.mv { position: absolute; inset-inline-start: 0; inset-inline-end: 0; bottom: 0; display: flex; justify-content: space-between; pointer-events: none; }
.mv button { width: 26px; height: 22px; border: 0; background: rgba(0, 0, 0, .45); color: #fff; font-size: 16px; line-height: 1; cursor: pointer; padding: 0; pointer-events: auto; }
.mv button:disabled { visibility: hidden; }
.photo-preview {
  box-sizing: border-box; width: min(640px, calc(100% - 24px)); max-width: none; max-height: calc(100dvh - 24px); padding: 0;
  border: 1px solid var(--line); border-radius: 14px; background: var(--editor-bg, var(--card)); color: var(--ink);
  box-shadow: 0 20px 58px #2519134d;
}
.photo-preview::backdrop { background: #241a1566; }
.photo-preview-head, .photo-preview-actions { display: flex; align-items: center; gap: 8px; padding: 12px 16px; }
.photo-preview-head { justify-content: space-between; border-bottom: 1px solid var(--line); }
.photo-preview-head h3 { margin: 0; font-size: 16px; }
.photo-preview-head h3 span { margin-inline-start: 4px; }
.photo-preview-close { font-size: 19px; line-height: 1; min-width: 32px; min-height: 32px; }
.photo-preview-body { padding: 12px 16px; background: var(--bg); }
.photo-preview-body img { display: block; width: 100%; max-height: min(62dvh, 520px); object-fit: contain; }
.photo-preview-error { margin: 8px 16px 0; }
.photo-preview-actions { justify-content: flex-end; flex-wrap: wrap; border-top: 1px solid var(--line); }
.photo-preview-actions .danger { margin-inline-end: auto; }
</style>
