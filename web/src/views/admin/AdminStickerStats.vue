<script setup lang="ts">
// Numbers and searches (docs/STICKER_DESIGN.md §9.5): what was sent in 7
// days, by whom (counted, never who to whom), the most sent, the words
// searched in vain with what to do about each, the words searched most, and
// whether customers may send GIFs (Q2), and whether a model suggests the
// names and tags of new ones (Q18).
import { onMounted, reactive, ref } from 'vue'
import { get, post, put } from '../../api'
import { t } from '../../i18n'

interface Top { id: number; kind: string; name: string; panel: string; n: number }
interface Word { term: string; searches: number; empty: number; picked: number; noted: boolean; found: number }
interface Stats {
  sent_7_static: number; sent_7_gif: number; customers_7: number; stores_7: number; member_stores: number; members_gif_7: number
  searches_7: number; picked_7: number; empty_7: number; new_7: number; top_customer: Top[]; top_store: Top[]; missing: Word[]; common: Word[]; customer_gif: boolean
  ai_suggest: boolean; ai_ready: boolean
}
const emit = defineEmits<{ changed: [] }>()
const s = ref<Stats | null>(null), error = ref(''), who = ref<'c' | 's'>('c'), busy = ref(false)
async function load() { try { s.value = await get<Stats>('/admin/sticker-stats') } catch (e) { error.value = (e as Error).message } }
onMounted(load)
const pct = (a: number, b: number) => b ? Math.round(a * 100 / b) + '%' : '—'
async function run(fn: () => Promise<unknown>) {
  busy.value = true; error.value = ''
  try { await fn(); await load() } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}
const act = reactive<{ term: string; what: '' | 'tag' | 'syn'; value: string }>({ term: '', what: '', value: '' })
function open(w: Word, what: 'tag' | 'syn') { Object.assign(act, { term: w.term, what, value: '' }) }
function apply() {
  const v = act.value.trim()
  if (!v) return
  if (act.what === 'tag') void run(() => post('/admin/stickers-bulk', { ids: [Number(v)], action: 'add_tags', tags: [act.term] })).then(() => { act.what = '' })
  else void run(() => post('/admin/sticker-synonyms', { words: [v, act.term] })).then(() => { act.what = '' })
}
const note = (w: Word) => run(() => post('/admin/sticker-words/note', { term: w.term, noted: !w.noted }))
const customerGif = (on: boolean) => run(() => put('/admin/sticker-settings', { customer_gif: on }))
const aiSuggest = (on: boolean) => run(() => put('/admin/sticker-settings', { ai_suggest: on })).then(() => emit('changed'))
</script>

