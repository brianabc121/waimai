<script setup lang="ts">
// 来源 (docs/NEWS_DESIGN.md §4.2, §6.5, 效果图 09 右): the sources the
// stories cite, what they may be used for and how far they are trusted.
// Those with an RSS feed are read on their interval into the inbox: when
// it was last read, how many leads in seven days, failing for a day turns
// red. A source's licences are kept under it, with the signed paper; one
// ending within 14 days is marked.
import { onMounted, reactive, ref } from 'vue'
import { t } from '../../../i18n'
import { countryName } from '../../../coupons'
import { fmtDateTime } from '../util'
import {
  deskError, deskInfo, fetchSource, licenseFile, licenseFileURL, LICENSE_SCOPES, newsLicenses, newsSources, saveLicense, saveSource, SOURCE_KINDS,
  SOURCE_RIGHTS, SOURCE_TRUSTS, type NewsDeskInfo, type NewsLicense, type NewsSourceRow,
} from './newsAdmin'

const info = ref<NewsDeskInfo | null>(null)
const list = ref<NewsSourceRow[]>([])
const q = ref(''), error = ref(''), busy = ref(false), saved = ref(0), note = ref('')
const blank = (): NewsSourceRow => ({ id: 0, name: '', url: '', rss: '', kind: 'local', country: '', plaza_id: 0, lang: 'zh', use: 'link', trust: 'normal', every_min: 15, status: 'ok', articles: 0 })
const edit = reactive<{ row: NewsSourceRow | null }>({ row: null })

async function load() {
  try { list.value = await newsSources(q.value.trim()) } catch (e) { error.value = deskError(e) }
}
onMounted(async () => {
  try { info.value = await deskInfo() } catch (e) { error.value = deskError(e) }
  await load()
})
async function save() {
  const r = edit.row
  if (!r) return
  busy.value = true; error.value = ''
  try { const { id } = await saveSource(r); saved.value = id; edit.row = null; await load() } catch (e) { error.value = deskError(e) }
  busy.value = false
}
const LANGS = ['zh', 'en', 'tl', 'th', 'vi', 'ms', 'id', 'km', 'my', 'ja', 'ko', 'fr', 'es', 'ru', 'ar']

// "立即拉取": read the feed now, whatever its interval
const fetching = ref(0)
async function fetchNow(s: NewsSourceRow) {
  fetching.value = s.id; error.value = ''; note.value = ''
  try {
    const r = await fetchSource(s.id)
    if (r.error) error.value = `${s.name}: ${r.error}`
    else note.value = `${s.name}: ${t('ad.nw.s.fetched_n', { n: r.new })}`
    await load()
  } catch (e) { error.value = deskError(e) }
  fetching.value = 0
}
const failing = (s: NewsSourceRow) => !!s.error && s.status !== 'off'
const licWord = (s: NewsSourceRow) => !s.license_until ? t('ad.nw.s.no_license') : s.license_until === '-' ? t('ad.nw.s.no_end') : t('ad.nw.s.until', { date: s.license_until })

