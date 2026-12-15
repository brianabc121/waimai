<script setup lang="ts">
// Photos of a delivery note or an invoice (docs/INVENTORY_DESIGN.md §9.3)
// and of what goes back to a supplier: taken, made small and sent straight
// to storage, kept private to the store. v-model is the ids sent, and what
// shows is always those ids: a photo of the list not taken here (the box
// made again, a draft brought back) is fetched, one the parent took away
// goes (review 5b80f72 F05b-2).
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { blob } from '../../api'
import { t } from '../../i18n'
import { shrink } from '../../photo'
import { sendFile } from '../../directUpload'
import { stockError } from '../../stock'

const props = defineProps<{ base: string; modelValue: number[]; max?: number; label: string }>()
const emit = defineEmits<{ 'update:modelValue': [number[]]; error: [string]; busy: [boolean] }>()
const urls = ref<Record<number, string>>({})
const shown = computed(() => props.modelValue.map(id => ({ id, url: urls.value[id] ?? '' })))
const shooting = ref(false)
const asked = new Set<number>()
let gone = false
watch(() => props.modelValue, ids => {
  for (const id of ids) {
    if (urls.value[id] || asked.has(id)) continue
    asked.add(id)
    blob(`${props.base}/stock/photos/${id}`)
      .then(u => { if (gone) URL.revokeObjectURL(u); else urls.value[id] = u })
      .catch(() => { /* shown blank, still to be taken away */ })
  }
}, { immediate: true })
onBeforeUnmount(() => {
  gone = true
  for (const u of Object.values(urls.value)) URL.revokeObjectURL(u)
})

async function add(ev: Event) {
  const file = (ev.target as HTMLInputElement).files?.[0]
  ;(ev.target as HTMLInputElement).value = ''
  if (!file || props.modelValue.length >= (props.max ?? 3)) return
  shooting.value = true; emit('busy', true)
  try {
    const small = await shrink(file)
    const r = await sendFile<{ id: number }>(`${props.base}/stock/photos`, 'stock_photo', small)
    asked.add(r.id)
    urls.value[r.id] = URL.createObjectURL(small)
    emit('update:modelValue', [...props.modelValue, r.id])
  } catch (e) { emit('error', stockError(e)) } finally { shooting.value = false; emit('busy', false) }
}
function drop(id: number) {
  emit('update:modelValue', props.modelValue.filter(x => x !== id))
}
</script>

<template>
  <div class="field"><span>{{ label }}</span>
    <div class="photos">
      <span v-for="p in shown" :key="p.id" class="ph-wrap">
        <img v-if="p.url" :src="p.url" alt="" class="ph" data-testid="stock-photo" />
        <span v-else class="ph" data-testid="stock-photo"></span>
        <button type="button" class="x" :aria-label="t('delete')" @click="drop(p.id)">×</button></span>
      <label v-if="modelValue.length < (max ?? 3)" class="ph add" :class="{ busy: shooting }" :aria-label="t('kc.b.r.photo_add')">
        <input type="file" accept="image/*" capture="environment" data-testid="stock-photo-input" @change="add" />📷</label>
    </div>
  </div>
</template>
<style scoped>
.photos { display: flex; gap: 8px; flex-wrap: wrap; }
.ph-wrap { position: relative; }
.ph { width: 72px; height: 72px; border-radius: 10px; object-fit: cover; border: 1px solid var(--line); display: block; background: var(--soft, #f3f3f3); }
.ph.add { display: grid; place-items: center; border-style: dashed; cursor: pointer; color: var(--muted); font-size: 20px; }
.ph.add input { display: none; }
.ph.add.busy { opacity: .5; }
.x { position: absolute; top: -6px; inset-inline-end: -6px; width: 22px; height: 22px; border-radius: 50%; border: 0; background: #0009; color: #fff; cursor: pointer; line-height: 1; }
</style>
