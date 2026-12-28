<script setup lang="ts">
// The platform's 楼盘 (docs/HOMES_DESIGN.md FY75, FY76, §23.8): the buildings
// made from the names listers give, those with most homes first; renaming
// one (its old names still find it) and merging two names of one building
// (its homes move, and its page leads to the one it is now).
import { onMounted, reactive, ref, watch } from 'vue'
import { t } from '../../../i18n'
import { ApiError } from '../../../api'
import { latest } from '../../../retry'
import { houseBuildings, mergeHouseBuilding, saveHouseBuilding, type AdminHouseBuilding } from './homesAdmin'

const list = ref<AdminHouseBuilding[]>([]), more = ref(false), error = ref(''), note = ref(''), busy = ref(false)
const f = reactive({ q: '', country: '', merged: false })
// the row being renamed or merged
const edit = reactive({ id: 0, what: '' as '' | 'name' | 'merge', name: '', alias: '', into: '' })
const fail = (e: unknown) => { error.value = e instanceof ApiError ? e.message : String(e); note.value = '' }

const turn = latest()
async function load(next = false) {
  const mine = turn.next()
  try {
    const r = await houseBuildings(f.q.trim(), f.country.trim().toUpperCase(), f.merged, next ? list.value.length : 0)
    if (!mine()) return
    list.value = next ? [...list.value, ...r.list] : r.list
    more.value = r.more
  } catch (e) { if (mine()) fail(e) }
}
let tm = 0
watch(() => [f.q, f.country, f.merged], () => { window.clearTimeout(tm); tm = window.setTimeout(() => void load(), 300) })
onMounted(() => load())
function rename(b: AdminHouseBuilding) { Object.assign(edit, { id: b.id, what: 'name', name: b.name, alias: b.alias, into: '' }) }
function merge(b: AdminHouseBuilding) { Object.assign(edit, { id: b.id, what: 'merge', name: '', alias: '', into: '' }) }
async function saveName(b: AdminHouseBuilding) {
  busy.value = true
  try { await saveHouseBuilding(b.id, edit.name.trim(), edit.alias.trim()); edit.id = 0; note.value = t('ad.fy.bd.saved'); error.value = ''; await load() } catch (e) { fail(e) }
  busy.value = false
}
async function doMerge(b: AdminHouseBuilding) {
  const code = edit.into.trim().toUpperCase()
  busy.value = true
  try {
    const to = (await houseBuildings(code, b.country, false)).list.find(x => x.code === code)
    if (!to) { error.value = t('ad.fy.bd.no_code'); busy.value = false; return }
    if (!confirm(t('ad.fy.bd.merge_q', { a: b.name, b: to.name }))) { busy.value = false; return }
    await mergeHouseBuilding(b.id, to.id)
    edit.id = 0; note.value = t('ad.fy.bd.done'); error.value = ''
    await load()
  } catch (e) { fail(e) }
  busy.value = false
}
const fmt = (iso: string) => new Date(iso).toLocaleDateString()
</script>

