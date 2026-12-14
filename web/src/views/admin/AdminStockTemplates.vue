<script setup lang="ts">
// The platform's 库存起步模板 page (docs/INVENTORY_DESIGN.md §19, the fifth
// batch): the starter sets a merchant gets the first time a store turns
// stock on, by kind of store, written in Chinese and English; and the
// switch of reading delivery notes (§9.3). What a merchant got is its own:
// a set changed here changes no merchant's stock items. Quantities are
// shown in base units and kept in thousandths.
import { computed, onMounted, ref } from 'vue'
import { ApiError, del, get, post, put } from '../../api'
import { has, t } from '../../i18n'
import { MILLI, STOCK_CLASSES, unitLabel } from '../../stock'
import { fmtDate } from './util'
import type { StarterItem, StarterSet, StockPlatform, StockTemplatesPage } from './stockAdminStrings'
import './stockAdminStrings'

const UNITS = ['g', 'kg', 'ml', 'l', 'pc']
const page = ref<StockTemplatesPage | null>(null)
const error = ref(''), done = ref(''), busy = ref(false)
const why = (e: unknown) => (e instanceof ApiError && has('ad.kc.e.' + e.code) ? t('ad.kc.e.' + e.code) : (e as Error).message)
async function load() {
  try {
    page.value = await get<StockTemplatesPage>('/admin/stock-templates')
    plat.value = { ...page.value.platform }
  } catch (e) { error.value = why(e) }
}
onMounted(load)
const typeName = (k: string) => t('ad.kc.t.' + k)
// the kinds of store in no set
const left = computed(() => (page.value?.types ?? []).filter(k => !page.value?.sets.some(s => s.types.includes(k))))

// ---- reading delivery notes
const plat = ref<StockPlatform | null>(null)
async function savePlatform() {
  if (!plat.value) return
  busy.value = true; error.value = ''; done.value = ''
  try {
    const p = await put<StockPlatform>('/admin/stock-platform', { invoice_on: plat.value.invoice_on, note_day: Number(plat.value.note_day) || 0 })
    plat.value = p; done.value = t('ad.kc.iv.saved')
  } catch (e) { error.value = why(e) } finally { busy.value = false }
}

// ---- a set: quantities in the form are base units (1.5 kg), not thousandths
interface FormPart { key: string; qty: number }
interface FormItem extends Omit<StarterItem, 'batch' | 'parts' | 'packs'> {
  packs: { zh: string; en: string; factor: number }[]; batch: number; parts: FormPart[]; stop: boolean
}
interface Form { id: number; name: string; sort: number; types: string[]; cats: StarterSet['cats']; items: FormItem[]; reasons: StarterSet['reasons'] }
const form = ref<Form | null>(null)
const num = (milli: number | undefined) => (milli ? milli / MILLI : 0)
const milli = (v: number | string) => Math.round(Number(v || 0) * MILLI)
function open(s: StarterSet | null) {
  error.value = ''; done.value = ''
  form.value = s ? {
    id: s.id, name: s.name, sort: s.sort, types: [...s.types],
    cats: s.cats.map(c => ({ ...c })),
    items: s.items.map(it => ({ ...it, packs: it.packs.map(p => ({ ...p, factor: num(p.factor) })), batch: num(it.batch),
      parts: (it.parts ?? []).map(p => ({ key: p.key, qty: num(p.qty) })), stop: !!it.stop })),
    reasons: s.reasons.map(r => ({ ...r })),
  } : { id: 0, name: '', sort: (page.value?.sets.length ?? 0) + 1, types: [], cats: [], items: [], reasons: [] }
}
// the set another kind of store is in already
const takenBy = (k: string) => page.value?.sets.find(s => s.id !== form.value?.id && s.types.includes(k))
function toggleType(k: string) {
  const f = form.value
  if (!f) return
  f.types = f.types.includes(k) ? f.types.filter(x => x !== k) : [...f.types, k]
}
const blankItem = (): FormItem => ({ key: '', class: 'raw', zh: '', en: '', cat: form.value?.cats[0]?.key ?? '', unit: 'g', packs: [], batch: 0, parts: [], stop: false })
const others = (it: FormItem) => (form.value?.items ?? []).filter(x => x !== it && x.key)
function body(f: Form) {
  return {
    name: f.name, sort: Number(f.sort) || 0, types: f.types, cats: f.cats, reasons: f.reasons,
    items: f.items.map(it => ({
      key: it.key, class: it.class, zh: it.zh, en: it.en, cat: it.cat, unit: it.unit, stop: it.stop,
      packs: it.packs.map(p => ({ zh: p.zh, en: p.en, factor: milli(p.factor) })),
      batch: it.class === 'semi' ? milli(it.batch) : 0,
      parts: it.class === 'semi' ? it.parts.map(p => ({ key: p.key, qty: milli(p.qty) })) : [],
    })),
  }
}
async function save() {
  const f = form.value
  if (!f) return
  busy.value = true; error.value = ''
  try {
    if (f.id) await put(`/admin/stock-templates/${f.id}`, body(f))
    else await post('/admin/stock-templates', body(f))
    form.value = null; done.value = t('ad.kc.saved', { name: f.name })
    await load()
  } catch (e) { error.value = why(e) } finally { busy.value = false }
}
async function remove(s: StarterSet) {
  if (!confirm(t('ad.kc.delete_q', { name: s.name }))) return
  busy.value = true; error.value = ''; done.value = ''
  try { await del(`/admin/stock-templates/${s.id}`); done.value = t('ad.kc.deleted'); await load() } catch (e) { error.value = why(e) } finally { busy.value = false }
}
</script>

