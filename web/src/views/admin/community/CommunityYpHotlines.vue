<script setup lang="ts">
// 常用电话 (docs/YELLOW_PAGES_DESIGN.md HY60, §22.7): the numbers the platform
// keeps for a country, or one city of it, shown on the directory's first
// page (the country's first). Each says where an editor checked it (the
// official page) and when; one not checked for 90 days is marked until
// someone checks it again ("核对过了"). Changing one is not checking it,
// unless the editor says so.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { ApiError } from '../../../api'
import { t } from '../../../i18n'
import { adminPlazas, type AdminPlaza } from './community'
import { adminYpHotlines, checkYpHotline, deleteYpHotline, saveYpHotline, type AdminYpHotline, type YpHotlineIn } from './ypAdmin'

const emit = defineEmits<{ changed: [] }>()
const list = ref<AdminYpHotline[]>([]), plazas = ref<AdminPlaza[]>([])
const country = ref(''), error = ref(''), note = ref(''), busy = ref(false)
const say = (e: unknown) => e instanceof ApiError ? e.message : String(e)
const blank = (): YpHotlineIn & { id: number } => ({ id: 0, country: country.value.toUpperCase(), plaza_id: 0, names: { zh: '', en: '' }, notes: { zh: '', en: '' },
  phone: '', source: '', sort: 10, checked: true })
const f = reactive(blank())
const editing = ref(false)
const cities = computed(() => plazas.value.filter(p => p.country === f.country.trim().toUpperCase()).sort((a, b) => a.name.localeCompare(b.name)))

async function load() {
  error.value = ''
  try { list.value = await adminYpHotlines(country.value.trim()) } catch (e) { error.value = say(e) }
}
let typing = 0
watch(country, () => { clearTimeout(typing); typing = window.setTimeout(() => void load(), 300) })
onMounted(async () => {
  void load()
  try { plazas.value = (await adminPlazas()).plazas } catch { plazas.value = [] }
})

function edit(h: AdminYpHotline) {
  Object.assign(f, { id: h.id, country: h.country, plaza_id: h.plaza_id ?? 0, names: { ...h.names, zh: h.names.zh ?? '', en: h.names.en ?? '' },
    notes: { ...h.notes, zh: h.notes.zh ?? '', en: h.notes.en ?? '' }, phone: h.phone, source: h.source ?? '', sort: h.sort, checked: false })
  editing.value = true
}
function add() { Object.assign(f, blank()); editing.value = true }
async function run(fn: () => Promise<unknown>, done = t('ad.yp.saved')) {
  if (busy.value) return
  busy.value = true; note.value = ''; error.value = ''
  try { await fn(); note.value = done; await load(); emit('changed') } catch (e) { error.value = say(e) } finally { busy.value = false }
}
function save() {
  const { id, ...v } = f
  void run(async () => { await saveYpHotline(id, { ...v, country: v.country.trim().toUpperCase() }); editing.value = false })
}
const check = (h: AdminYpHotline) => run(() => checkYpHotline(h.id), t('ad.yp.hl.checked_now'))
function remove(h: AdminYpHotline) {
  if (!window.confirm(t('ad.yp.hl.del_confirm', { name: h.names.zh || h.phone }))) return
  void run(() => deleteYpHotline(h.id), t('ad.yp.done'))
}
</script>

