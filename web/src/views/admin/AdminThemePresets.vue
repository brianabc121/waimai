<script setup lang="ts">
// A template's colour schemes on the platform (docs/STORE_THEME_DESIGN.md
// §10 "配色方案", §17.15): the template's own and those the platform
// added — how many stores use each, put away or not, renamed —; a new one
// started from one there is, its eight colours set while a sample is
// painted with them and MB11 is checked pair by pair; added only when
// every pair reads well.
import { computed, onUnmounted, reactive, ref, watch } from 'vue'
import { post, put } from '../../api'
import { intlTag, t } from '../../i18n'
import { latest } from '../../retry'
import type { Channel } from '../../types'
import { presetName, takesColours } from '../themes/catalog'
import { hexColour, PRESET_COLOURS, readable, type AdminThemeDetail, type AdminThemePreset, type ThemeContrast } from './themeAdmin'
import './themeAdminStrings'

const props = defineProps<{ d: AdminThemeDetail }>()
const emit = defineEmits<{ changed: [done: string] }>()
const MAX = 12

const error = ref(''), busy = ref(false)
async function run(fn: () => Promise<unknown>, done: string) {
  busy.value = true; error.value = ''
  try { await fn(); emit('changed', done) } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}
const day = (x: string) => new Date(x).toLocaleDateString(intlTag())
const own = computed(() => props.d.def.presets.filter(p => !p.platform))
const plain = computed(() => (props.d.def.channels as Channel[]).filter(ch => !takesColours(props.d.key, ch)))
const dots = (tk: Record<string, string | number>) => ['brand', 'accent', 'bg', 'surface', 'ink'].map(k => String(tk[k] ?? ''))

// ---- rename, put away ----
const renaming = ref(''), name = reactive({ zh: '', en: '' })
function rename(p: AdminThemePreset) { renaming.value = p.key; name.zh = p.name.zh; name.en = p.name.en }
const saveName = (p: AdminThemePreset) => run(() => put(`/admin/themes/${props.d.key}/presets/${p.key}`, { name: { ...name }, hidden: p.hidden }), t('ad.th.done.preset_set'))
  .then(() => { if (!error.value) renaming.value = '' })
const hide = (p: AdminThemePreset, hidden: boolean) => run(() => put(`/admin/themes/${props.d.key}/presets/${p.key}`, { name: p.name, hidden }), t('ad.th.done.preset_set'))

// ---- a new one ----
const adding = ref(false), from = ref(''), tokens = ref<Record<string, string | number>>({}), pairs = ref<ThemeContrast[]>([])
const fresh = reactive({ zh: '', en: '' })
function start() {
  adding.value = true; fresh.zh = ''; fresh.en = ''
  for (const k of Object.keys(badHex)) delete badHex[k]
  from.value = own.value[0]?.key ?? ''
  tokens.value = { ...(own.value[0]?.tokens ?? {}) }
}
watch(from, k => { const p = props.d.def.presets.find(x => x.key === k); if (p) { tokens.value = { ...p.tokens }; for (const b of Object.keys(badHex)) delete badHex[b] } })
// The pairs shown are of the colours checked last. A colour changed: they
// are of the colours before (stale, shown pale, and 加上 waits) until the
// answer for these colours is in, and only the last check's answer is taken.
// Two checks answered out of order left ✗ under colours that read well, or
// all ✓ under ones the server then refused (review 21f1e0c F06+F07a+F07b-6).
let timer: ReturnType<typeof setTimeout> | undefined
const stale = ref(false), checkTurn = latest()
watch(tokens, tk => {
  clearTimeout(timer)
  const mine = checkTurn.next()
  if (!adding.value) return
  stale.value = true
  timer = setTimeout(async () => {
    try {
      const r = await post<{ pairs: ThemeContrast[] }>(`/admin/themes/${props.d.key}/presets/check`, { tokens: tk })
      if (mine()) { pairs.value = r.pairs; stale.value = false; error.value = '' }
    } catch (e) { if (mine()) { pairs.value = []; stale.value = false; error.value = (e as Error).message } }
  }, 250)
}, { deep: true })
onUnmounted(() => { clearTimeout(timer); checkTurn.next() })
// A colour written by hand: #a02c20, #c00 or either without the #. What is
// not a colour is marked and said, and nothing is added while a box holds
// one: the box kept "#c00" and the colour stayed the one before, which is
// what was then saved (review 21f1e0c F06+F07a+F07b-15).
const badHex = reactive<Record<string, boolean>>({})
const setColour = (k: string, v: string) => { delete badHex[k]; tokens.value = { ...tokens.value, [k]: v.toLowerCase() } }
function setHex(k: string, el: HTMLInputElement) {
  const c = hexColour(el.value)
  if (!c) { badHex[k] = true; return }
  setColour(k, c)
  el.value = c
}
const anyBadHex = computed(() => Object.keys(badHex).length > 0)
const tok = (k: string) => String(tokens.value[k] ?? '')
const canAdd = computed(() => !stale.value && !anyBadHex.value && readable(pairs.value) && fresh.zh.trim() && fresh.en.trim() && !busy.value)
const add = () => run(() => post(`/admin/themes/${props.d.key}/presets`, { name: { ...fresh }, tokens: tokens.value }), t('ad.th.done.preset'))
  .then(() => { if (!error.value) adding.value = false })
