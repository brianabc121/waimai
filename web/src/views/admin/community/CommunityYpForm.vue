<script setup lang="ts">
// The platform lists an entry itself, or changes one it listed
// (docs/YELLOW_PAGES_DESIGN.md HY17, HY61, §22.7): a consulate, a government
// office (the categories only the platform lists), a hospital; 平台核实 and
// out at once. One page: its kind and category, its name and numbers (the
// editor checked them against the official site), where it is on the map
// (typed as "lat, lng" or picked), its hours, languages, price line and
// about; why, for the record. The server checks it all again.
import { computed, defineAsyncComponent, reactive, ref, watch } from 'vue'
import { ApiError } from '../../../api'
import { t } from '../../../i18n'
import { HIRE_LANGS } from '../../../jobs'
import { parseLatLng } from '../../../maps'
import type { Picked } from '../../../picked'
import { YP_LANGS_MAX, YP_MESSENGERS, YP_VISIT_KMS, catName, langNameYp, type YpCategory, type YpHours } from '../../../yp'
import { nextSpan, shownSpan } from '../../../ypSpans'
import { createAdminYp, editAdminYp, type AdminYpEntryIn, type AdminYpPage } from './ypAdmin'

const PlaceDesk = defineAsyncComponent(() => import('../../PlaceDesk.vue'))

const props = defineProps<{ cats: YpCategory[]; entry?: AdminYpPage | null }>()
const emit = defineEmits<{ saved: [id: number]; close: [] }>()

const day = (): [string, string][] => [['09:00', '17:00']]
const week = () => Array.from({ length: 7 }, (_, i) => i < 5 ? day() : [])
const e = props.entry
const f = reactive({
  kind: (e?.kind === 'business' ? 'business' : 'org') as AdminYpEntryIn['kind'],
  category: e?.category?.slug ?? '', extra: [...(e?.extra ?? []), '', ''].slice(0, 2),
  name: e?.name ?? '', tagline: e?.tagline ?? '', intro: e?.intro ?? '', website: e?.website ?? '',
  phones: [e?.phones[0]?.n ?? '', e?.phones[1]?.n ?? ''],
  messengers: { ...Object.fromEntries(YP_MESSENGERS.map(k => [k, ''])), ...(e?.messengers ?? {}) } as Record<string, string>,
  place_mode: (e?.place_mode ?? 'shop') as AdminYpEntryIn['place_mode'], address: e?.address ?? '',
  at: e ? `${e.lat.toFixed(6)}, ${e.lng.toFixed(6)}` : '', visit_km: e?.visit_km ?? 0,
  hours: (e ? (e.hours.mode === 'week' ? { mode: 'week', days: e.hours.days?.map(d => d.map(shownSpan)) ?? week() } : { mode: e.hours.mode, days: week() }) : { mode: 'week', days: week() }) as YpHours,
  langs: [...(e?.langs ?? ['zh', 'en'])], price_note: e?.price_note ?? '', note: '',
})
const busy = ref(false), error = ref(''), picking = ref(false)
// what the platform may list: any category but those never listed, of the kind
const subsOf = (c: YpCategory) => (c.subs ?? []).filter(s => s.mode !== 'banned' && s.kinds.includes(f.kind))
const tops = computed(() => props.cats.filter(c => subsOf(c).length))
const allSubs = computed(() => props.cats.flatMap(c => subsOf(c)))
watch(() => f.kind, () => {
  if (f.category && !allSubs.value.some(s => s.slug === f.category)) f.category = ''
  f.extra = f.extra.map(x => allSubs.value.some(s => s.slug === x) ? x : '')
})
const at = computed(() => parseLatLng(f.at))
function picked(p: Picked) {
  f.at = `${p.lat.toFixed(6)}, ${p.lng.toFixed(6)}`
  if (f.place_mode === 'shop' && !f.address.trim()) f.address = p.address || p.name
  picking.value = false
}
function toggleLang(l: string) {
  f.langs = f.langs.includes(l) ? f.langs.filter(x => x !== l) : f.langs.length < YP_LANGS_MAX ? [...f.langs, l] : f.langs
}
function dayOpen(i: number, on: boolean) { if (f.hours.days) f.hours.days[i] = on ? day() : [] }
function sameEvery() { const d = f.hours.days?.[0] ?? []; f.hours.days = Array.from({ length: 7 }, (_, i) => i < 5 ? d.map(s => [s[0], s[1]] as [string, string]) : f.hours.days?.[i] ?? []) }