<template>
  <div class="stack" data-testid="stk-stats">
    <div v-if="error" class="banner bad">{{ error }}</div>
    <template v-if="s">
      <div class="stk-nums">
        <div class="card"><small>{{ t('ad.stk.n_static') }}</small><b>{{ s.sent_7_static }}</b></div>
        <div class="card"><small>{{ t('ad.stk.n_gif') }}</small><b>{{ s.sent_7_gif }}</b></div>
        <div class="card"><small>{{ t('ad.stk.n_people') }}</small><b>{{ s.customers_7 }} / {{ s.stores_7 }}</b></div>
        <div class="card"><small>{{ t('ad.stk.n_members') }}</small><b>{{ s.member_stores }} / {{ s.members_gif_7 }}</b></div>
        <div class="card"><small>{{ t('ad.stk.n_search') }}</small><b>{{ s.searches_7 }} / {{ pct(s.picked_7, s.searches_7) }}</b></div>
        <div class="card"><small>{{ t('ad.stk.n_empty') }}</small><b>{{ pct(s.empty_7, s.searches_7) }}</b></div>
        <div class="card"><small>{{ t('ad.stk.n_new') }}</small><b>{{ s.new_7 }}</b></div>
      </div>
      <label class="card row" style="gap:8px"><input type="checkbox" :checked="s.customer_gif" :disabled="busy" data-testid="stk-customer-gif" @change="customerGif(($event.target as HTMLInputElement).checked)" /> {{ t('ad.stk.customer_gif') }}</label>
      <div class="card stack" style="gap:4px">
        <label class="row" style="gap:8px"><input type="checkbox" :checked="s.ai_suggest" :disabled="busy" data-testid="stk-ai-suggest" @change="aiSuggest(($event.target as HTMLInputElement).checked)" /> {{ t('ad.stk.ai_switch') }}</label>
        <small class="muted">{{ t('ad.stk.ai_switch_hint') }}</small>
        <small v-if="s.ai_suggest && !s.ai_ready" class="warn" data-testid="stk-ai-not-ready">{{ t('ad.stk.ai_not_ready') }}</small>
      </div>
      <div class="grid2">
        <div class="card stack">
          <div class="row between"><h2 style="margin:0">{{ t('ad.stk.top') }}</h2>
            <span class="row" style="gap:4px"><button class="btn small" :class="{ primary: who === 'c' }" @click="who = 'c'">{{ t('ad.stk.top_c') }}</button>
              <button class="btn small" :class="{ primary: who === 's' }" @click="who = 's'">{{ t('ad.stk.top_s') }}</button></span></div>
          <div v-if="!(who === 'c' ? s.top_customer : s.top_store).length" class="small muted">{{ t('ad.stk.no_words') }}</div>
          <div class="stk-top">
            <div v-for="(x, i) in (who === 'c' ? s.top_customer : s.top_store)" :key="x.id" class="stk-topi"><i>{{ i + 1 }}</i><img :src="x.panel" alt="" /><span class="grow">{{ x.name }}</span><b>{{ x.n }}</b></div>
          </div>
        </div>
        <div class="card stack" data-testid="stk-missing">
          <h2 style="margin:0">{{ t('ad.stk.missing') }}</h2>
          <div v-if="!s.missing.length" class="small muted">{{ t('ad.stk.no_words') }}</div>
          <div v-for="w in s.missing" :key="w.term" class="stk-word">
            <div class="row between"><b>{{ w.term }}</b><span class="small muted">{{ t('ad.stk.w_searches', { n: w.empty }) }}<template v-if="w.found"> · {{ t('ad.stk.w_found', { n: w.found }) }}</template></span></div>
            <div class="row wrap" style="gap:6px">
              <button class="btn link small" @click="open(w, 'tag')">{{ t('ad.stk.w_tag') }}</button>
              <button class="btn link small" @click="open(w, 'syn')">{{ t('ad.stk.w_syn') }}</button>
              <button class="btn link small" :disabled="busy" data-testid="stk-word-note" @click="note(w)">{{ w.noted ? '✓ ' + t('ad.stk.w_noted') : t('ad.stk.w_note') }}</button>
            </div>
            <form v-if="act.term === w.term && act.what" class="row" style="gap:6px" @submit.prevent="apply">
              <input v-model="act.value" class="grow" :type="act.what === 'tag' ? 'number' : 'text'" :placeholder="t(act.what === 'tag' ? 'ad.stk.w_tag_ph' : 'ad.stk.w_syn_ph')" />
              <button class="btn small primary" :disabled="busy">{{ t('ad.stk.b_apply') }}</button></form>
          </div>
        </div>
      </div>
      <div class="card stack">
        <h2 style="margin:0">{{ t('ad.stk.common') }}</h2>
        <div v-if="!s.common.length" class="small muted">{{ t('ad.stk.no_words') }}</div>
        <div class="row wrap" style="gap:8px"><span v-for="w in s.common" :key="w.term" class="tag">{{ w.term }} · {{ w.searches }}</span></div>
      </div>
    </template>
  </div>
</template>

<style>
.stk-nums { display: grid; grid-template-columns: repeat(auto-fill, minmax(160px, 1fr)); gap: 10px; }
.stk-nums .card { display: grid; gap: 4px; padding: 12px 14px; }
.stk-nums small { color: var(--muted); } .stk-nums b { font-size: 22px; }
.stk-top { display: grid; gap: 6px; }
.stk-topi { display: flex; gap: 8px; align-items: center; }
.stk-topi i { width: 20px; font-style: normal; color: var(--muted); text-align: end; }
.stk-topi img { width: 36px; height: 36px; object-fit: contain; border-radius: 6px; background: #f6f6f6; }
.stk-word { border-top: 1px solid var(--line); padding-top: 6px; display: grid; gap: 4px; }
</style>
