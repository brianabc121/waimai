<script setup lang="ts">
// 禁寄限寄 (docs/PARCEL_DESIGN.md §6.2, effect picture 11): the platform's
// table of what may not be sent, per country (* for every country): never
// sent (no line takes them) or only on lines that take the kind (batteries,
// liquids, food…). Stores may only add to it. The check of forwarders is on
// the licences page (industry 快递集运).
import { computed, onMounted, ref } from 'vue'
import { del, get, post, put } from '../../api'
import { t } from '../../i18n'
import { goodsText, parcelErr, type ParcelRule } from '../../parcel'

const LIMITED = ['battery', 'liquid', 'powder', 'food', 'bulky', 'brand', 'medicine']
const rules = ref<ParcelRule[]>([]), error = ref(''), busy = ref(false)
const country = ref('')
async function load() {
  try { rules.value = (await get<{ rules: ParcelRule[] }>('/admin/parcel-rules')).rules } catch (e) { error.value = parcelErr(e) }
}
onMounted(load)
const countries = computed(() => [...new Set(rules.value.map(r => r.country_code))].sort((a, b) => a === '*' ? -1 : b === '*' ? 1 : a.localeCompare(b)))
const shown = computed(() => rules.value.filter(r => !country.value || r.country_code === country.value))
const ccName = (cc: string) => cc === '*' ? t('jy.a.all') : cc

const form = ref<ParcelRule | null>(null)
const blank = (): ParcelRule => ({ id: 0, country_code: country.value || '*', kind: 'ban', goods: '', name: '', name_en: '', note: '', note_en: '', sort: 0, active: true })
async function save() {
  const f = form.value!
  const body = { ...f, country_code: f.country_code.trim().toUpperCase(), goods: f.kind === 'limit' ? f.goods : '' }
  busy.value = true; error.value = ''
  try {
    if (f.id) await put(`/admin/parcel-rules/${f.id}`, body); else await post('/admin/parcel-rules', body)
    form.value = null; await load()
  } catch (e) { error.value = parcelErr(e) }
  busy.value = false
}
async function drop(r: ParcelRule) {
  if (!confirm(t('jy.a.del_ask'))) return
  try { await del(`/admin/parcel-rules/${r.id}`); await load() } catch (e) { error.value = parcelErr(e) }
}
</script>

<template>
  <div class="stack" data-testid="admin-parcel-rules">
    <div class="row between"><h2>{{ t('jy.a.title') }}</h2>
      <button class="btn primary" data-testid="pr-new" @click="form = blank()">+ {{ t('jy.a.add') }}</button></div>
    <p class="muted small">{{ t('jy.a.sub') }}</p>
    <div class="row wrap" style="gap:6px">
      <button class="btn small" :class="{ primary: !country }" @click="country = ''">{{ t('jy.sh.all') }}</button>
      <button v-for="c in countries" :key="c" class="btn small" :class="{ primary: country === c }" :data-cc="c" @click="country = c">{{ ccName(c) }}</button>
    </div>
    <div v-if="error" class="banner bad" @click="error = ''">{{ error }}</div>
    <div class="card flush">
      <table class="data">
        <thead><tr><th>{{ t('jy.a.country') }}</th><th>{{ t('jy.a.name') }}</th><th>{{ t('jy.a.kind') }}</th><th>{{ t('jy.a.note') }}</th><th></th></tr></thead>
        <tbody>
          <tr v-for="r in shown" :key="r.id" data-testid="pr-row" :data-name="r.name" :class="{ off: !r.active }">
            <td>{{ ccName(r.country_code) }}</td>
            <td><b>{{ r.name }}</b><div v-if="r.name_en" class="muted small">{{ r.name_en }}</div></td>
            <td><span class="pill" :class="r.kind">{{ t('jy.a.k.' + r.kind) }}</span><div v-if="r.goods" class="muted small">{{ goodsText(r.goods) }}</div></td>
            <td class="small">{{ r.note }}<div v-if="r.note_en" class="muted">{{ r.note_en }}</div></td>
            <td class="right nowrap"><button class="btn small" @click="form = { ...r }">{{ t('jy.s.edit') }}</button>
              <button class="btn small" data-testid="pr-del" @click="drop(r)">{{ t('jy.s.delete') }}</button></td>
          </tr>
        </tbody>
      </table>
    </div>

    <div v-if="form" class="sheet-mask" @click.self="form = null">
      <div class="sheet center" data-testid="pr-form">
        <div class="sheet-head"><b>{{ t('jy.a.title') }}</b></div>
        <div class="sheet-body">
          <div class="g2">
            <label class="field"><span>{{ t('jy.a.country') }}</span><input v-model="form.country_code" maxlength="2" style="text-transform:uppercase" data-testid="pr-cc" />
              <small class="muted">{{ t('jy.a.cc_hint') }}</small></label>
            <label class="field"><span>{{ t('jy.a.kind') }}</span><select v-model="form.kind" data-testid="pr-kind"><option value="ban">{{ t('jy.a.k.ban') }}</option><option value="limit">{{ t('jy.a.k.limit') }}</option></select></label>
          </div>
          <label v-if="form.kind === 'limit'" class="field"><span>{{ t('jy.a.goods') }}</span>
            <select v-model="form.goods" data-testid="pr-goods"><option v-for="g in LIMITED" :key="g" :value="g">{{ goodsText(g) }}</option></select></label>
          <div class="g2">
            <label class="field"><span>{{ t('jy.a.name') }}</span><input v-model="form.name" maxlength="40" data-testid="pr-name" /></label>
            <label class="field"><span>{{ t('jy.a.name_en') }}</span><input v-model="form.name_en" maxlength="80" /></label>
          </div>
          <label class="field"><span>{{ t('jy.a.note') }}</span><input v-model="form.note" maxlength="200" data-testid="pr-note" /></label>
          <label class="field"><span>{{ t('jy.a.note_en') }}</span><input v-model="form.note_en" maxlength="300" /></label>
          <div class="g2">
            <label class="field"><span>{{ t('jy.a.sort') }}</span><input v-model.number="form.sort" type="number" min="0" max="999" /></label>
            <label class="check"><input v-model="form.active" type="checkbox" />{{ t('jy.a.active') }}</label>
          </div>
          <div v-if="error" class="banner bad">{{ error }}</div>
        </div>
        <div class="sheet-foot row"><button class="btn" @click="form = null">{{ t('jy.s.cancel') }}</button><span class="grow"></span>
          <button class="btn primary" :disabled="busy || !form.name.trim() || (form.kind === 'limit' && !form.goods)" data-testid="pr-save" @click="save">{{ t('jy.s.save') }}</button></div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.pill { font-size: 12px; padding: 2px 8px; border-radius: 999px; }
.pill.ban { background: #fde8e6; color: #b42318; }
.pill.limit { background: #fdf0e0; color: #a15c07; }
tr.off { opacity: .55; }
.nowrap { white-space: nowrap; }
.g2 { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 0 12px; }
</style>
