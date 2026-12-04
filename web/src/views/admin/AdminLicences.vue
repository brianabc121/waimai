<script setup lang="ts">
// Licences of service stores (执照登记, docs/SERVICE_DESIGN.md §9): what each
// country asks of each kind of store (the rules), and the stores' licences to
// check. A store whose country asks for one is in the marketplace and the
// plaza only once its licence is checked; a licence turned down says why.
import { onMounted, reactive, ref, watch } from 'vue'
import { api, blob, del, get, post } from '../../api'
import { extend, has, pick, t } from '../../i18n'
import { clockOf, type BranchLicence, type LicenceRule } from '../../service'
import '../signup/signupStrings'

extend({
  'ad.lc.hint': ['按国家给服务类店铺和快递集运商家设执照要求。要求了的，店铺提交后要平台核对，核对前不出现在商城和广场（店铺自己的页面照常接受预约）；集运商家核对前也不进“寄快递”比价页、不能卖储值。', 'Set what each country asks of service stores and parcel forwarders. Where a licence is asked for, the platform checks what the store sends; until then the store is not in the marketplace or the plaza (its own page still takes bookings); a forwarder is not in the parcel comparison and sells no stored value either.'],
  'ad.lc.tab_todo': ['待核对', 'To check'], 'ad.lc.tab_done': ['已处理', 'Done'], 'ad.lc.tab_rules': ['要求', 'Rules'],
  'ad.lc.none': ['没有要核对的执照', 'No licences to check'],
  'ad.lc.store': ['店铺', 'Store'], 'ad.lc.rule': ['要求', 'Rule'], 'ad.lc.answers': ['填写', 'Filled in'], 'ad.lc.when': ['提交时间', 'Sent'],
  'ad.lc.status': ['状态', 'Status'], 'ad.lc.photo': ['照片', 'Photo'], 'ad.lc.see': ['看照片', 'See photo'],
  'ad.lc.ok': ['通过', 'Accept'], 'ad.lc.no': ['不通过', 'Turn down'], 'ad.lc.why_ph': ['不通过的原因（店铺能看到）', 'Why (the store sees it)'],
  'ad.lc.st.pending': ['待核对', 'To check'], 'ad.lc.st.verified': ['已通过', 'Accepted'], 'ad.lc.st.rejected': ['没通过', 'Turned down'],
  'ad.lc.by': ['{name} 处理', 'By {name}'],
  'ad.lc.country': ['国家', 'Country'], 'ad.lc.industry': ['行业', 'Industry'], 'ad.lc.name': ['名称', 'Name'], 'ad.lc.name_en': ['英文名称', 'English name'],
  'ad.lc.fields': ['要填的项', 'Fields'], 'ad.lc.field_key': ['代码（英文字母）', 'Key (letters)'], 'ad.lc.field_label': ['名称', 'Label'],
  'ad.lc.add_field': ['加一项', 'Add a field'], 'ad.lc.need_photo': ['要上传照片', 'A photo is needed'],
  'ad.lc.hours': ['营业时间限制（选填）', 'Opening hours allowed (optional)'], 'ad.lc.from': ['最早开门', 'Earliest opening'], 'ad.lc.to': ['最晚关门', 'Latest closing'],
  'ad.lc.active': ['生效', 'In force'], 'ad.lc.new': ['新增要求', 'Add a rule'], 'ad.lc.save': ['保存', 'Save'], 'ad.lc.cancel': ['取消', 'Cancel'],
  'ad.lc.edit': ['编辑', 'Edit'], 'ad.lc.delete': ['删除', 'Delete'], 'ad.lc.delete_q': ['删除这条要求？店铺已提交的执照一起删除。', 'Delete this rule? What stores sent for it goes too.'],
  'ad.lc.no_rules': ['还没有要求', 'No rules yet'],
  'ad.lc.any': ['全部国家', 'Every country'], 'ad.lc.any_hint': ['填 * 表示全部国家；某国自己有这个行业的要求时，用该国的', '* means every country; a country\'s own rule for the industry takes its place'], 'ad.lc.off': ['未生效', 'Not in force'],
})

