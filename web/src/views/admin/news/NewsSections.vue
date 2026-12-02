<script setup lang="ts">
// 栏目 (docs/NEWS_DESIGN.md §6.6): the sections of the news channel, their
// order, their comments by default, whether they need a review and where
// they are shown. The name is written in Chinese; "多语言" opens the others.
import { onMounted, reactive, ref } from 'vue'
import { t } from '../../../i18n'
import { deskError, deskInfo, MODES, newsSections, saveSection, type NewsDeskInfo, type NewsSection } from './newsAdmin'

const info = ref<NewsDeskInfo | null>(null)
const list = ref<NewsSection[]>([])
const error = ref(''), busy = ref(false)
const edit = reactive<{ row: NewsSection | null; langs: boolean; countries: string }>({ row: null, langs: false, countries: '' })
const LANGS = ['en', 'zh-Hant', 'th', 'vi', 'fr', 'ar', 'es', 'ru', 'ja', 'my', 'km']

async function load() {
  try { list.value = await newsSections() } catch (e) { error.value = deskError(e) }
}
onMounted(async () => {
  try { info.value = await deskInfo() } catch (e) { error.value = deskError(e) }
  await load()
})
function open(s?: NewsSection) {
  const next = Math.max(0, ...list.value.map(x => x.sort)) + 10
  edit.row = s ? { ...s, names: { ...s.names }, countries: [...s.countries] }
    : { id: 0, code: '', name: '', names: {}, sort: next, scope: 'country', alert: false, comment_mode: 'open', review: false, in_feed: true, countries: [], active: true }
  edit.countries = edit.row.countries.join(' ')
  edit.langs = false
}
async function save() {
  const r = edit.row
  if (!r) return
  r.countries = edit.countries.split(/[\s,，]+/).map(c => c.trim().toUpperCase()).filter(c => /^[A-Z]{2}$/.test(c))
  busy.value = true; error.value = ''
  try { await saveSection(r); edit.row = null; await load() } catch (e) { error.value = deskError(e) }
  busy.value = false
}
</script>

<template>
  <div class="page nwx" data-testid="news-sections">
    <div class="row between">
      <p class="muted small" style="margin:0">{{ t('ad.nw.x.intro') }}</p>
      <button v-if="info?.can_review" type="button" class="btn primary" data-testid="section-new" @click="open()">{{ t('ad.nw.x.new') }}</button>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <section v-if="edit.row" class="card form" data-testid="section-form">
      <label>{{ t('ad.nw.x.name') }}<input v-model="edit.row.name" maxlength="12" data-testid="section-name" /></label>
      <label>{{ t('ad.nw.x.code') }}<input v-model="edit.row.code" maxlength="31" placeholder="local" data-testid="section-code" /></label>
      <label>{{ t('ad.nw.x.sort') }}<input v-model.number="edit.row.sort" type="number" /></label>
      <label>{{ t('ad.nw.x.scope') }}<select v-model="edit.row.scope"><option value="country">{{ t('ad.nw.sc.country') }}</option><option value="global">{{ t('ad.nw.sc.global') }}</option></select></label>
      <label>{{ t('ad.nw.x.mode') }}<select v-model="edit.row.comment_mode"><option v-for="m in MODES" :key="m" :value="m">{{ t('ad.nw.mode.' + m) }}</option></select></label>
      <label class="wide">{{ t('ad.nw.x.countries') }}<input v-model="edit.countries" placeholder="PH SG MY" /></label>
      <div class="chks full">
        <label><input v-model="edit.row.alert" type="checkbox" /> {{ t('ad.nw.x.alert') }}</label>
        <label><input v-model="edit.row.review" type="checkbox" /> {{ t('ad.nw.x.review') }}</label>
        <label><input v-model="edit.row.in_feed" type="checkbox" /> {{ t('ad.nw.x.in_feed') }}</label>
        <label><input v-model="edit.row.active" type="checkbox" /> {{ t('ad.nw.x.active') }}</label>
        <button type="button" class="btn sm" @click="edit.langs = !edit.langs">{{ t('ad.nw.x.names') }}</button>
      </div>
      <div v-if="edit.langs" class="langs full">
        <label v-for="l in LANGS" :key="l">{{ l }}<input v-model="edit.row.names[l]" maxlength="30" /></label>
      </div>
      <div class="row full"><button type="button" class="btn primary" :disabled="busy || !edit.row.name.trim() || !edit.row.code.trim()" data-testid="section-save" @click="save">{{ t('ad.nw.save_changes') }}</button>
        <button type="button" class="btn" @click="edit.row = null">{{ t('cancel') }}</button></div>
    </section>
    <div class="card tbl-wrap">
      <table class="data">
        <thead><tr><th>{{ t('ad.nw.x.sort') }}</th><th>{{ t('ad.nw.x.name') }}</th><th>{{ t('ad.nw.x.code') }}</th><th>{{ t('ad.nw.x.scope') }}</th><th>{{ t('ad.nw.x.mode') }}</th>
          <th>{{ t('ad.nw.x.review') }}</th><th>{{ t('ad.nw.x.in_feed') }}</th><th>{{ t('ad.nw.x.articles') }}</th><th></th></tr></thead>
        <tbody>
          <tr v-for="s in list" :key="s.id" data-testid="section-row" :data-code="s.code" :class="{ off: !s.active }">
            <td>{{ s.sort }}</td><td><b :class="{ alert: s.alert }">{{ s.name }}</b><small v-if="s.countries.length" class="muted"> {{ s.countries.join(' ') }}</small></td>
            <td><code>{{ s.code }}</code></td><td>{{ t('ad.nw.sc.' + s.scope) }}</td><td>{{ t('ad.nw.mode.' + s.comment_mode) }}</td>
            <td>{{ s.review || s.alert ? '✓' : '' }}</td><td>{{ s.in_feed ? '✓' : '' }}</td><td>{{ s.articles ?? 0 }}</td>
            <td><button v-if="info?.can_review" type="button" class="btn sm" @click="open(s)">{{ t('ad.nw.edit_row') }}</button></td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>
</template>

<style scoped>
.nwx { display: grid; gap: 12px; }
.row { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.between { justify-content: space-between; }
.form { display: grid; grid-template-columns: repeat(auto-fill, minmax(180px, 1fr)); gap: 10px; }
.form label { display: grid; gap: 4px; font-size: 13px; color: var(--muted); }
.form input, .form select { width: 100%; color: var(--ink); }
.form .wide { grid-column: span 2; }
.full { grid-column: 1 / -1; }
.chks { display: flex; flex-wrap: wrap; gap: 14px; align-items: center; }
.chks label { display: inline-flex; gap: 4px; align-items: center; color: var(--ink); }
.langs { display: grid; grid-template-columns: repeat(auto-fill, minmax(150px, 1fr)); gap: 8px; }
.tbl-wrap { overflow-x: auto; padding: 0; }

tr.off { opacity: .55; }
.alert { color: #7a5200; background: #fbe7a6; border-radius: 4px; padding: 0 4px; }
</style>