// a source's licences
const lic = reactive<{ src: NewsSourceRow | null; list: NewsLicense[]; row: NewsLicense | null; uploading: number }>({ src: null, list: [], row: null, uploading: 0 })
const blankLic = (s: NewsSourceRow): NewsLicense => ({
  id: 0, source_id: s.id, source: s.name, scope: 'full', starts_on: new Date().toISOString().slice(0, 10), ends_on: '', may_retitle: false, may_index: false,
  contact: '', note: '', has_file: false, usable: false, ending: false, ended: false, reposts: 0,
})
async function openLicenses(s: NewsSourceRow) {
  lic.src = s; lic.row = null; error.value = ''
  try { lic.list = await newsLicenses(s.id) } catch (e) { error.value = deskError(e) }
}
async function saveLic() {
  const r = lic.row, s = lic.src
  if (!r || !s) return
  busy.value = true; error.value = ''
  try { await saveLicense(r); lic.row = null; await openLicenses(s); await load() } catch (e) { error.value = deskError(e) }
  busy.value = false
}
async function pickFile(l: NewsLicense, e: Event) {
  const file = (e.target as HTMLInputElement).files?.[0]
  ;(e.target as HTMLInputElement).value = ''
  if (!file || !lic.src) return
  lic.uploading = l.id; error.value = ''
  try { await licenseFile(l.id, await asJPEG(file)); await openLicenses(lic.src) } catch (err) { error.value = deskError(err) }
  lic.uploading = 0
}
// the paper photographed: kept as a JPEG at most 2000 wide
async function asJPEG(file: Blob): Promise<Blob> {
  const img = new Image()
  img.src = URL.createObjectURL(file)
  try { await img.decode() } finally { setTimeout(() => URL.revokeObjectURL(img.src), 1000) }
  const s = Math.min(1, 2000 / img.naturalWidth)
  const c = document.createElement('canvas')
  c.width = Math.round(img.naturalWidth * s); c.height = Math.round(img.naturalHeight * s)
  const g = c.getContext('2d')!
  g.fillStyle = '#fff'; g.fillRect(0, 0, c.width, c.height)
  g.drawImage(img, 0, 0, c.width, c.height)
  return new Promise((done, fail) => c.toBlob(b => b ? done(b) : fail(new Error(t('ad.nw.e_picture'))), 'image/jpeg', 0.85))
}
const licState = (l: NewsLicense) => l.ended ? 'ended' : l.ending ? 'ending' : l.usable ? 'usable' : 'waiting'
</script>

