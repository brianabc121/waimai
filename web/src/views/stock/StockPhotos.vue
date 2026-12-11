<script setup lang="ts">
// Photos of a delivery note or an invoice (docs/INVENTORY_DESIGN.md §9.3)
// and of what goes back to a supplier: taken, made small and sent straight
// to storage, kept private to the store. v-model is the ids sent.
import { ref } from 'vue'
import { t } from '../../i18n'
import { shrink } from '../../photo'
import { sendFile } from '../../directUpload'
import { stockError } from '../../stock'

const props = defineProps<{ base: string; modelValue: number[]; max?: number; label: string }>()
const emit = defineEmits<{ 'update:modelValue': [number[]]; error: [string]; busy: [boolean] }>()
const shown = ref<{ id: number; url: string }[]>([])
const shooting = ref(false)

async function add(ev: Event) {
  const file = (ev.target as HTMLInputElement).files?.[0]
  ;(ev.target as HTMLInputElement).value = ''
  if (!file) return
  shooting.value = true; emit('busy', true)
  try {
    const small = await shrink(file)
    const r = await sendFile<{ id: number }>(`${props.base}/stock/photos`, 'stock_photo', small)
    shown.value.push({ id: r.id, url: URL.createObjectURL(small) })
    emit('update:modelValue', [...props.modelValue, r.id])
  } catch (e) { emit('error', stockError(e)) } finally { shooting.value = false; emit('busy', false) }
}
function drop(id: number) {
  shown.value = shown.value.filter(p => p.id !== id)
  emit('update:modelValue', props.modelValue.filter(x => x !== id))
}
</script>

<template>
  <div class="field"><span>{{ label }}</span>
    <div class="photos">
      <span v-for="p in shown" :key="p.id" class="ph-wrap">
        <img :src="p.url" alt="" class="ph" data-testid="stock-photo" />
        <button type="button" class="x" :aria-label="t('delete')" @click="drop(p.id)">×</button></span>
      <label v-if="shown.length < (max ?? 3)" class="ph add" :class="{ busy: shooting }" :aria-label="t('kc.b.r.photo_add')">
        <input type="file" accept="image/*" capture="environment" data-testid="stock-photo-input" @change="add" />📷</label>
    </div>
  </div>
</template>

<style scoped>
.photos { display: flex; gap: 8px; flex-wrap: wrap; }
.ph-wrap { position: relative; }
.ph { width: 72px; height: 72px; border-radius: 10px; object-fit: cover; border: 1px solid var(--line); display: block; }
.ph.add { display: grid; place-items: center; border-style: dashed; cursor: pointer; color: var(--muted); font-size: 20px; }
.ph.add input { display: none; }
.ph.add.busy { opacity: .5; }
.x { position: absolute; top: -6px; inset-inline-end: -6px; width: 22px; height: 22px; border-radius: 50%; border: 0; background: #0009; color: #fff; cursor: pointer; line-height: 1; }
</style>
