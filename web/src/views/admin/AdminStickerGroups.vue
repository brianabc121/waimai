<script setup lang="ts">
// GIF categories and sticker packs (docs/STICKER_DESIGN.md §9.4): their order
// in the panels, names (with the other languages), covers and icons, the words
// over a category's grid, a time to show (festivals), whether customers see a
// pack; and the synonyms of the search (§9.5).
import { onMounted, reactive, ref } from 'vue'
import { del, get, post, put } from '../../api'
import { t } from '../../i18n'
import { LANGS } from '../../langs'
import { dateIn, dateOut, words, type AdminCat, type AdminPack } from './stickerAdmin'
import { fmtDate } from './util'

const props = defineProps<{ packs: AdminPack[]; cats: AdminCat[] }>()
const emit = defineEmits<{ changed: [] }>()
const error = ref(''), busy = ref(false)

type What = 'cat' | 'pack'
const form = reactive({ what: '' as '' | What, id: 0, name: '', status: 'on', window: false, from: '', to: '', pic: '' as string | number, customer: true, filters: '' })
function edit(what: What, g?: AdminCat | AdminPack) {
  Object.assign(form, { what, id: g?.id ?? 0, name: g?.name ?? '', status: g?.status ?? 'on', window: !!(g?.show_from || g?.show_to), from: dateIn(g?.show_from ?? null), to: dateIn(g?.show_to ?? null),
    pic: (what === 'cat' ? (g as AdminCat)?.cover_id : (g as AdminPack)?.icon_id) ?? '', customer: what === 'pack' ? (g as AdminPack)?.customer_ok ?? true : true,
    filters: what === 'cat' ? ((g as AdminCat)?.filters ?? []).join('，') : '' })
}
async function run(fn: () => Promise<unknown>) {
  busy.value = true; error.value = ''
  try { await fn(); emit('changed'); return true } catch (e) { error.value = (e as Error).message; return false } finally { busy.value = false }
}
async function save() {
  const w = form.what
  if (!w) return
  const pic = form.pic === '' ? null : Number(form.pic)
  const body: Record<string, unknown> = { name: form.name, status: form.status, show: form.window ? { from: dateOut(form.from), to: dateOut(form.to) } : { from: null, to: null } }
  if (w === 'cat') Object.assign(body, { cover_id: pic, filters: words(form.filters) })
  else Object.assign(body, { icon_id: pic, customer_ok: form.customer })
  const path = w === 'cat' ? '/admin/sticker-cats' : '/admin/sticker-packs'
  if (await run(() => form.id ? put(`${path}/${form.id}`, body) : post(path, body))) form.what = ''
}
function remove(what: What, g: AdminCat | AdminPack) {
  if (!confirm(t('ad.stk.g_del_confirm', { name: g.name }))) return
  void run(() => del(`${what === 'cat' ? '/admin/sticker-cats' : '/admin/sticker-packs'}/${g.id}`))
}
function move(what: What, i: number, by: number) {
  const ids = (what === 'cat' ? props.cats : props.packs).map(g => g.id)
  const j = i + by
  if (j < 0 || j >= ids.length) return
  ;[ids[i], ids[j]] = [ids[j], ids[i]]
  void run(() => put('/admin/sticker-order', { what, ids }))
}

// the names in the other languages
interface Tr { field: string; lang: string; text: string; status: string }
const trOpen = ref(''), trs = ref<Tr[]>([]), trEdit = reactive<Record<string, string>>({})
const others = LANGS.filter(l => l.code !== 'zh')
async function openTr(what: What, id: number) {
  const key = what + ':' + id
  if (trOpen.value === key) { trOpen.value = ''; return }
  trOpen.value = key
  const r = await get<{ translations: Tr[] }>(`/admin/sticker-translations/sticker_${what}/${id}`).catch(e => { error.value = (e as Error).message; return { translations: [] } })
  trs.value = r.translations
  for (const l of others) trEdit[l.code] = r.translations.find(x => x.field === 'name' && x.lang === l.code)?.text ?? ''
}
async function saveTr(what: What, id: number) {
  const edits = others.filter(l => (trEdit[l.code] ?? '').trim() !== (trs.value.find(x => x.lang === l.code)?.text ?? ''))
    .map(l => ({ entity: 'sticker_' + what, entity_id: id, field: 'name', lang: l.code, text: (trEdit[l.code] ?? '').trim() }))
  if (edits.length && await run(() => put(`/admin/sticker-translations/sticker_${what}/${id}`, { edits }))) trOpen.value = ''
}

// synonyms: one group a line
const syn = ref<{ id: number; words: string[]; text: string }[]>([]), synNew = ref('')
async function loadSyn() {
  const r = await get<{ items: { id: number; words: string[] }[] }>('/admin/sticker-synonyms')
  syn.value = r.items.map(x => ({ ...x, text: x.words.join('，') }))
}
onMounted(() => { void loadSyn().catch(e => { error.value = (e as Error).message }) })
async function saveSyn(g?: { id: number; text: string }) {
  const text = g ? g.text : synNew.value
  if (await run(() => g ? put(`/admin/sticker-synonyms/${g.id}`, { words: words(text) }) : post('/admin/sticker-synonyms', { words: words(text) }))) {
    if (!g) synNew.value = ''
    await loadSyn()
  }
}
const shows = (g: AdminCat | AdminPack) => g.show_from || g.show_to ? `${fmtDate(g.show_from)} – ${fmtDate(g.show_to)}` : ''
</script>