// parcel: a forwarder (快递集运, docs/PARCEL_DESIGN.md §6.1), checked before the mall and stored value
const INDUSTRIES = ['hair', 'nails', 'skin', 'massage', 'pet', 'photo', 'car', 'venue', 'fitness', 'tutor', 'service', 'parcel']
const indName = (k: string) => has('su.t.' + k) ? t('su.t.' + k) : k
const tab = ref<'todo' | 'done' | 'rules'>('todo')
const list = ref<BranchLicence[]>([]), rules = ref<LicenceRule[]>([]), error = ref(''), busy = ref(false)
async function run(f: () => Promise<unknown>) {
  error.value = ''; busy.value = true
  try { await f() } catch (e) { error.value = (e as Error).message }
  busy.value = false
}
async function load() {
  if (tab.value === 'rules') rules.value = (await get<{ rules: LicenceRule[] }>('/admin/licence-rules')).rules
  else list.value = (await get<{ licences: BranchLicence[] }>(`/admin/licences?status=${tab.value === 'todo' ? 'pending' : 'done'}`)).licences
}
onMounted(() => run(load))
watch(tab, () => { editing.value = null; void run(load) })

const photos = ref<Record<number, string>>({})
const see = (l: BranchLicence) => run(async () => { photos.value = { ...photos.value, [l.id]: await blob(`/admin/licences/${l.id}/photo`) } })
const notes = reactive<Record<number, string>>({})
const review = (l: BranchLicence, status: 'verified' | 'rejected') => run(async () => {
  await post(`/admin/licences/${l.id}/review`, { status, note: (notes[l.id] ?? '').trim() })
  await load()
})
const answerLines = (l: BranchLicence) => (l.rule?.fields ?? []).map(f => `${pick(f.label, f.label_en)}：${l.answers[f.key] ?? ''}`)

// rules
type RuleForm = { id: number; country_code: string; industry: string; name: string; name_en: string; fields: { key: string; label: string; label_en: string }[]; photo: boolean; hours: boolean; from: string; to: string; active: boolean }
const editing = ref<RuleForm | null>(null)
const minutes = (s: string) => { const [h, m] = s.split(':').map(Number); return (h || 0) * 60 + (m || 0) }
function edit(r: LicenceRule | null) {
  editing.value = r ? {
    id: r.id, country_code: r.country_code, industry: r.industry, name: r.name, name_en: r.name_en, fields: r.fields.map(f => ({ ...f })), photo: r.photo,
    hours: r.open_from !== null, from: clockOf(r.open_from ?? 420), to: clockOf(r.open_to ?? 1350), active: r.active,
  } : { id: 0, country_code: '', industry: 'massage', name: '', name_en: '', fields: [{ key: 'number', label: '执照号', label_en: 'Licence number' }], photo: true, hours: false, from: '07:00', to: '22:30', active: true }
}
const saveRule = () => run(async () => {
  const f = editing.value!
  const body = { country_code: f.country_code, industry: f.industry, name: f.name, name_en: f.name_en, photo: f.photo, active: f.active,
    fields: f.fields.filter(x => x.key.trim()), open_from: f.hours ? minutes(f.from) : null, open_to: f.hours ? minutes(f.to) : null }
  if (f.id) await api('PUT', `/admin/licence-rules/${f.id}`, body)
  else await post('/admin/licence-rules', body)
  editing.value = null
  await load()
})
const dropRule = (r: LicenceRule) => { if (confirm(t('ad.lc.delete_q'))) void run(async () => { await del(`/admin/licence-rules/${r.id}`); await load() }) }
</script>

