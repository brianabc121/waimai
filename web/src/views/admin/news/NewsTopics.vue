<script setup lang="ts">
// 专题 (docs/NEWS_DESIGN.md §6.6): stories of one subject strung together,
// like "2026 年度报告怎么办". A story is put in a topic on its writing page;
// a running topic shows in the channel, and its page is indexed from three
// stories on.
import { onMounted, reactive, ref } from 'vue'
import { t } from '../../../i18n'
import { coverFrom, deskError, newsTopics, saveTopic, type NewsTopic } from './newsAdmin'

const list = ref<NewsTopic[]>([])
const error = ref(''), busy = ref(false), saved = ref(0), uploading = ref(false)
const edit = reactive<{ row: NewsTopic | null }>({ row: null })
const blank = (): NewsTopic => ({ id: 0, slug: '', name: '', names: {}, intro: '', cover: null, starts_on: '', ends_on: '', active: true, articles: 0 })

async function load() {
  try { list.value = await newsTopics() } catch (e) { error.value = deskError(e) }
}
onMounted(load)
function open(x?: NewsTopic) {
  edit.row = x ? { ...x, names: { ...x.names }, cover: x.cover ? { ...x.cover } : null } : blank()
}
async function pickCover(e: Event) {
  const file = (e.target as HTMLInputElement).files?.[0]
  ;(e.target as HTMLInputElement).value = ''
  if (!file || !edit.row) return
  uploading.value = true; error.value = ''
  try { edit.row.cover = await coverFrom(file, 'own', '') } catch (err) { error.value = deskError(err) }
  uploading.value = false
}
async function save() {
  const r = edit.row
  if (!r) return
  // the address checked here, as the server does (newsTopicSlugRe, at most
  // 60): the button is no form's, the box's pattern is never checked (review
  // 5b80f72 F07b-20). "-abc", "abc-" and "a--b" passed here and came back
  // from the server in its own English (review 21f1e0c F06+F07a+F07b-20).
  const slug = r.slug.trim().toLowerCase()
  if (!/^[a-z0-9]+(-[a-z0-9]+)*$/.test(slug) || slug.length > 60) { error.value = t('ad.nw.tp.slug_bad'); return }
  busy.value = true; error.value = ''
  try {
    const { id } = await saveTopic({ ...r, name: r.name.trim(), slug, intro: r.intro.trim() })
    saved.value = id; edit.row = null; await load()
  } catch (e) { error.value = deskError(e) }
  busy.value = false
}
const running = (x: NewsTopic) => {
  const today = new Date().toISOString().slice(0, 10)
  return x.active && (!x.starts_on || x.starts_on <= today) && (!x.ends_on || x.ends_on >= today)
}
</script>

<template>
  <div class="page nwt" data-testid="news-topics">
    <div class="row between">
      <p class="muted small" style="margin:0">{{ t('ad.nw.tp.intro') }}</p>
      <button type="button" class="btn primary" data-testid="topic-new" @click="open()">{{ t('ad.nw.tp.new') }}</button>
    </div>
    <div v-if="error" class="banner bad" data-testid="topics-error">{{ error }}</div>
    <section v-if="edit.row" class="card form" data-testid="topic-form">
      <label>{{ t('ad.nw.tp.name') }}<input v-model="edit.row.name" maxlength="30" data-testid="topic-name" /></label>
      <label>English<input v-model="edit.row.names.en" maxlength="60" /></label>
      <label>{{ t('ad.nw.tp.slug') }}<input v-model="edit.row.slug" maxlength="60" pattern="[a-z0-9]+(-[a-z0-9]+)*" :placeholder="t('ad.nw.tp.slug_hint')" data-testid="topic-slug" /></label>
      <label>{{ t('ad.nw.tp.starts') }}<input v-model="edit.row.starts_on" type="date" /></label>
      <label>{{ t('ad.nw.tp.ends') }}<input v-model="edit.row.ends_on" type="date" /></label>
      <label class="chk"><input v-model="edit.row.active" type="checkbox" /> {{ t('ad.nw.tp.active') }}</label>
      <label class="full">{{ t('ad.nw.tp.intro_f') }}<textarea v-model="edit.row.intro" rows="3" maxlength="300" data-testid="topic-intro"></textarea></label>
      <div class="full cv">
        <img v-if="edit.row.cover" :src="edit.row.cover.small || edit.row.cover.url" alt="" />
        <label class="btn sm">{{ t('ad.nw.cover.upload') }}<input type="file" accept="image/*" hidden data-testid="topic-cover" @change="pickCover" /></label>
        <button v-if="edit.row.cover" type="button" class="btn link sm" @click="edit.row.cover = null">{{ t('ad.nw.cover.drop') }}</button>
        <small v-if="uploading" class="muted">{{ t('ad.nw.uploading') }}</small>
      </div>
      <div class="row full"><button type="button" class="btn primary" :disabled="busy || uploading || !edit.row.name.trim() || !edit.row.slug.trim()" data-testid="topic-save" @click="save">{{ t('ad.nw.save_changes') }}</button>
        <button type="button" class="btn" @click="edit.row = null">{{ t('cancel') }}</button></div>
    </section>
    <div class="card tbl-wrap">
      <table class="data">
        <thead><tr><th></th><th>{{ t('ad.nw.tp.name') }}</th><th>{{ t('ad.nw.tp.slug') }}</th><th>{{ t('ad.nw.tp.starts') }}</th><th>{{ t('ad.nw.tp.ends') }}</th>
          <th>{{ t('ad.nw.tp.articles') }}</th><th>{{ t('ad.nw.tp.active') }}</th><th></th></tr></thead>
        <tbody>
          <tr v-for="x in list" :key="x.id" data-testid="topic-row" :data-id="x.id" :class="{ off: !running(x), lit: saved === x.id }">
            <td><img v-if="x.cover" :src="x.cover.small || x.cover.url" alt="" class="th" /></td>
            <td><b>{{ x.name }}</b><br /><small class="muted">{{ x.intro }}</small></td>
            <td><a :href="`/news/topic/${x.slug}`" target="_blank" rel="noopener">{{ x.slug }}</a></td>
            <td>{{ x.starts_on || '—' }}</td><td>{{ x.ends_on || '—' }}</td><td>{{ x.articles }}</td>
            <td>{{ x.active ? '✓' : '—' }}</td>
            <td><button type="button" class="btn sm" @click="open(x)">{{ t('ad.nw.edit_row') }}</button></td>
          </tr>
          <tr v-if="!list.length"><td colspan="8" class="muted">{{ t('ad.nw.tp.none') }}</td></tr>
        </tbody>
      </table>
    </div>
  </div>
</template>

<style scoped>
.nwt { display: grid; gap: 12px; }
.row { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.between { justify-content: space-between; }
.form { display: grid; grid-template-columns: repeat(auto-fill, minmax(200px, 1fr)); gap: 10px; }
.form label { display: grid; gap: 4px; font-size: 13px; color: var(--muted); }
.form label.chk { display: flex; align-items: center; gap: 6px; }
.form input:not([type=checkbox]), .form select, .form textarea { width: 100%; color: var(--ink); }
.full { grid-column: 1 / -1; }
.cv { display: flex; gap: 10px; align-items: center; flex-wrap: wrap; }
.cv img { width: 192px; height: 108px; object-fit: cover; border-radius: 6px; }
.th { width: 80px; height: 45px; object-fit: cover; border-radius: 4px; }
.tbl-wrap { overflow-x: auto; padding: 0; }
table.data td { vertical-align: top; }
tr.off { opacity: .55; }
tr.lit { background: #fffbe6; }
</style>