</script>

<template>
  <div class="card stack" data-testid="theme-presets">
    <h2 style="margin:0">{{ t('ad.th.pr') }}</h2>
    <div class="small muted">{{ t('ad.th.pr.hint') }}</div>
    <div v-if="plain.length" class="small muted">{{ t('ad.th.pr.only', { ch: plain.map(c => t('ch.' + c)).join('、') }) }}</div>
    <div v-if="error" class="banner bad">{{ error }}</div>

    <div class="pr-list">
      <div v-for="p in own" :key="p.key" class="pr-row" data-testid="preset-own">
        <span class="pr-dots"><i v-for="(c, i) in dots(p.tokens)" :key="i" :style="{ background: c }"></i></span>
        <b>{{ presetName(d.key, p.key) }}</b><span class="tag">{{ t('ad.th.pr.own') }}</span>
      </div>
      <div v-for="p in d.presets" :key="p.key" class="pr-row" :class="{ off: p.hidden }" data-testid="preset-platform" :data-preset="p.key">
        <span class="pr-dots"><i v-for="(c, i) in dots(p.tokens)" :key="i" :style="{ background: c }"></i></span>
        <template v-if="renaming === p.key">
          <input v-model="name.zh" class="pr-name" :placeholder="t('ad.th.pr.name_zh')" maxlength="20" />
          <input v-model="name.en" class="pr-name" :placeholder="t('ad.th.pr.name_en')" maxlength="20" />
          <button class="btn primary small" :disabled="busy" @click="saveName(p)">{{ t('ad.th.pr.save') }}</button>
          <button class="btn small" @click="renaming = ''">{{ t('ad.th.pr.cancel') }}</button>
        </template>
        <template v-else>
          <b>{{ p.name.zh }}</b><span class="muted small">{{ p.name.en }}</span>
          <span class="tag info">{{ t('ad.th.pr.platform') }}</span>
          <span v-if="p.hidden" class="tag" data-testid="preset-hidden">{{ t('ad.th.pr.hidden') }}</span>
          <span class="muted small">{{ t('ad.th.pr.stores', { n: p.stores }) }} · {{ p.by }} · {{ day(p.at) }}</span>
          <span class="grow"></span>
          <button class="btn link small" :disabled="busy" @click="rename(p)">{{ t('ad.th.pr.rename') }}</button>
          <button class="btn link small" :disabled="busy" data-testid="preset-hide" @click="hide(p, !p.hidden)">{{ p.hidden ? t('ad.th.pr.show') : t('ad.th.pr.hide') }}</button>
        </template>
      </div>
    </div>

    <div v-if="!adding" class="row wrap" style="gap:8px">
      <button class="btn small" :disabled="busy || d.presets.length >= MAX" data-testid="preset-add" @click="start">{{ t('ad.th.pr.add') }}</button>
      <small v-if="d.presets.length >= MAX" class="muted">{{ t('ad.th.pr.full', { n: MAX }) }}</small>
    </div>
    <div v-else class="pr-new" data-testid="preset-new">
      <div class="stack" style="gap:10px">
        <label class="row small" style="gap:8px">{{ t('ad.th.pr.from') }}
          <select v-model="from" class="pr-from" data-testid="preset-from">
            <option v-for="p in d.def.presets" :key="p.key" :value="p.key">{{ presetName(d.key, p.key) }}</option></select></label>
        <div class="pr-colours">
          <label v-for="k in PRESET_COLOURS" :key="k" class="pr-colour">
            <input type="color" :value="tok(k)" :data-token="k" @input="setColour(k, ($event.target as HTMLInputElement).value)" />
            <span class="small">{{ t('ad.th.tok.' + k) }}</span>
            <input class="pr-hex" :class="{ bad: badHex[k] }" :value="tok(k)" maxlength="7" :data-hex="k" :aria-invalid="badHex[k] || undefined" @change="setHex(k, $event.target as HTMLInputElement)" />
          </label>
        </div>
        <div v-if="anyBadHex" class="small bad-t" data-testid="preset-bad-hex">{{ t('ad.th.pr.bad_hex') }}</div>
        <div class="small muted">{{ t('ad.th.pr.keep', { n: presetName(d.key, from) }) }}</div>
        <div class="row wrap" style="gap:8px">
          <input v-model="fresh.zh" class="pr-name" :placeholder="t('ad.th.pr.name_zh')" maxlength="20" data-testid="preset-zh" />
          <input v-model="fresh.en" class="pr-name" :placeholder="t('ad.th.pr.name_en')" maxlength="20" data-testid="preset-en" />
        </div>
        <div class="pr-pairs small" :class="{ stale }" :data-stale="stale || undefined" data-testid="preset-pairs">
          <b>{{ t('ad.th.pr.contrast') }}</b>
          <div v-for="p in pairs" :key="p.fg + p.bg" :class="{ 'bad-t': !p.ok }" :data-ok="p.ok">{{ p.ok ? '✓' : '✗' }}
            {{ t('ad.th.pr.pair', { fg: t('ad.th.tok.' + p.fg), bg: t('ad.th.tok.' + p.bg), r: p.ratio.toFixed(2), min: p.min }) }}</div>
        </div>
        <div class="row wrap" style="gap:8px">
          <button class="btn primary small" :disabled="!canAdd" data-testid="preset-create" @click="add">{{ t('ad.th.pr.create') }}</button>
          <button class="btn small" @click="adding = false">{{ t('ad.th.pr.cancel') }}</button>
        </div>
      </div>
      <!-- the sample, painted with the colours -->
      <div class="pr-sample" :style="{ background: tok('bg'), borderColor: tok('line') }" data-testid="preset-sample">
        <div class="pr-card" :style="{ background: tok('surface'), borderColor: tok('line'), color: tok('ink') }">
          <div class="pr-pic" :style="{ background: tok('line') }"></div>
          <div class="pr-body">
            <b>{{ t('ad.th.pr.s_item') }}</b>
            <span class="small" :style="{ color: tok('muted') }">{{ t('ad.th.pr.s_sold') }}</span>
            <span class="pr-tag" :style="{ color: tok('accent'), borderColor: tok('accent') }">{{ t('ad.th.pr.s_tag') }}</span>
            <div class="row" style="justify-content:space-between;align-items:center">
              <b :style="{ color: tok('brand') }">₱128</b>
              <span class="pr-btn" :style="{ background: tok('brand'), color: tok('on_brand') }">{{ t('ad.th.pr.s_add') }}</span>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.pr-list { display: grid; gap: 6px; }