<template>
  <div class="page nws" data-testid="news-sources">
    <div class="row between">
      <p class="muted small intro">{{ t('ad.nw.s.intro') }}</p>
      <span class="row"><form @submit.prevent="load"><input v-model="q" type="search" :placeholder="t('ad.nw.s.search')" /></form>
        <button type="button" class="btn primary" data-testid="source-new" @click="edit.row = blank()">{{ t('ad.nw.s.new') }}</button></span>
    </div>
    <div v-if="error" class="banner bad" data-testid="sources-error">{{ error }}</div>
    <div v-if="note" class="banner ok small" data-testid="sources-note">{{ note }}</div>
    <section v-if="edit.row" class="card form" data-testid="source-form">
      <label>{{ t('ad.nw.s.name') }}<input v-model="edit.row.name" maxlength="60" data-testid="source-name" /></label>
      <label>{{ t('ad.nw.s.url') }}<input v-model="edit.row.url" placeholder="https://" data-testid="source-url" /></label>
      <label>{{ t('ad.nw.s.rss') }}<input v-model="edit.row.rss" placeholder="https://" data-testid="source-rss" /></label>
      <label>{{ t('ad.nw.s.every') }}<input v-model.number="edit.row.every_min" type="number" min="5" max="120" /></label>
      <label>{{ t('ad.nw.s.kind') }}<select v-model="edit.row.kind"><option v-for="k in SOURCE_KINDS" :key="k" :value="k">{{ t('ad.nw.sk.' + k) }}</option></select></label>
      <label>{{ t('ad.nw.s.country') }}<select v-model="edit.row.country" data-testid="source-country"><option value="">—</option><option v-for="c in info?.countries ?? []" :key="c" :value="c">{{ countryName(c) }}</option></select></label>
      <label>{{ t('ad.nw.s.lang') }}<select v-model="edit.row.lang"><option value="">—</option><option v-for="l in LANGS" :key="l" :value="l">{{ l }}</option></select></label>
      <label>{{ t('ad.nw.s.use') }}<select v-model="edit.row.use"><option v-for="u in SOURCE_RIGHTS" :key="u" :value="u" :disabled="u === 'licensed' && !info?.can_review">{{ t('ad.nw.su.' + u) }}</option></select></label>
      <label>{{ t('ad.nw.s.trust') }}<select v-model="edit.row.trust"><option v-for="x in SOURCE_TRUSTS" :key="x" :value="x">{{ t('ad.nw.tr.' + x) }}</option></select></label>
      <label>{{ t('ad.nw.s.status') }}<select v-model="edit.row.status"><option value="ok">{{ t('ad.nw.s.on') }}</option><option value="off">{{ t('ad.nw.s.off') }}</option></select></label>
      <div class="row full"><button type="button" class="btn primary" :disabled="busy || !edit.row.name.trim()" data-testid="source-save" @click="save">{{ t('ad.nw.save_changes') }}</button>
        <button type="button" class="btn" @click="edit.row = null">{{ t('cancel') }}</button></div>
    </section>

    <section v-if="lic.src" class="card lic" data-testid="license-panel" :data-source="lic.src.id">
      <div class="row between"><b>{{ t('ad.nw.s.licenses') }} · {{ lic.src.name }}</b>
        <span class="row"><button v-if="info?.can_review" type="button" class="btn sm primary" data-testid="license-new" @click="lic.row = blankLic(lic.src)">{{ t('ad.nw.l.new') }}</button>
          <button type="button" class="btn sm" @click="lic.src = null">{{ t('close') }}</button></span></div>
      <p class="muted small">{{ t('ad.nw.l.intro') }}</p>
      <div v-if="lic.row" class="form" data-testid="license-form">
        <label>{{ t('ad.nw.l.scope') }}<select v-model="lic.row.scope" data-testid="license-scope"><option v-for="s in LICENSE_SCOPES" :key="s" :value="s">{{ t('ad.nw.l.sc.' + s) }}</option></select></label>
        <label>{{ t('ad.nw.l.starts') }}<input v-model="lic.row.starts_on" type="date" data-testid="license-starts" /></label>
        <label>{{ t('ad.nw.l.ends') }}<input v-model="lic.row.ends_on" type="date" data-testid="license-ends" /></label>
        <label>{{ t('ad.nw.l.contact') }}<input v-model="lic.row.contact" maxlength="200" /></label>
        <label class="chk"><input v-model="lic.row.may_retitle" type="checkbox" /> {{ t('ad.nw.l.retitle') }}</label>
        <label class="chk"><input v-model="lic.row.may_index" type="checkbox" /> {{ t('ad.nw.l.index') }}</label>
        <label class="full">{{ t('ad.nw.l.note') }}<input v-model="lic.row.note" maxlength="500" /></label>
        <div class="row full"><button type="button" class="btn primary" :disabled="busy || !lic.row.starts_on" data-testid="license-save" @click="saveLic">{{ t('ad.nw.save_changes') }}</button>
          <button type="button" class="btn" @click="lic.row = null">{{ t('cancel') }}</button></div>
      </div>
      <table class="data">
        <thead><tr><th>{{ t('ad.nw.l.scope') }}</th><th>{{ t('ad.nw.l.starts') }}</th><th>{{ t('ad.nw.l.ends') }}</th><th>{{ t('ad.nw.s.status') }}</th>
          <th>{{ t('ad.nw.l.file') }}</th><th></th></tr></thead>
        <tbody>
          <tr v-for="l in lic.list" :key="l.id" data-testid="license-row" :data-id="l.id" :data-state="licState(l)" :class="{ off: l.ended }">
            <td>{{ t('ad.nw.l.sc.' + l.scope) }}<br /><small class="muted">{{ [l.may_retitle ? t('ad.nw.l.retitle') : '', l.may_index ? t('ad.nw.l.index') : ''].filter(Boolean).join(' · ') }}</small></td>
            <td>{{ l.starts_on }}</td><td>{{ l.ends_on || t('ad.nw.s.no_end') }}</td>
            <td><span class="pill" :class="{ red: l.ending || l.ended }">{{ t('ad.nw.l.' + licState(l)) }}</span><br /><small class="muted">{{ t('ad.nw.l.reposts', { n: l.reposts }) }}</small></td>
            <td><a v-if="l.has_file && info?.can_review" :href="licenseFileURL(l.id)" target="_blank" rel="noopener" data-testid="license-file">{{ t('ad.nw.l.view') }}</a>
              <label v-if="info?.can_review" class="btn link sm">{{ lic.uploading === l.id ? t('ad.nw.uploading') : t('ad.nw.l.upload') }}
                <input type="file" accept="image/*" hidden data-testid="license-upload" @change="pickFile(l, $event)" /></label></td>
            <td><button v-if="info?.can_review" type="button" class="btn sm" @click="lic.row = { ...l }">{{ t('ad.nw.edit_row') }}</button></td>
          </tr>
          <tr v-if="!lic.list.length"><td colspan="6" class="muted">{{ t('ad.nw.l.none') }}</td></tr>
        </tbody>
      </table>
    </section>

    <div class="card tbl-wrap">
      <table class="data">
        <thead><tr><th>{{ t('ad.nw.s.name') }}</th><th>{{ t('ad.nw.s.kind') }}</th><th>{{ t('ad.nw.s.country') }}</th>
          <th>{{ t('ad.nw.s.use') }}</th><th>{{ t('ad.nw.s.trust') }}</th><th>{{ t('ad.nw.s.fetched') }}</th><th>{{ t('ad.nw.s.leads') }}</th>
          <th>{{ t('ad.nw.s.articles') }}</th><th>{{ t('ad.nw.s.license') }}</th><th>{{ t('ad.nw.s.status') }}</th><th></th></tr></thead>
        <tbody>
          <tr v-for="s in list" :key="s.id" data-testid="source-row" :data-id="s.id" :class="{ off: s.status === 'off', lit: saved === s.id, failing: failing(s) && s.status === 'error' }">
            <td><b>{{ s.name }}</b><br /><a v-if="s.url" :href="s.url" target="_blank" rel="noopener" class="small">{{ s.url }}</a>
              <small v-if="s.rss" class="muted rss"> · RSS</small>
              <div v-if="failing(s)" class="small bad" data-testid="source-error">{{ t('ad.nw.s.failing', { since: s.error_since ? fmtDateTime(s.error_since) : '', error: s.error ?? '' }) }}</div></td>
            <td>{{ t('ad.nw.sk.' + s.kind) }}</td><td>{{ s.country ? countryName(s.country) : '—' }}<br /><small class="muted">{{ s.lang }}</small></td>
            <td>{{ t('ad.nw.su.' + s.use) }}</td><td>{{ t('ad.nw.tr.' + s.trust) }}</td>
            <td>{{ s.fetched_at ? fmtDateTime(s.fetched_at) : '—' }}</td><td data-testid="source-leads">{{ s.leads_7d ?? 0 }}</td>
            <td>{{ s.articles }}<template v-if="s.complaints"><br /><small class="bad">{{ t('ad.nw.s.complaints') }} {{ s.complaints }}</small></template></td>
            <td><span :class="{ soon: s.license_soon }">{{ licWord(s) }}</span></td>
            <td>{{ s.status === 'off' ? t('ad.nw.s.off') : t('ad.nw.s.on') }}</td>
            <td class="acts"><button type="button" class="btn sm" @click="edit.row = { ...s }">{{ t('ad.nw.edit_row') }}</button>
              <button v-if="s.rss && s.status !== 'off'" type="button" class="btn sm" :disabled="fetching === s.id" data-testid="source-fetch" @click="fetchNow(s)">{{ t('ad.nw.s.fetch') }}</button>
              <button type="button" class="btn link sm" data-testid="source-licenses" @click="openLicenses(s)">{{ t('ad.nw.s.licenses') }}</button></td>
          </tr>
          <tr v-if="!list.length"><td colspan="11" class="muted">{{ t('ad.nw.s.none') }}</td></tr>
        </tbody>
      </table>
    </div>
  </div>
</template>

<style scoped>
.nws { display: grid; gap: 12px; }
.intro { margin: 0; max-width: 760px; }
.row { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.between { justify-content: space-between; }
.form { display: grid; grid-template-columns: repeat(auto-fill, minmax(200px, 1fr)); gap: 10px; }
.form label { display: grid; gap: 4px; font-size: 13px; color: var(--muted); }
.form label.chk { display: flex; align-items: center; gap: 6px; }
.form input:not([type=checkbox]), .form select { width: 100%; color: var(--ink); }
.full { grid-column: 1 / -1; }
.tbl-wrap { overflow-x: auto; padding: 0; }
.lic { display: grid; gap: 8px; overflow-x: auto; }
.lic p { margin: 0; }
table.data td { vertical-align: top; }
td.acts { white-space: nowrap; }
tr.off { opacity: .55; }
tr.lit { background: #fffbe6; }
tr.failing { background: #fdecea; }
.bad { color: #c62828; }
.soon { color: #b26a00; font-weight: 600; }
</style>
