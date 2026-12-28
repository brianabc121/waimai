<script setup lang="ts">
// The holiday calendar (docs/HELPER_DESIGN.md §12.9, 第四批下): the holidays
// the code has (the platform turns one off or says its countries) and the
// platform's own (days, hat, greeting, countries), the next to come first.
import { onMounted, reactive, ref } from 'vue'
import { del, get, post, put } from '../../api'
import { t } from '../../i18n'
import { countriesOf, daysOf, type Holiday } from './helperAdmin'

const emit = defineEmits<{ note: [text: string] }>()
const list = ref<Holiday[]>([])
const hats = ref<string[]>([])
const error = ref(''), busy = ref(false)
const boxes = reactive<Record<string, string>>({})

async function run(fn: () => Promise<unknown>, ok = '') {
  busy.value = true; error.value = ''
  try { await fn(); if (ok) emit('note', ok); await load() } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}
async function load() {
  const r = await get<{ holidays: Holiday[]; hats: string[] }>('/admin/helper/holidays')
  list.value = r.holidays; hats.value = r.hats
  for (const h of r.holidays) boxes[h.id] = h.countries.join(', ')
}
onMounted(() => { load().catch(e => { error.value = (e as Error).message }) })

const where = (cs: string[]) => cs.length ? cs.join(', ') : t('ad.fh.h.everywhere')
// a holiday of the code: off or on, its countries, or back as the code has it
const setFile = (h: Holiday, off: boolean, countries: string[] | null) =>
  run(() => put(`/admin/helper/holidays/${h.id}`, { off, countries }), t('ad.fh.a.saved'))

// the platform's own
// more: what it says in the other languages, sent back as it was
interface Form { n: number; days: string; hat: string; zh: string; en: string; more: Record<string, string>; countries: string }
const form = ref<Form | null>(null)
const edit = (h?: Holiday) => {
  form.value = h ? { n: h.n ?? 0, days: h.days.join(', '), hat: h.hat, zh: h.text.zh ?? '', en: h.text.en ?? '', more: { ...h.text }, countries: h.countries.join(', ') }
    : { n: 0, days: '', hat: 'party', zh: '', en: '', more: {}, countries: '' }
}
function save() {
  const f = form.value
  if (!f) return
  const body = { days: daysOf(f.days), hat: f.hat, text: { ...f.more, zh: f.zh, en: f.en }, countries: countriesOf(f.countries) }
  return run(async () => { await (f.n ? put(`/admin/helper/own-holidays/${f.n}`, body) : post('/admin/helper/own-holidays', body)); form.value = null }, t('ad.fh.a.saved'))
}
const drop = (h: Holiday) => { if (confirm(t('ad.fh.a.delete_q'))) void run(() => del(`/admin/helper/own-holidays/${h.n}`), t('ad.fh.a.saved')) }
</script>

<template>
  <div class="card fh-hols" data-testid="fh-holidays">
    <div class="head"><h3>{{ t('ad.fh.h.open') }}</h3>
      <button v-if="!form" class="btn small" data-testid="fh-hol-new" @click="edit()">{{ t('ad.fh.h.new') }}</button></div>
    <small class="muted">{{ t('ad.fh.h.hint') }}</small>
    <div v-if="error" class="banner bad" data-testid="fh-hol-error">{{ error }}</div>
    <div v-if="form" class="fh-form" data-testid="fh-hol-form">
      <label>{{ t('ad.fh.h.days') }}<input v-model="form.days" placeholder="06-12, 2027-03-10" data-testid="fh-hol-days" /><small class="muted">{{ t('ad.fh.h.days_hint') }}</small></label>
      <label>{{ t('ad.fh.h.hat') }}<select v-model="form.hat" class="fh-auto"><option v-for="h in hats" :key="h" :value="h">{{ t('ad.fh.h.hat.' + h) }}</option></select></label>
      <label>{{ t('ad.fh.h.greet') }} · 中文<input v-model="form.zh" maxlength="40" data-testid="fh-hol-zh" /></label>
      <label>{{ t('ad.fh.h.greet') }} · English<input v-model="form.en" maxlength="160" /></label>
      <label>{{ t('ad.fh.h.countries') }}<input v-model="form.countries" placeholder="PH" data-testid="fh-hol-countries" /></label>
      <div class="row"><button class="btn primary" :disabled="busy || !form.zh || !form.days.trim()" data-testid="fh-hol-save" @click="save">{{ t('save') }}</button>
        <button class="btn" @click="form = null">{{ t('cancel') }}</button></div>
    </div>
    <table class="data">
      <thead><tr><th>{{ t('ad.fh.h.next') }}</th><th>{{ t('ad.fh.h.greet') }}</th><th>{{ t('ad.fh.h.countries') }}</th><th></th></tr></thead>
      <tbody>
        <tr v-for="h in list" :key="h.id" :class="{ 'fh-off': h.off }" data-testid="fh-hol" :data-hol="h.id">
          <td class="nowrap">{{ h.next || t('ad.fh.h.past') }}<div class="muted small">{{ h.days.join(', ') }}</div></td>
          <td>{{ h.text.zh }}<div class="muted small">{{ h.own ? t('ad.fh.h.own') : t('ad.fh.h.file') }} · {{ t('ad.fh.h.hat.' + h.hat) }}<template v-if="h.by"> · {{ h.by }}</template></div></td>
          <td>
            <div class="row wrap">
              <input v-model="boxes[h.id]" :placeholder="t('ad.fh.h.everywhere')" :title="boxes[h.id]" class="fh-cc" :disabled="h.own" data-testid="fh-hol-cc" />
              <button v-if="!h.own" class="btn small" :disabled="busy || countriesOf(boxes[h.id] ?? '').join(', ') === h.countries.join(', ')" data-testid="fh-hol-cc-save"
                @click="setFile(h, h.off, countriesOf(boxes[h.id] ?? ''))">{{ t('save') }}</button>
            </div>
            <div v-if="h.set" class="muted small">{{ t('ad.fh.h.changed') }} · <button class="link small" @click="setFile(h, h.off, null)">{{ t('ad.fh.h.as_file', { v: where(h.file_countries) }) }}</button></div>
          </td>
          <td class="nowrap">
            <template v-if="h.own"><button class="btn small" @click="edit(h)">{{ t('edit') }}</button><button class="btn small link" data-testid="fh-hol-drop" @click="drop(h)">{{ t('delete') }}</button></template>
            <template v-else><span class="fh-chip" :class="{ down: h.off }">{{ h.off ? t('ad.fh.h.off') : t('ad.fh.h.on') }}</span>
              <button class="btn small" :data-testid="h.off ? 'fh-hol-on' : 'fh-hol-off'" @click="setFile(h, !h.off, h.set ? h.countries : null)">{{ h.off ? t('ad.fh.h.turn_on') : t('ad.fh.h.turn_off') }}</button></template>
          </td>
        </tr>
      </tbody>
    </table>
  </div>
</template>

<style>
.fh-hols { display: grid; gap: 8px; max-width: 1100px; }
.fh-hols .head { display: flex; justify-content: space-between; align-items: center; }
.fh-hols input.fh-cc { width: 220px; }
tr.fh-off td { color: var(--muted); }
</style>