<template>
  <div class="adm-page stack" data-testid="stt-page">
    <div v-if="error" class="banner bad" data-testid="stt-error">{{ error }}</div>
    <div v-else-if="done" class="banner ok" data-testid="stt-done">{{ done }}</div>

    <template v-if="!form">
      <div v-if="plat" class="card stack" data-testid="stt-invoice">
        <div class="row between"><h2 style="margin:0">{{ t('ad.kc.iv.title') }}</h2>
          <router-link class="small" to="/admin/ai-usage?feature=stock_invoice&range=30d">{{ t('ad.kc.iv.usage') }}</router-link></div>
        <p class="small muted" style="margin:0">{{ t('ad.kc.iv.hint') }}</p>
        <div class="row wrap" style="gap:16px;align-items:center">
          <label class="row" style="gap:6px">{{ t('ad.kc.iv.on') }}
            <input v-model="plat.invoice_on" type="checkbox" class="switch" data-testid="stt-invoice-on" /></label>
          <label class="row" style="gap:6px">{{ t('ad.kc.iv.day') }}
            <input v-model.number="plat.note_day" type="number" min="0" max="500" class="num" data-testid="stt-invoice-day" /> {{ t('ad.kc.iv.day_unit') }}</label>
          <button class="btn primary small" :disabled="busy" data-testid="stt-invoice-save" @click="savePlatform">{{ t('ad.kc.iv.save') }}</button>
        </div>
        <div v-if="!plat.line" class="banner warn small" data-testid="stt-noline">{{ t('ad.kc.iv.noline') }} <router-link to="/admin/ai-relays">→</router-link></div>
      </div>

      <div class="card stack">
        <div class="row between wrap" style="gap:10px"><h2 style="margin:0">{{ t('ad.kc.nav') }}</h2>
          <button class="btn primary" data-testid="stt-new" @click="open(null)">＋ {{ t('ad.kc.new') }}</button></div>
        <p class="small muted" style="margin:0">{{ t('ad.kc.hint') }}</p>
        <div v-for="s in page?.sets ?? []" :key="s.id" class="setrow" :data-set="s.name">
          <div class="grow">
            <div><b>{{ s.name }}</b> <span class="small muted">{{ t('ad.kc.used', { n: s.used }) }} · {{ t('ad.kc.updated', { at: fmtDate(s.updated_at) }) }}</span></div>
            <div class="chips"><span v-for="k in s.types" :key="k" class="ox-pill plain" :data-type="k">{{ typeName(k) }}</span>
              <span v-if="!s.types.length" class="small muted">{{ t('ad.kc.no_types') }}</span></div>
            <div class="small muted">{{ t('ad.kc.counts', { c: s.cats.length, i: s.items.length, r: s.reasons.length }) }}</div>
            <div class="small names">{{ s.items.map(i => i.zh).join('、') }}</div>
          </div>
          <div class="acts">
            <button class="btn small" data-act="edit" @click="open(s)">{{ t('ad.kc.edit') }}</button>
            <button class="btn small danger" :disabled="busy" data-act="delete" @click="remove(s)">{{ t('ad.kc.delete') }}</button>
          </div>
        </div>
        <p v-if="page && !page.sets.length" class="muted">{{ t('ad.kc.none') }}</p>
        <p v-if="left.length" class="small muted" data-testid="stt-left">{{ t('ad.kc.left', { list: left.map(typeName).join('、') }) }}</p>
      </div>
    </template>

    <form v-else class="card stack" data-testid="stt-form" @submit.prevent="save">
      <div class="row between wrap" style="gap:8px">
        <button type="button" class="btn small link" @click="form = null">{{ t('ad.kc.back') }}</button>
        <button class="btn primary" :disabled="busy" data-testid="stt-save">{{ t('ad.kc.save') }}</button>
      </div>
      <div class="row wrap" style="gap:10px">
        <label class="fld grow"><small>{{ t('ad.kc.name') }}</small><input v-model="form.name" maxlength="40" required data-testid="stt-name" /></label>
        <label class="fld" style="width:100px"><small>{{ t('ad.kc.sort') }}</small><input v-model.number="form.sort" type="number" min="0" max="10000" /></label>
      </div>
      <div class="stack" style="gap:4px"><small>{{ t('ad.kc.types') }}</small>
        <div class="chips">
          <button v-for="k in page?.types ?? []" :key="k" type="button" class="chip" :class="{ on: form.types.includes(k) }" :disabled="!!takenBy(k)"
            :title="takenBy(k) ? t('ad.kc.taken', { name: takenBy(k)!.name }) : ''" :data-type="k" @click="toggleType(k)">{{ typeName(k) }}</button>
        </div></div>

      <h3>{{ t('ad.kc.cats') }}</h3>
      <table class="data compact" data-testid="stt-cats">
        <thead><tr><th>{{ t('ad.kc.key') }}</th><th>{{ t('ad.kc.zh') }}</th><th>{{ t('ad.kc.en') }}</th><th></th></tr></thead>
        <tbody><tr v-for="(c, i) in form.cats" :key="i">
          <td><input v-model.trim="c.key" maxlength="24" :title="t('ad.kc.key_hint')" class="key" /></td>
          <td><input v-model="c.zh" maxlength="40" /></td><td><input v-model="c.en" maxlength="40" /></td>
          <td><button type="button" class="btn small link" @click="form.cats.splice(i, 1)">{{ t('ad.kc.remove') }}</button></td>
        </tr></tbody>
      </table>
      <div><button type="button" class="btn small" data-testid="stt-add-cat" @click="form.cats.push({ key: '', zh: '', en: '' })">{{ t('ad.kc.add_cat') }}</button></div>

      <h3>{{ t('ad.kc.items') }}</h3>
      <div v-for="(it, i) in form.items" :key="i" class="item stack" :data-item="it.key">
        <div class="row wrap" style="gap:8px">
          <label class="fld"><small>{{ t('ad.kc.key') }}</small><input v-model.trim="it.key" maxlength="24" :title="t('ad.kc.key_hint')" class="key" data-f="key" /></label>
          <label class="fld grow"><small>{{ t('ad.kc.zh') }}</small><input v-model="it.zh" maxlength="60" data-f="zh" /></label>
          <label class="fld grow"><small>{{ t('ad.kc.en') }}</small><input v-model="it.en" maxlength="60" data-f="en" /></label>
          <label class="fld"><small>{{ t('ad.kc.class') }}</small>
            <select v-model="it.class" data-f="class"><option v-for="c in STOCK_CLASSES" :key="c" :value="c">{{ t('kc.class.' + c) }}</option></select></label>
          <label class="fld"><small>{{ t('ad.kc.cat') }}</small>
            <select v-model="it.cat" data-f="cat"><option value="">{{ t('ad.kc.no_cat') }}</option>
              <option v-for="c in form.cats" :key="c.key" :value="c.key">{{ c.zh || c.key }}</option></select></label>
          <label class="fld"><small>{{ t('ad.kc.unit') }}</small>
            <select v-model="it.unit" data-f="unit"><option v-for="u in UNITS" :key="u" :value="u">{{ unitLabel(u) }}</option></select></label>
          <label class="row" style="gap:4px;align-self:end"><input v-model="it.stop" type="checkbox" /> {{ t('ad.kc.stop') }}</label>
          <button type="button" class="btn small link" style="align-self:end" @click="form.items.splice(i, 1)">{{ t('ad.kc.remove') }}</button>
        </div>
        <div class="row wrap sub" style="gap:6px"><small class="lb">{{ t('ad.kc.packs') }}</small>
          <span v-for="(p, j) in it.packs" :key="j" class="pack row" :data-pack="j">
            <input v-model="p.zh" maxlength="20" class="w5" :placeholder="t('ad.kc.zh')" /><input v-model="p.en" maxlength="20" class="w5" :placeholder="t('ad.kc.en')" />
            <span>{{ t('ad.kc.pack_is', { unit: '' }) }}</span><input v-model.number="p.factor" type="number" min="0" step="any" class="w6" /><span>{{ unitLabel(it.unit) }}</span>
            <button type="button" class="btn small link" @click="it.packs.splice(j, 1)">×</button></span>
          <button v-if="it.packs.length < 6" type="button" class="btn small" data-act="add-pack" @click="it.packs.push({ zh: '', en: '', factor: 1 })">{{ t('ad.kc.add_pack') }}</button>
        </div>
        <div v-if="it.class === 'semi'" class="row wrap sub" style="gap:6px">
          <small class="lb">{{ t('ad.kc.batch') }}</small><input v-model.number="it.batch" type="number" min="0" step="any" class="w6" data-f="batch" /><span>{{ unitLabel(it.unit) }}</span>
          <small class="lb">{{ t('ad.kc.parts') }}</small>
          <span v-for="(p, j) in it.parts" :key="j" class="pack row">
            <select v-model="p.key"><option value="">{{ t('ad.kc.pick') }}</option><option v-for="o in others(it)" :key="o.key" :value="o.key">{{ o.zh || o.key }}</option></select>
            <input v-model.number="p.qty" type="number" min="0" step="any" class="w6" /><span>{{ unitLabel(form.items.find(o => o.key === p.key)?.unit) }}</span>
            <button type="button" class="btn small link" @click="it.parts.splice(j, 1)">×</button></span>
          <button type="button" class="btn small" @click="it.parts.push({ key: '', qty: 0 })">{{ t('ad.kc.add_part') }}</button>
        </div>
      </div>
      <div><button type="button" class="btn small" data-testid="stt-add-item" @click="form.items.push(blankItem())">{{ t('ad.kc.add_item') }}</button></div>

      <h3>{{ t('ad.kc.reasons') }}</h3>
      <table class="data compact" data-testid="stt-reasons">
        <thead><tr><th>{{ t('ad.kc.zh') }}</th><th>{{ t('ad.kc.en') }}</th><th>{{ t('ad.kc.photo') }}</th><th>{{ t('ad.kc.wasted') }}</th><th></th></tr></thead>
        <tbody><tr v-for="(r, i) in form.reasons" :key="i">
          <td><input v-model="r.zh" maxlength="20" /></td><td><input v-model="r.en" maxlength="20" /></td>
          <td><input v-model="r.photo" type="checkbox" /></td><td><input v-model="r.wasted" type="checkbox" /></td>
          <td><button type="button" class="btn small link" @click="form.reasons.splice(i, 1)">{{ t('ad.kc.remove') }}</button></td>
        </tr></tbody>
      </table>
      <div><button type="button" class="btn small" data-testid="stt-add-reason" @click="form.reasons.push({ zh: '', en: '', photo: false, wasted: true })">{{ t('ad.kc.add_reason') }}</button></div>
    </form>
  </div>
