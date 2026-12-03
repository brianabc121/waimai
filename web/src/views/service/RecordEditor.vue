<script setup lang="ts">
// The record of one service (服务档案, docs/BOOKING_DESIGN.md §10.1): what
// was done (the colour, how long it stayed) and up to four photos before and
// after, taken only once staff ticked that the guest agreed. The store's
// alone; the desk and the person serving (on their phone) write it.
import { onBeforeUnmount, ref, watch } from 'vue'
import { ApiError, blob, del, put } from '../../api'
import { sendFile } from '../../directUpload'
import { t } from '../../i18n'
import { shrink } from '../../photo'
import type { RecordPhoto, ServiceRecord } from '../../service'
import './svcStrings2'

// work: the person's own phone (/work/...); else the desk, under base
const props = defineProps<{ lineId: number; record: ServiceRecord | null; base: string; work?: boolean }>()
const emit = defineEmits<{ saved: [r: ServiceRecord] }>()
const note = ref(props.record?.note ?? ''), consent = ref(!!props.record?.photo_consent)
const rec = ref<ServiceRecord | null>(props.record)
const busy = ref(false), error = ref(''), flash = ref('')
watch(() => props.record, r => { rec.value = r; note.value = r?.note ?? ''; consent.value = !!r?.photo_consent })
const root = () => props.work ? '/work' : props.base

async function save() {
  busy.value = true; error.value = ''
  try {
    rec.value = await put<ServiceRecord>(`${root()}/service-records/${props.lineId}`, { note: note.value.trim(), photo_consent: consent.value })
    emit('saved', rec.value); flash.value = t('bk.rc.saved')
    setTimeout(() => { flash.value = '' }, 2000)
  } catch (e) { error.value = (e as Error).message }
  busy.value = false
}
// photos: shown from their own address, as the signed-in staff
const urls = ref<Record<number, string>>({})
async function show(p: RecordPhoto) {
  if (urls.value[p.id]) return
  try { urls.value = { ...urls.value, [p.id]: await blob(`${root()}/record-photos/${p.id}`) } } catch { /* gone */ }
}
watch(() => rec.value?.photos, ps => { for (const p of ps ?? []) void show(p) }, { immediate: true })
onBeforeUnmount(() => { for (const u of Object.values(urls.value)) URL.revokeObjectURL(u) })
async function add(stage: 'before' | 'after', e: Event) {
  const input = e.target as HTMLInputElement
  const f = input.files?.[0]
  input.value = ''
  if (!f) return
  if (!consent.value) { error.value = t('bk.rc.need_consent'); return }
  busy.value = true; error.value = ''
  try {
    // the agreement is saved first: the server takes no photo without it
    if (!rec.value?.photo_consent) rec.value = await put<ServiceRecord>(`${root()}/service-records/${props.lineId}`, { note: note.value.trim(), photo_consent: true })
    const small = new File([await shrink(f)], 'photo.jpg', { type: 'image/jpeg' })
    rec.value = await sendFile<ServiceRecord>(`${root()}/service-records/${props.lineId}/photos?stage=${stage}`, 'svc_photo', small)
    emit('saved', rec.value)
  } catch (err) {
    error.value = err instanceof ApiError && err.code === 'TOO_MANY_PHOTOS' ? t('bk.rc.too_many') : (err as Error).message
  }
  busy.value = false
}
async function remove(p: RecordPhoto) {
  if (props.work || !confirm(t('bk.rc.delete_q'))) return
  try {
    await del(`${props.base}/record-photos/${p.id}`)
    if (rec.value) rec.value = { ...rec.value, photos: rec.value.photos.filter(x => x.id !== p.id) }
  } catch (e) { error.value = (e as Error).message }
}
</script>

<template>
  <div class="re" data-testid="record-editor" :data-line="lineId">
    <textarea v-model="note" rows="2" maxlength="500" :placeholder="t('bk.rc.note_ph')" data-testid="record-note"></textarea>
    <label class="chk"><input v-model="consent" type="checkbox" data-testid="record-consent" /> {{ t('bk.rc.consent') }}</label>
    <div v-if="rec?.photos.length" class="ph">
      <figure v-for="p in rec.photos" :key="p.id" data-testid="record-photo" :data-stage="p.stage">
        <img v-if="urls[p.id]" :src="urls[p.id]" alt="" /><span v-else class="ph-x"></span>
        <figcaption>{{ t('bk.rc.' + p.stage) }}<button v-if="!work" class="x" :aria-label="t('bk.pf.delete')" @click="remove(p)">✕</button></figcaption>
      </figure>
    </div>
    <div class="acts">
      <label class="btn small" :class="{ dis: !consent || busy }">{{ t('bk.rc.add_before') }}<input type="file" accept="image/*" capture="environment" hidden :disabled="!consent || busy" data-testid="record-before" @change="add('before', $event)" /></label>
      <label class="btn small" :class="{ dis: !consent || busy }">{{ t('bk.rc.add_after') }}<input type="file" accept="image/*" capture="environment" hidden :disabled="!consent || busy" data-testid="record-after" @change="add('after', $event)" /></label>
      <span class="grow"></span>
      <span v-if="flash" class="ok small">{{ flash }}</span>
      <button class="btn small primary" :disabled="busy" data-testid="record-save" @click="save">{{ t('bk.rc.save') }}</button>
    </div>
    <div v-if="error" class="banner bad small">{{ error }}</div>
  </div>
</template>

<style scoped>
.re { display: grid; gap: 6px; }
.chk { display: flex; gap: 6px; align-items: center; font-size: 12.5px; }
.chk input { width: auto; }
.ph { display: flex; gap: 6px; flex-wrap: wrap; }
figure { margin: 0; width: 72px; }
figure img, .ph-x { width: 72px; height: 72px; object-fit: cover; border-radius: 8px; display: block; background: #f3ece2; }
figcaption { font-size: 11px; color: var(--muted); display: flex; justify-content: space-between; }
.x { border: 0; background: none; color: var(--muted); cursor: pointer; padding: 0; }
.acts { display: flex; gap: 6px; align-items: center; flex-wrap: wrap; }
.grow { flex: 1; }
.dis { opacity: .5; pointer-events: none; }
.ok { color: #1f7a3f; }
</style>