<template>
  <div class="cyb" data-testid="cyh-buildings">
    <p class="muted small" style="margin:0">{{ t('ad.fy.bd.intro') }}</p>
    <div class="cyb-bar">
      <input v-model="f.q" type="search" maxlength="80" :placeholder="t('ad.fy.bd.q')" data-testid="cyb-q" />
      <input v-model="f.country" class="cc" maxlength="2" :placeholder="t('ad.fy.country')" />
      <label class="small"><input v-model="f.merged" type="checkbox" /> {{ t('ad.fy.bd.show_merged') }}</label>
    </div>
    <div v-if="error" class="banner bad" data-testid="cyb-error">{{ error }}</div>
    <div v-if="note" class="banner ok" data-testid="cyb-note" @click="note = ''">{{ note }}</div>
    <div class="card cyb-list">
      <div v-if="!list.length" class="muted small none">{{ t('ad.fy.bd.none') }}</div>
      <table v-else class="cyb-table">
        <thead><tr><th>{{ t('ad.fy.bd.c_name') }}</th><th>{{ t('ad.fy.bd.c_where') }}</th><th>{{ t('ad.fy.bd.c_homes') }}</th><th></th></tr></thead>
        <tbody>
          <tr v-for="b in list" :key="b.id" data-testid="cyb-row" :data-code="b.code" :data-merged="b.merged_into ?? ''">
            <td><b>{{ b.name }}</b><small v-if="b.alias">{{ b.alias }}</small><small>{{ b.code }} · {{ fmt(b.created_at) }}</small>
              <small v-if="b.merged_into" class="hot">{{ t('ad.fy.bd.merged', { code: b.merged_into }) }}</small></td>
            <td><small>{{ [b.area, b.country].filter(Boolean).join(' · ') }}</small><small>{{ b.lat.toFixed(4) }}, {{ b.lng.toFixed(4) }}</small></td>
            <td>{{ b.live }} / {{ b.homes }}</td>
            <td class="acts">
              <template v-if="edit.id === b.id && edit.what === 'name'">
                <input v-model="edit.name" maxlength="80" :placeholder="t('ad.fy.bd.name')" data-testid="cyb-name" />
                <input v-model="edit.alias" maxlength="80" :placeholder="t('ad.fy.bd.alias')" data-testid="cyb-alias" />
                <button type="button" class="btn small primary" :disabled="busy || !edit.name.trim()" data-testid="cyb-name-save" @click="saveName(b)">{{ t('ad.fy.bd.save') }}</button>
                <button type="button" class="btn small" @click="edit.id = 0">{{ t('ad.fy.bd.cancel') }}</button>
              </template>
              <template v-else-if="edit.id === b.id && edit.what === 'merge'">
                <input v-model="edit.into" maxlength="8" class="code" :placeholder="t('ad.fy.bd.merge_ph')" data-testid="cyb-into" />
                <button type="button" class="btn small primary" :disabled="busy || edit.into.trim().length !== 8" data-testid="cyb-merge-go" @click="doMerge(b)">{{ t('ad.fy.bd.merge_go') }}</button>
                <button type="button" class="btn small" @click="edit.id = 0">{{ t('ad.fy.bd.cancel') }}</button>
              </template>
              <template v-else>
                <a class="btn small" :href="`/homes/b/${b.code}`" target="_blank" rel="noopener">{{ t('ad.fy.bd.open') }}</a>
                <template v-if="!b.merged_into">
                  <button type="button" class="btn small" data-testid="cyb-rename" @click="rename(b)">{{ t('ad.fy.bd.rename') }}</button>
                  <button type="button" class="btn small" data-testid="cyb-merge" @click="merge(b)">{{ t('ad.fy.bd.merge') }}</button>
                </template>
              </template>
            </td>
          </tr>
        </tbody>
      </table>
      <button v-if="more" type="button" class="btn link small more" @click="load(true)">{{ t('ad.fy.more') }}</button>
    </div>
  </div>
</template>

<style scoped>
.cyb { display: grid; gap: 12px; }
.cyb-bar { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.cyb-bar input { flex: 1 1 220px; max-width: 360px; padding: 6px 8px; }
.cyb-bar input.cc { flex: 0 0 120px; text-transform: uppercase; }
.cyb-list { padding: 0; overflow-x: auto; }
.none { padding: 24px; text-align: center; }
.more { margin: 8px 10px; }
.cyb-table { width: 100%; border-collapse: collapse; font-size: 13.5px; }
.cyb-table th, .cyb-table td { padding: 8px 10px; border-bottom: 1px solid var(--line); text-align: start; vertical-align: top; }
.cyb-table th { font-weight: 600; color: var(--muted); white-space: nowrap; }
.cyb-table td small { display: block; color: var(--muted); }
.cyb-table td small.hot { color: #b42318; font-weight: 600; }
.acts { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; }
.acts input { padding: 4px 6px; width: 160px; }
.acts input.code { width: 110px; text-transform: uppercase; }
</style>