.pr-row { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; padding: 6px 0; border-top: 1px solid var(--line, #eef0f2); }
.pr-row.off { opacity: .6; }
.pr-dots { display: inline-flex; gap: 3px; }
.pr-dots i { width: 14px; height: 14px; border-radius: 50%; border: 1px solid rgba(0, 0, 0, .12); display: inline-block; }
.pr-name { width: 160px; }
.pr-from { width: auto; min-width: 140px; }
.pr-new { display: grid; grid-template-columns: minmax(0, 1fr) 280px; gap: 18px; align-items: start; padding-top: 8px; border-top: 1px solid var(--line, #eef0f2); }
.pr-colours { display: grid; grid-template-columns: repeat(auto-fill, minmax(150px, 1fr)); gap: 8px; }
.pr-colour { display: grid; grid-template-columns: 36px 1fr; grid-template-rows: auto auto; column-gap: 8px; align-items: center; }
.pr-colour input[type=color] { grid-row: span 2; width: 36px; height: 36px; padding: 0; border: 1px solid var(--line, #e5e7eb); border-radius: 6px; background: none; cursor: pointer; }
.pr-hex { width: 90px; padding: 2px 6px; font-family: ui-monospace, monospace; font-size: 12px; min-height: 0; }
.pr-pairs { display: grid; gap: 2px; }
.pr-pairs.stale { opacity: .5; }
.pr-hex.bad { border-color: var(--bad); color: var(--bad); }
.pr-sample { border: 1px solid; border-radius: 12px; padding: 16px; }
.pr-card { display: flex; gap: 10px; border: 1px solid; border-radius: 10px; padding: 10px; }
.pr-body { display: flex; flex-direction: column; gap: 4px; flex: 1; min-width: 0; }
.pr-pic { width: 64px; height: 64px; border-radius: 8px; flex: none; }
.pr-tag { align-self: flex-start; font-size: 11px; border: 1px solid; border-radius: 4px; padding: 0 4px; }
.pr-btn { font-size: 12px; padding: 4px 12px; border-radius: 999px; font-weight: 600; }
.bad-t { color: #c92a2a; font-weight: 600; }
.grow { flex: 1; }
@media (max-width: 760px) { .pr-new { grid-template-columns: 1fr; } }
</style>