<template>
  <div class="stack" data-testid="stk-groups">
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div class="grid2">
      <div v-for="what in (['cat', 'pack'] as const)" :key="what" class="card stack">
        <div class="row between"><h2 style="margin:0">{{ t(what === 'cat' ? 'ad.stk.cats' : 'ad.stk.packs') }}</h2>
          <button class="btn small primary" :data-testid="'stk-add-' + what" @click="edit(what)">{{ t(what === 'cat' ? 'ad.stk.add_cat' : 'ad.stk.add_pack') }}</button></div>
        <p v-if="what === 'cat'" class="small muted" style="margin:0">{{ t('ad.stk.g_hot_note') }}</p>
        <form v-if="form.what === what" class="stk-gform stack" @submit.prevent="save">
          <label>{{ t('ad.stk.g_name') }}<input v-model="form.name" maxlength="30" required data-testid="stk-group-name" /></label>
          <label>{{ t(what === 'cat' ? 'ad.stk.cover_id' : 'ad.stk.icon_id') }}<input v-model="form.pic" type="number" min="1" :placeholder="t(what === 'cat' ? 'ad.stk.g_cover' : 'ad.stk.g_icon')" /></label>
          <label v-if="what === 'cat'">{{ t('ad.stk.g_filters') }}<input v-model="form.filters" /></label>
          <label v-else class="row" style="gap:6px"><input v-model="form.customer" type="checkbox" /> {{ t('ad.stk.g_customer_ok') }}</label>
          <label class="row" style="gap:6px"><input v-model="form.window" type="checkbox" /> {{ t('ad.stk.g_festival') }}</label>
          <div v-if="form.window" class="row" style="gap:6px"><input v-model="form.from" type="date" style="width:auto" /> – <input v-model="form.to" type="date" style="width:auto" /></div>
          <label>{{ t('ad.stk.ed_status') }}<select v-model="form.status"><option value="on">{{ t('ad.stk.g_on') }}</option><option value="off">{{ t('ad.stk.g_off') }}</option></select></label>
          <div class="row" style="gap:8px"><button class="btn primary" :disabled="busy" data-testid="stk-group-save">{{ t('ad.stk.ed_save') }}</button><button type="button" class="btn" @click="form.what = ''">{{ t('cancel') }}</button></div>
        </form>
        <table class="data">
          <tbody>
            <template v-for="(g, i) in (what === 'cat' ? cats : packs)" :key="g.id">
              <tr data-testid="stk-group-row" :data-id="g.id">
                <td style="width:48px"><img v-if="what === 'cat' ? (g as AdminCat).cover : (g as AdminPack).icon" :src="what === 'cat' ? (g as AdminCat).cover : (g as AdminPack).icon" alt="" class="stk-gpic" /></td>
                <td><b>{{ g.name }}</b> <span class="small muted">{{ t('ad.stk.g_count', { n: g.count }) }}</span>
                  <span v-if="g.status !== 'on'" class="tag">{{ t('ad.stk.g_off') }}</span><span v-if="(g as AdminPack).builtin" class="tag">{{ t('ad.stk.builtin') }}</span>
                  <div v-if="shows(g)" class="small muted">{{ shows(g) }}</div>
                  <div v-if="what === 'cat' && ((g as AdminCat).filters.length || (g as AdminCat).tags.length)" class="small muted">{{ ((g as AdminCat).filters.length ? (g as AdminCat).filters : (g as AdminCat).tags).join('、') }}</div></td>
                <td class="right" style="white-space:nowrap">
                  <button class="btn link small" :disabled="i === 0" @click="move(what, i, -1)">↑</button>
                  <button class="btn link small" :disabled="i === (what === 'cat' ? cats : packs).length - 1" @click="move(what, i, 1)">↓</button>
                  <button class="btn link small" @click="openTr(what, g.id)">{{ t('ad.stk.ed_trans') }}</button>
                  <button class="btn link small" @click="edit(what, g)">{{ t('ad.stk.g_edit') }}</button>
                  <button v-if="!(g as AdminPack).builtin" class="btn link small bad" :disabled="g.count > 0 && what === 'pack'" @click="remove(what, g)">{{ t('ad.stk.g_del') }}</button></td>
              </tr>
              <tr v-if="trOpen === what + ':' + g.id"><td colspan="3">
                <div class="stack" style="gap:4px">
                  <label v-for="l in others" :key="l.code" class="ase-trrow"><span class="small">{{ l.name }}</span><input v-model="trEdit[l.code]" maxlength="60" :placeholder="t('ad.stk.tr_none')" /></label>
                  <button class="btn small primary" style="justify-self:start" :disabled="busy" @click="saveTr(what, g.id)">{{ t('ad.stk.tr_save') }}</button>
                </div></td></tr>
            </template>
          </tbody>
        </table>
      </div>
    </div>
    <div class="card stack" data-testid="stk-synonyms">
      <h2 style="margin:0">{{ t('ad.stk.syn') }}</h2>
      <p class="small muted" style="margin:0">{{ t('ad.stk.syn_hint') }}</p>
      <div v-for="g in syn" :key="g.id" class="row" style="gap:6px"><input v-model="g.text" class="grow" /><button class="btn small" :disabled="busy" @click="saveSyn(g)">{{ t('ad.stk.syn_save') }}</button></div>
      <div class="row" style="gap:6px"><input v-model="synNew" class="grow" placeholder="谢谢，感谢，多谢" data-testid="stk-syn-new" /><button class="btn small primary" :disabled="busy || words(synNew).length < 2" @click="saveSyn()">{{ t('ad.stk.syn_add') }}</button></div>
    </div>
  </div>
</template>

<style>
.stk-gform { border: 1px dashed var(--line); border-radius: 10px; padding: 10px; }
.stk-gform label { display: grid; gap: 4px; }
.stk-gpic { width: 40px; height: 40px; object-fit: cover; border-radius: 8px; background: #f4f4f4; }
.ase-trrow { display: grid; grid-template-columns: 90px minmax(0, 1fr); gap: 6px; align-items: center; }
</style>