</template>

<style scoped>
.setrow { display: flex; gap: 12px; align-items: flex-start; padding: 12px 0; border-top: 1px solid var(--line); }
.setrow .grow { flex: 1; min-width: 0; display: grid; gap: 4px; }
.names { color: #6f5a4b; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.acts { display: flex; gap: 6px; }
.chips { display: flex; flex-wrap: wrap; gap: 6px; }
.chip { border: 1px solid var(--line); border-radius: 999px; padding: 4px 10px; background: #fff; cursor: pointer; font-size: 13px; }
.chip.on { background: #a8322a; border-color: #a8322a; color: #fff; }
.chip:disabled { opacity: .45; cursor: not-allowed; }
.fld { display: grid; gap: 2px; align-content: start; }
.item { gap: 6px; border: 1px solid var(--line); border-radius: 10px; padding: 10px; }
.sub { align-items: center; }
.sub .lb { color: var(--muted); }
.pack { gap: 4px; align-items: center; border: 1px dashed var(--line); border-radius: 8px; padding: 2px 6px; }
.key { width: 120px; font-family: ui-monospace, monospace; }
.w5 { width: 72px; } .w6 { width: 88px; } .num { width: 80px; }
h3 { margin: 6px 0 0; font-size: 15px; }
table.compact input:not([type=checkbox]) { width: 100%; }
</style>
