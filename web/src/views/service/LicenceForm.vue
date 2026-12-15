<script setup lang="ts">
// The store's licences (执照登记, docs/SERVICE_DESIGN.md §9): what the
// platform asks of this kind of store in its country (the licence number,
// a photo), sent for the platform to check. Until it is checked the store is
// not in the marketplace nor the plaza; its own page still takes bookings.
import { onMounted, ref } from 'vue'
import { blob, get, put } from '../../api'
import { sendFile } from '../../directUpload'
import { pick, t } from '../../i18n'
import { shrink } from '../../photo'
import { clockOf, type LicenceNeed } from '../../service'
import './svcStrings2'

const props = defineProps<{ base: string; may: boolean }>()
const needs = ref<LicenceNeed[] | null>(null), error = ref(''), busy = ref(0), flash = ref('')
const answers = ref<Record<number, Record<string, string>>>({})
const files = ref<Record<number, File | null>>({})
const photos = ref<Record<number, string>>({})
async function load() {
  try {
    const list = (await get<{ needs: LicenceNeed[] }>(`${props.base}/licences`)).needs
    for (const n of list) answers.value[n.rule.id] = { ...(n.licence?.answers ?? {}) }
    needs.value = list
    for (const n of list) {
      if (n.licence?.has_photo && !photos.value[n.rule.id]) photos.value[n.rule.id] = await blob(`${props.base}/licences/${n.rule.id}/photo`).catch(() => '')
    }
  } catch (e) { error.value = (e as Error).message }
}
onMounted(load)
defineExpose({ needs })
function pickFile(id: number, e: Event) { files.value[id] = (e.target as HTMLInputElement).files?.[0] ?? null }
async function send(n: LicenceNeed) {
  const id = n.rule.id, ans = answers.value[id] ?? {}
  busy.value = id; error.value = ''
  try {
    const f = files.value[id]
    if (f) {
      // what is filled in goes in a header, not in the address: a licence's
      // number and its holder's name were in every access log on the way
      // (review 5b80f72 B32-9)
      const filled = Object.fromEntries(Object.entries(ans).filter(([, v]) => v.trim()))
      await sendFile(`${props.base}/licences/${id}/photo`, 'licence', new File([await shrink(f)], 'licence.jpg', { type: 'image/jpeg' }),
        { 'X-Licence-Answers': encodeURIComponent(JSON.stringify(filled)) })
      files.value[id] = null; delete photos.value[id]
    } else await put(`${props.base}/licences/${id}`, { answers: ans })
    flash.value = t('bk.lc.sent'); setTimeout(() => { flash.value = '' }, 2500)
    await load()
  } catch (e) { error.value = (e as Error).message }
  busy.value = 0
}
const tone = (s?: string) => ({ verified: 'ok', pending: 'warn', rejected: 'bad' } as Record<string, string>)[s ?? ''] ?? ''
</script>

<template>
  <div class="lf" data-testid="licence-form">
    <div v-if="error" class="banner bad" @click="error = ''">{{ error }}</div>
    <div v-if="flash" class="banner ok">{{ flash }}</div>
    <div v-if="needs && !needs.length" class="ox-panel muted" data-testid="licence-none">{{ t('bk.lc.none_needed') }}</div>
    <div v-for="n in needs ?? []" :key="n.rule.id" class="ox-panel ln" data-testid="licence-need" :data-rule="n.rule.id">
      <div class="h"><b>{{ pick(n.rule.name, n.rule.name_en) }}</b>
        <span class="ox-pill" :class="tone(n.licence?.status)" data-testid="licence-status">{{ t('bk.lc.st.' + (n.licence?.status ?? 'missing')) }}</span></div>
      <p class="muted small">{{ t('bk.lc.needed') }}</p>
      <p v-if="n.rule.open_from !== null || n.rule.open_to !== null" class="small">{{ t('bk.lc.hours', { from: clockOf(n.rule.open_from ?? 0), to: clockOf(n.rule.open_to ?? 1440) }) }}</p>
      <div v-if="n.licence?.status === 'rejected' && n.licence.note" class="banner bad small">{{ t('bk.lc.why', { note: n.licence.note }) }}</div>
      <label v-for="f in n.rule.fields" :key="f.key" class="fld">{{ pick(f.label, f.label_en) }}
        <input v-model="answers[n.rule.id][f.key]" maxlength="100" :disabled="!may" :data-testid="'licence-' + f.key" /></label>
      <div v-if="n.rule.photo" class="ph">
        <img v-if="photos[n.rule.id]" :src="photos[n.rule.id]" alt="" />
        <label class="btn small">{{ t('bk.lc.photo') }}<input type="file" accept="image/*" hidden :disabled="!may" data-testid="licence-photo" @change="pickFile(n.rule.id, $event)" /></label>
        <span v-if="files[n.rule.id]" class="small">{{ files[n.rule.id]!.name }}</span>
      </div>
      <div class="ox-acts"><span class="grow"></span>
        <button class="btn primary" :disabled="!may || busy === n.rule.id" data-testid="licence-send" @click="send(n)">{{ t('bk.lc.send') }}</button></div>
    </div>
  </div>
</template>

<style scoped>
.lf { display: grid; gap: 12px; }
.ln { display: grid; gap: 8px; }
.h { display: flex; gap: 8px; align-items: center; }
.fld { display: grid; gap: 4px; max-width: 420px; }
.ph { display: flex; gap: 8px; align-items: center; }
.ph img { width: 120px; height: 80px; object-fit: cover; border-radius: 8px; }
.grow { flex: 1; }
</style>
