<script setup lang="ts">
// 来源 (docs/NEWS_DESIGN.md §4.2, §6.5): the sources the stories cite, what
// they may be used for and how far they are trusted. The first batch keeps
// them by hand: nothing is fetched yet.
import { onMounted, reactive, ref } from 'vue'
import { t } from '../../../i18n'
import { countryName } from '../../../coupons'
import { deskError, deskInfo, newsSources, saveSource, SOURCE_KINDS, SOURCE_RIGHTS, SOURCE_TRUSTS, type NewsDeskInfo, type NewsSourceRow } from './newsAdmin'

const info = ref<NewsDeskInfo | null>(null)
const list = ref<NewsSourceRow[]>([])
const q = ref(''), error = ref(''), busy = ref(false), saved = ref(0)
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
</script>

<template>
  <div class="page nws" data-testid="news-sources">
    <div class="row between">
      <p class="muted small" style="margin:0">{{ t('ad.nw.s.intro') }}</p>
      <span class="row"><form @submit.prevent="load"><input v-model="q" type="search" :placeholder="t('ad.nw.s.search')" /></form>
        <button type="button" class="btn primary" data-testid="source-new" @click="edit.row = blank()">{{ t('ad.nw.s.new') }}</button></span>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <section v-if="edit.row" class="card form" data-testid="source-form">
      <label>{{ t('ad.nw.s.name') }}<input v-model="edit.row.name" maxlength="60" data-testid="source-name" /></label>
      <label>{{ t('ad.nw.s.url') }}<input v-model="edit.row.url" placeholder="https://" data-testid="source-url" /></label>
      <label>{{ t('ad.nw.s.rss') }}<input v-model="edit.row.rss" placeholder="https://" /></label>
      <label>{{ t('ad.nw.s.kind') }}<select v-model="edit.row.kind"><option v-for="k in SOURCE_KINDS" :key="k" :value="k">{{ t('ad.nw.sk.' + k) }}</option></select></label>
      <label>{{ t('ad.nw.s.country') }}<select v-model="edit.row.country"><option value="">—</option><option v-for="c in info?.countries ?? []" :key="c" :value="c">{{ countryName(c) }}</option></select></label>
      <label>{{ t('ad.nw.s.lang') }}<select v-model="edit.row.lang"><option value="">—</option><option v-for="l in LANGS" :key="l" :value="l">{{ l }}</option></select></label>
      <label>{{ t('ad.nw.s.use') }}<select v-model="edit.row.use"><option v-for="u in SOURCE_RIGHTS" :key="u" :value="u" :disabled="u === 'licensed' && !info?.can_review">{{ t('ad.nw.su.' + u) }}</option></select></label>
      <label>{{ t('ad.nw.s.trust') }}<select v-model="edit.row.trust"><option v-for="x in SOURCE_TRUSTS" :key="x" :value="x">{{ t('ad.nw.tr.' + x) }}</option></select></label>
      <label>{{ t('ad.nw.s.status') }}<select v-model="edit.row.status"><option value="ok">{{ t('ad.nw.s.on') }}</option><option value="off">{{ t('ad.nw.s.off') }}</option></select></label>
      <div class="row full"><button type="button" class="btn primary" :disabled="busy || !edit.row.name.trim()" data-testid="source-save" @click="save">{{ t('ad.nw.save_changes') }}</button>
        <button type="button" class="btn" @click="edit.row = null">{{ t('cancel') }}</button></div>
    </section>
    <div class="card tbl-wrap">
      <table class="data">
        <thead><tr><th>{{ t('ad.nw.s.name') }}</th><th>{{ t('ad.nw.s.kind') }}</th><th>{{ t('ad.nw.s.country') }}</th><th>{{ t('ad.nw.s.lang') }}</th>
          <th>{{ t('ad.nw.s.use') }}</th><th>{{ t('ad.nw.s.trust') }}</th><th>{{ t('ad.nw.s.articles') }}</th><th>{{ t('ad.nw.s.status') }}</th><th></th></tr></thead>
        <tbody>
          <tr v-for="s in list" :key="s.id" data-testid="source-row" :data-id="s.id" :class="{ off: s.status === 'off', lit: saved === s.id }">
            <td><b>{{ s.name }}</b><br /><a v-if="s.url" :href="s.url" target="_blank" rel="noopener" class="small">{{ s.url }}</a></td>
            <td>{{ t('ad.nw.sk.' + s.kind) }}</td><td>{{ s.country ? countryName(s.country) : '—' }}</td><td>{{ s.lang || '—' }}</td>
            <td>{{ t('ad.nw.su.' + s.use) }}</td><td>{{ t('ad.nw.tr.' + s.trust) }}</td><td>{{ s.articles }}</td>
            <td>{{ s.status === 'off' ? t('ad.nw.s.off') : t('ad.nw.s.on') }}</td>
            <td><button type="button" class="btn sm" @click="edit.row = { ...s }">{{ t('ad.nw.edit_row') }}</button></td>
          </tr>
          <tr v-if="!list.length"><td colspan="9" class="muted">{{ t('ad.nw.s.none') }}</td></tr>
        </tbody>
      </table>
    </div>
  </div>
</template>

<style scoped>
.nws { display: grid; gap: 12px; }
.row { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.between { justify-content: space-between; }
.form { display: grid; grid-template-columns: repeat(auto-fill, minmax(200px, 1fr)); gap: 10px; }
.form label { display: grid; gap: 4px; font-size: 13px; color: var(--muted); }
.form input, .form select { width: 100%; color: var(--ink); }
.full { grid-column: 1 / -1; }
.tbl-wrap { overflow-x: auto; padding: 0; }

table.data td { vertical-align: top; }
tr.off { opacity: .55; }
tr.lit { background: #fffbe6; }
</style>