<template>
  <div class="adm-page">
    <p class="muted small" style="margin-top:0">{{ t('ad.lc.hint') }}</p>
    <div class="row" style="gap:6px">
      <button v-for="x in (['todo', 'done', 'rules'] as const)" :key="x" class="btn small" :class="{ primary: tab === x }" :data-testid="'lc-tab-' + x" @click="tab = x">{{ t('ad.lc.tab_' + x) }}</button>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>

    <div v-if="tab !== 'rules'" class="card flush">
      <table class="data">
        <thead><tr><th>{{ t('ad.lc.store') }}</th><th>{{ t('ad.lc.rule') }}</th><th>{{ t('ad.lc.answers') }}</th><th>{{ t('ad.lc.photo') }}</th><th>{{ t('ad.lc.when') }}</th><th>{{ t('ad.lc.status') }}</th></tr></thead>
        <tbody>
          <tr v-for="l in list" :key="l.id" data-testid="lc-row" :data-id="l.id">
            <td><b>{{ l.store_name }}</b><div class="muted small">{{ l.merchant }} · {{ indName(l.industry ?? '') }}<template v-if="l.store_city"> · {{ l.store_city }}</template></div></td>
            <td>{{ l.rule ? pick(l.rule.name, l.rule.name_en) : '' }}<div class="muted small">{{ l.rule?.country_code }}</div></td>
            <td class="small"><div v-for="x in answerLines(l)" :key="x">{{ x }}</div></td>
            <td><template v-if="l.has_photo"><a v-if="photos[l.id]" :href="photos[l.id]" target="_blank" rel="noopener"><img :src="photos[l.id]" alt="" class="lc-img" /></a>
              <button v-else class="btn small" data-testid="lc-see" @click="see(l)">{{ t('ad.lc.see') }}</button></template><span v-else class="muted">—</span></td>
            <td class="small">{{ new Date(l.submitted_at).toLocaleString() }}</td>
            <td>
              <template v-if="l.status === 'pending'">
                <div class="row" style="gap:4px"><button class="btn small primary" :disabled="busy" data-testid="lc-ok" @click="review(l, 'verified')">{{ t('ad.lc.ok') }}</button>
                  <button class="btn small" :disabled="busy || !(notes[l.id] ?? '').trim()" data-testid="lc-no" @click="review(l, 'rejected')">{{ t('ad.lc.no') }}</button></div>
                <input v-model="notes[l.id]" maxlength="300" :placeholder="t('ad.lc.why_ph')" data-testid="lc-note" style="margin-top:4px" />
              </template>
              <template v-else><span class="tag" :class="l.status === 'verified' ? 'ok' : 'warn'">{{ t('ad.lc.st.' + l.status) }}</span>
                <div v-if="l.note" class="small">{{ l.note }}</div>
                <div v-if="l.reviewed_by" class="muted small">{{ t('ad.lc.by', { name: l.reviewed_by }) }}</div></template>
            </td>
          </tr>
          <tr v-if="!list.length"><td colspan="6" class="muted">{{ t('ad.lc.none') }}</td></tr>
        </tbody>
      </table>
    </div>

    <template v-else>
      <div class="row between"><span></span><button class="btn primary small" data-testid="lc-rule-new" @click="edit(null)">{{ t('ad.lc.new') }}</button></div>
      <div class="card flush">
        <table class="data">
          <thead><tr><th>{{ t('ad.lc.country') }}</th><th>{{ t('ad.lc.industry') }}</th><th>{{ t('ad.lc.name') }}</th><th>{{ t('ad.lc.fields') }}</th><th>{{ t('ad.lc.hours') }}</th><th></th></tr></thead>
          <tbody>
            <tr v-for="r in rules" :key="r.id" data-testid="lc-rule" :class="{ off: !r.active }">
              <td><b>{{ r.country_code === '*' ? t('ad.lc.any') : r.country_code }}</b></td><td>{{ indName(r.industry) }}</td>
              <td>{{ pick(r.name, r.name_en) }}<span v-if="!r.active" class="muted small"> · {{ t('ad.lc.off') }}</span></td>
              <td class="small">{{ r.fields.map(f => pick(f.label, f.label_en)).join('、') }}<template v-if="r.photo"> · {{ t('ad.lc.photo') }}</template></td>
              <td class="small">{{ r.open_from !== null ? clockOf(r.open_from) + '–' + clockOf(r.open_to ?? 1440) : '—' }}</td>
              <td class="row" style="gap:4px;justify-content:flex-end"><button class="btn small" data-testid="lc-rule-edit" @click="edit(r)">{{ t('ad.lc.edit') }}</button>
                <button class="btn small" @click="dropRule(r)">{{ t('ad.lc.delete') }}</button></td>
            </tr>
            <tr v-if="!rules.length"><td colspan="6" class="muted">{{ t('ad.lc.no_rules') }}</td></tr>
          </tbody>
        </table>
      </div>
      <form v-if="editing" class="card stack" data-testid="lc-rule-form" @submit.prevent="saveRule">
        <div class="lc-grid">
          <label class="field"><span>{{ t('ad.lc.country') }}</span><input v-model="editing.country_code" maxlength="2" placeholder="SG" required style="text-transform:uppercase" data-testid="lc-rule-cc" />
            <small class="muted">{{ t('ad.lc.any_hint') }}</small></label>
          <label class="field"><span>{{ t('ad.lc.industry') }}</span><select v-model="editing.industry" data-testid="lc-rule-industry"><option v-for="k in INDUSTRIES" :key="k" :value="k">{{ indName(k) }}</option></select></label>
          <label class="field"><span>{{ t('ad.lc.name') }}</span><input v-model="editing.name" maxlength="60" required data-testid="lc-rule-name" /></label>
          <label class="field"><span>{{ t('ad.lc.name_en') }}</span><input v-model="editing.name_en" maxlength="100" /></label>
        </div>
        <div class="muted small">{{ t('ad.lc.fields') }}</div>
        <div v-for="(f, i) in editing.fields" :key="i" class="lc-field">
          <input v-model="f.key" maxlength="30" :placeholder="t('ad.lc.field_key')" />
          <input v-model="f.label" maxlength="40" :placeholder="t('ad.lc.field_label')" />
          <input v-model="f.label_en" maxlength="60" placeholder="English" />
          <button type="button" class="btn small" @click="editing.fields.splice(i, 1)">✕</button>
        </div>
        <div><button type="button" class="btn small" :disabled="editing.fields.length >= 6" @click="editing.fields.push({ key: '', label: '', label_en: '' })">+ {{ t('ad.lc.add_field') }}</button></div>
        <label class="check"><input v-model="editing.photo" type="checkbox" />{{ t('ad.lc.need_photo') }}</label>
        <label class="check"><input v-model="editing.hours" type="checkbox" />{{ t('ad.lc.hours') }}</label>
        <div v-if="editing.hours" class="row" style="gap:8px">
          <label class="field"><span>{{ t('ad.lc.from') }}</span><input v-model="editing.from" type="time" /></label>
          <label class="field"><span>{{ t('ad.lc.to') }}</span><input v-model="editing.to" type="time" /></label>
        </div>
        <label class="check"><input v-model="editing.active" type="checkbox" />{{ t('ad.lc.active') }}</label>
        <div class="row" style="justify-content:flex-end;gap:8px">
          <button type="button" class="btn" @click="editing = null">{{ t('ad.lc.cancel') }}</button>
          <button class="btn primary" :disabled="busy" data-testid="lc-rule-save">{{ t('ad.lc.save') }}</button>
        </div>
      </form>
    </template>
  </div>
</template>

<style scoped>
.lc-img { width: 72px; height: 48px; object-fit: cover; border-radius: 6px; }
.lc-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(200px, 1fr)); gap: 8px 12px; }
.lc-field { display: grid; grid-template-columns: 1fr 1fr 1fr auto; gap: 6px; }
tr.off td { opacity: .55; }
@media (max-width: 700px) { .lc-field { grid-template-columns: 1fr 1fr; } }
</style>