async function save() {
  if (busy.value) return
  error.value = ''
  const p = at.value
  if (!p) { error.value = t('ad.yp.pf.at_bad'); return }
  const v: AdminYpEntryIn = {
    kind: f.kind, category: f.category, extra: f.extra.filter(x => x && x !== f.category), name: f.name.trim(), tagline: f.tagline.trim(),
    intro: f.intro.trim(), phones: f.phones.map(x => x.trim()).filter(Boolean),
    messengers: Object.fromEntries(Object.entries(f.messengers).filter(([, x]) => x.trim()).map(([k, x]) => [k, x.trim()])),
    website: f.website.trim(), place_mode: f.place_mode, address: f.place_mode === 'shop' ? f.address.trim() : '', at: [p[0], p[1]],
    visit_km: f.place_mode === 'visit' ? f.visit_km : 0, hours: f.hours.mode === 'week' ? { mode: 'week', days: f.hours.days } : { mode: f.hours.mode },
    langs: f.langs, price_note: f.price_note.trim(), note: f.note.trim(),
  }
  busy.value = true
  try {
    const r = props.entry ? await editAdminYp(props.entry.id, v) : await createAdminYp(v)
    emit('saved', r.id)
  } catch (err) { error.value = err instanceof ApiError ? err.message : String(err) } finally { busy.value = false }
}
</script>

<template>
  <form class="card cyf" data-testid="cyy-form" @submit.prevent="save">
    <div class="cyf-head"><h3>{{ entry ? t('ad.yp.pf.edit_h') : t('ad.yp.pf.new_h') }}</h3>
      <button type="button" class="btn link small" @click="emit('close')">{{ t('ad.yp.pf.cancel') }}</button></div>
    <p class="small muted">{{ t('ad.yp.pf.intro') }}</p>
    <div class="cyf-grid">
      <label class="fld"><span>{{ t('ad.yp.pf.kind') }}</span>
        <select v-model="f.kind" data-testid="cyf-kind"><option value="org">{{ t('yp.kind.org') }}</option><option value="business">{{ t('yp.kind.business') }}</option></select></label>
      <label class="fld"><span>{{ t('ad.yp.d.cat') }}</span>
        <select v-model="f.category" required data-testid="cyf-cat"><option value="">—</option>
          <optgroup v-for="c in tops" :key="c.slug" :label="catName(c)">
            <option v-for="s in subsOf(c)" :key="s.slug" :value="s.slug">{{ catName(s) }}{{ s.mode === 'platform' ? ' · ' + t('ad.yp.cm.platform') : '' }}</option></optgroup></select></label>
      <label v-for="(x, i) in f.extra" :key="i" class="fld"><span>{{ t('ad.yp.pf.extra') }} {{ i + 1 }}</span>
        <select v-model="f.extra[i]"><option value="">—</option>
          <optgroup v-for="c in tops" :key="c.slug" :label="catName(c)"><option v-for="s in subsOf(c)" :key="s.slug" :value="s.slug">{{ catName(s) }}</option></optgroup></select></label>
      <label class="fld wide"><span>{{ t('ad.yp.pf.name') }}</span><input v-model="f.name" required minlength="2" maxlength="40" data-testid="cyf-name" /></label>
      <label class="fld wide"><span>{{ t('ad.yp.pf.tagline') }}</span><input v-model="f.tagline" maxlength="30" data-testid="cyf-tagline" /></label>
      <label v-for="(x, i) in f.phones" :key="'p' + i" class="fld"><span>{{ t('ad.yp.d.phones') }} {{ i + 1 }}</span>
        <input v-model="f.phones[i]" inputmode="tel" maxlength="30" :required="i === 0" :data-testid="'cyf-phone' + i" /></label>
      <label class="fld wide"><span>{{ t('ad.yp.d.web') }}</span><input v-model="f.website" type="url" maxlength="200" placeholder="https://" /></label>
      <label v-for="k in YP_MESSENGERS" :key="k" class="fld"><span>{{ t('yp.msg.' + k) }}</span><input v-model="f.messengers[k]" maxlength="60" /></label>

      <div class="fld wide"><span>{{ t('ad.yp.pf.where') }}</span>
        <div class="seg3"><button v-for="m in (['shop', 'visit', 'online'] as const)" :key="m" type="button" :class="{ on: f.place_mode === m }" :data-pm="m" @click="f.place_mode = m">{{ t('ad.yp.pf.pm.' + m) }}</button></div></div>
      <label v-if="f.place_mode === 'shop'" class="fld wide"><span>{{ t('ad.yp.d.where') }}</span><input v-model="f.address" maxlength="200" required data-testid="cyf-address" /></label>
      <label v-if="f.place_mode === 'visit'" class="fld"><span>{{ t('ad.yp.pf.visit') }}</span>
        <select v-model.number="f.visit_km"><option v-for="k in YP_VISIT_KMS" :key="k" :value="k">{{ k ? `${k} km` : t('ad.yp.pf.visit_city') }}</option></select></label>
      <div class="fld wide"><span>{{ t('ad.yp.pf.at') }}</span>
        <div class="cyf-at"><input v-model="f.at" placeholder="14.554700, 121.024400" data-testid="cyf-at" :class="{ bad: f.at.trim() && !at }" />
          <button type="button" class="btn small" @click="picking = true">{{ t('ad.yp.pf.pick') }}</button></div>
        <small class="muted">{{ t('ad.yp.pf.at_note') }}</small></div>

      <div class="fld wide"><span>{{ t('yp.hours') }}</span>
        <div class="seg3"><button v-for="k in (['week', '24h', 'ask', 'none'] as const)" :key="k" type="button" :class="{ on: f.hours.mode === k }" :data-hm="k" @click="f.hours.mode = k">{{ t('yp.f.hm.' + k) }}</button></div>
        <template v-if="f.hours.mode === 'week' && f.hours.days">
          <div v-for="(d, i) in f.hours.days" :key="i" class="hrow">
            <label class="ck"><input type="checkbox" :checked="d.length > 0" @change="dayOpen(i, ($event.target as HTMLInputElement).checked)" />{{ t('yp.day.' + i) }}</label>
            <div v-if="d.length" class="spans">
              <div v-for="(s, j) in d" :key="j" class="span" data-testid="cyf-span"><input v-model="s[0]" type="time" /><span>–</span><input v-model="s[1]" type="time" />
                <button v-if="d.length > 1" type="button" class="btn link small" :aria-label="t('yp.f.span_del')" @click="d.splice(j, 1)">×</button></div>
              <button v-if="d.length < 3" type="button" class="btn link small" data-testid="cyf-span-add" @click="d.push(nextSpan(d))">＋ {{ t('yp.f.span_add') }}</button>
            </div>
          </div>
          <button type="button" class="btn small" @click="sameEvery">{{ t('ad.yp.pf.same_week') }}</button>
        </template></div>
      <div class="fld wide"><span>{{ t('ad.yp.pf.langs') }}</span>
        <div class="chips"><button v-for="l in HIRE_LANGS" :key="l" type="button" :class="{ on: f.langs.includes(l) }" :data-lang="l" @click="toggleLang(l)">{{ langNameYp(l) }}</button></div></div>
      <label class="fld wide"><span>{{ t('ad.yp.d.price') }}</span><input v-model="f.price_note" maxlength="100" /></label>
      <label class="fld wide"><span>{{ t('ad.yp.d.intro') }}</span><textarea v-model="f.intro" rows="4" maxlength="1000"></textarea></label>
      <label class="fld wide"><span>{{ t('ad.yp.why') }}</span><input v-model="f.note" maxlength="300" :placeholder="t('ad.yp.pf.note_ph')" /></label>
    </div>
    <div v-if="error" class="banner bad" data-testid="cyf-error">{{ error }}</div>
    <div class="cyf-acts"><button class="btn primary" :disabled="busy || !f.category" data-testid="cyf-save">{{ entry ? t('ad.yp.save') : t('ad.yp.pf.create') }}</button>
      <small class="muted">{{ t('ad.yp.pf.verified') }}</small></div>

    <div v-if="picking" class="sheet-mask" @click.self="picking = false">
      <div class="sheet tall"><PlaceDesk :start="at ? { lat: at[0], lng: at[1] } : null" keepable @done="picked" @close="picking = false" /></div>
    </div>
  </form>