<template>
  <div class="card cyh" data-testid="cyy-hotlines">
    <p class="small muted">{{ t('ad.yp.hl.intro') }}</p>
    <div class="cyh-bar">
      <input v-model="country" class="cc" maxlength="2" :placeholder="t('ad.yp.country')" data-testid="cyh-country" />
      <button type="button" class="btn small primary" data-testid="cyh-add" @click="add">+ {{ t('ad.yp.hl.add') }}</button>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="note" class="banner ok" data-testid="cyh-note" @click="note = ''">{{ note }}</div>

    <form v-if="editing" class="cyh-form" data-testid="cyh-form" @submit.prevent="save">
      <label class="fld"><span>{{ t('ad.yp.k_country') }}</span><input v-model="f.country" maxlength="2" required class="cc" data-testid="cyh-f-cc" /></label>
      <label class="fld"><span>{{ t('ad.yp.hl.city') }}</span>
        <select v-model.number="f.plaza_id" data-testid="cyh-f-city"><option :value="0">{{ t('ad.yp.hl.whole') }}</option>
          <option v-for="p in cities" :key="p.id" :value="p.id">{{ p.name }}</option></select></label>
      <label class="fld"><span>{{ t('ad.yp.hl.name_zh') }}</span><input v-model="f.names.zh" maxlength="40" required data-testid="cyh-f-zh" /></label>
      <label class="fld"><span>{{ t('ad.yp.hl.name_en') }}</span><input v-model="f.names.en" maxlength="40" /></label>
      <label class="fld"><span>{{ t('ad.yp.hl.note_zh') }}</span><input v-model="f.notes.zh" maxlength="80" /></label>
      <label class="fld"><span>{{ t('ad.yp.hl.note_en') }}</span><input v-model="f.notes.en" maxlength="80" /></label>
      <label class="fld"><span>{{ t('ad.yp.hl.phone') }}</span><input v-model="f.phone" inputmode="tel" maxlength="26" required placeholder="+63 2 8231 1033" data-testid="cyh-f-phone" /></label>
      <label class="fld"><span>{{ t('ad.yp.cat_sort') }}</span><input v-model.number="f.sort" type="number" /></label>
      <label class="fld wide"><span>{{ t('ad.yp.hl.source') }}</span><input v-model="f.source" type="url" pattern="https?://.+" maxlength="300" placeholder="https://" data-testid="cyh-source" /></label>
      <label class="ck wide"><input v-model="f.checked" type="checkbox" :disabled="!f.id" />{{ t('ad.yp.hl.checked_box') }}</label>
      <div class="wide acts"><button class="btn small primary" :disabled="busy" data-testid="cyh-save">{{ t('ad.yp.save') }}</button>
        <button type="button" class="btn link small" @click="editing = false">{{ t('ad.yp.pf.cancel') }}</button></div>
    </form>

    <table v-if="list.length" class="cyh-table">
      <thead><tr><th>{{ t('ad.yp.k_country') }}</th><th>{{ t('ad.yp.hl.name_zh') }}</th><th>{{ t('ad.yp.hl.phone') }}</th><th>{{ t('ad.yp.hl.checked') }}</th><th></th></tr></thead>
      <tbody>
        <tr v-for="h in list" :key="h.id" :class="{ due: h.due }" data-testid="cyh-row" :data-id="h.id" :data-due="h.due ? 1 : 0">
          <td>{{ h.country }}<small>{{ h.city || t('ad.yp.hl.whole') }}</small></td>
          <td><b>{{ h.names.zh }}</b><small v-if="h.names.en">{{ h.names.en }}</small><small v-if="h.notes.zh">{{ h.notes.zh }}</small></td>
          <td class="num">{{ h.phone }}</td>
          <td>{{ h.checked_at }}<small v-if="h.due" class="hot">{{ t('ad.yp.hl.due') }}</small>
            <small v-if="h.source"><a v-if="/^https?:/i.test(h.source)" :href="h.source" target="_blank" rel="noopener noreferrer">{{ t('ad.yp.hl.source_link') }} ↗</a><template v-else>{{ h.source }}</template></small></td>
          <td class="acts">
            <button type="button" class="btn small" :class="{ primary: h.due }" :disabled="busy" data-testid="cyh-check" @click="check(h)">{{ t('ad.yp.hl.check') }}</button>
            <button type="button" class="btn small" @click="edit(h)">{{ t('ad.yp.hl.edit') }}</button>
            <button type="button" class="btn link small bad" :disabled="busy" @click="remove(h)">{{ t('ad.yp.cat_del') }}</button>
          </td>
        </tr>
      </tbody>
    </table>
    <p v-else class="muted small">{{ t('ad.yp.none') }}</p>
  </div>
</template>

<style scoped>
.cyh { display: grid; gap: 10px; }
.cyh-bar { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.cc { width: 120px; text-transform: uppercase; padding: 5px 8px; }
.cyh-form { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px 12px; padding: 12px; border: 1px solid var(--line); border-radius: 8px; background: #fffaf3; }
.fld { display: grid; gap: 4px; font-size: 13px; min-width: 0; }
.fld > span { color: var(--muted); }
.fld input, .fld select { font: inherit; padding: 5px 8px; border: 1px solid var(--line); border-radius: 6px; width: 100%; box-sizing: border-box; }
.wide { grid-column: 1 / -1; }
.ck { display: inline-flex; align-items: center; gap: 6px; font-size: 13px; }
.ck input { width: auto; }
.acts { display: flex; gap: 6px; flex-wrap: wrap; align-items: center; }
.cyh-table { width: 100%; border-collapse: collapse; font-size: 13.5px; }
.cyh-table th, .cyh-table td { padding: 8px 10px; border-bottom: 1px solid var(--line); text-align: start; vertical-align: top; }
.cyh-table th { font-weight: 600; color: var(--muted); white-space: nowrap; }
.cyh-table td small { display: block; color: var(--muted); }
.cyh-table td small.hot { color: #b42318; font-weight: 600; }
.cyh-table tr.due { background: #fff4ef; }
.cyh-table .num { font-variant-numeric: tabular-nums; white-space: nowrap; }
.bad { color: #b42318; }
@media (max-width: 720px) { .cyh-form { grid-template-columns: minmax(0, 1fr); } }
</style>