</template>

<style scoped>
.cyf { display: grid; gap: 10px; }
.cyf-head { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.cyf-head h3 { margin: 0; font-size: 15px; }
.cyf-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px 12px; }
.fld { display: grid; gap: 4px; align-content: start; font-size: 13px; min-width: 0; }
.fld > span { color: var(--muted); }
.fld.wide { grid-column: 1 / -1; }
.fld input, .fld select, .fld textarea { font: inherit; padding: 6px 8px; border: 1px solid var(--line); border-radius: 6px; width: 100%; box-sizing: border-box; }
.fld input.bad { border-color: #b42318; }
.seg3 { display: inline-flex; flex-wrap: wrap; gap: 6px; }
.seg3 button, .chips button { border: 1px solid var(--line); background: #fff; border-radius: 16px; padding: 3px 12px; font: inherit; font-size: 12.5px; cursor: pointer; }
.seg3 button.on, .chips button.on { background: var(--brand); border-color: var(--brand); color: #fff; }
.chips { display: flex; flex-wrap: wrap; gap: 6px; }
.cyf-at { display: flex; gap: 6px; align-items: center; }
.hrow { display: flex; align-items: flex-start; gap: 6px; }
.spans { display: grid; gap: 4px; justify-items: start; }
.span { display: flex; align-items: center; gap: 6px; }
.hrow input[type=time] { width: auto; }
.ck { display: inline-flex; align-items: center; gap: 4px; min-width: 64px; }
.ck input { width: auto; }
.cyf-acts { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
@media (max-width: 720px) { .cyf-grid { grid-template-columns: minmax(0, 1fr); } }
</style>
