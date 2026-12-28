<script setup lang="ts">
// "兴趣标签" (docs/PLAZA_RECO_DESIGN.md §12.6): the interest tags by group,
// with how many of the last 30 days' posts carry each; the platform adds,
// renames, merges and switches off. The second tab is the keywords, which
// grow by themselves: the platform merges those that mean the same and
// switches off those that do not belong.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { ApiError } from '../../../api'
import { t } from '../../../i18n'
import { communityError } from '../../../posts'
import { fmtDateTime } from '../util'
import {
  RECO_LANGS, RECO_LIVES, growRecoTags, mergeRecoKeyword, mergeRecoTag, recoKeywords, recoTags, runRecoTags, saveRecoTag, setRecoKeyword, wordsOf,
  type RecoGrowHot, type RecoKeyword, type RecoKeywordList, type RecoTag, type RecoTagsPage,
} from './reco'

const sub = ref<'tags' | 'kw'>('tags')
const page = ref<RecoTagsPage | null>(null)
const error = ref(''), busy = ref(false), saved = ref(false)

function recoError(e: unknown): string {
  if (e instanceof ApiError) {
    switch (e.code) {
      case 'RECO_TAG_TAKEN': return t('cy.rt.e_taken')
      case 'RECO_TAG_NOT_FOUND': case 'RECO_KEYWORD_NOT_FOUND': return t('cy.rt.e_gone')
      case 'RECO_MERGE_SELF': return t('cy.rt.e_merge')
      case 'RECO_MERGE_WORDS': return t('cy.rt.e_words')
    }
  }
  return communityError(e)
}
// what went wrong reading: said until that same thing is read (review bea0966 F30b-22)
const unread = reactive({ page: '', kw: '' })
const shownError = computed(() => error.value || unread.page || unread.kw)
async function load() {
  try { page.value = await recoTags(); unread.page = '' } catch (e) { unread.page = recoError(e) }
}
onMounted(load)
// the posts not worked out yet are, within the minute; the platform need not
// wait. "✓ 处理了 N 条" comes with the numbers read again, not before them:
// said first, the table under it still showed the old counts for a moment.
const ran = ref(-1)
async function runNow() {
  busy.value = true; error.value = ''
  try { const n = (await runRecoTags()).tagged; await load(); ran.value = n } catch (e) { error.value = recoError(e) } finally { busy.value = false }
}
// ---- the tags growing by themselves (§25.11) ----
// the day's look had now; "✓ 看过了" comes with the page read again
const looked = ref(false)
async function growNow() {
  busy.value = true; error.value = ''; looked.value = false
  try { await growRecoTags(); await load(); looked.value = true } catch (e) { error.value = recoError(e) } finally { busy.value = false }
}
const grow = computed(() => page.value?.grow ?? null)
// why the model was not asked, or what went wrong when it was
const growNote = computed(() => {
  const g = grow.value, note = g?.last?.note ?? ''
  if (!g || !note) return ''
  if (note.startsWith('error')) return t('cy.rg.n.error', { msg: note.replace(/^error:\s*/, '') })
  return t('cy.rg.n.' + note, { max: g.live_max, n: g.loose_min })
})
// a busy keyword made a tag by hand: the form opens with what is known of it
function makeOf(k: RecoGrowHot) {
  edit()
  Object.assign(form, { code: 'kw' + k.id, group: 'fun', names: { zh: k.word }, words: k.word })
}

const groups = computed(() => (page.value?.groups ?? []).map(g => ({ key: g, tags: (page.value?.tags ?? []).filter(x => x.group === g) })))
const live = computed(() => (page.value?.tags ?? []).filter(x => !x.off))
const nameOf = (id?: number) => page.value?.tags.find(x => x.id === id)?.names.zh ?? ''

// ---- a tag's form ----
// the words of a tag shown in the table: it has them in all the languages now
const WORDS_SHOWN = 10
const pct = (n: number, of: number) => of ? Math.round(n * 100 / of) : 0
const langName = (l: string) => RECO_LANGS.find(x => x[0] === l)?.[1] ?? (l || t('cy.rt.ag_lang_none'))
const form = reactive({ open: false, id: 0, code: '', group: 'food', life: 'normal', sort: 0, names: {} as Record<string, string>, words: '', off: false, merged: false, error: '' })
function edit(tag?: RecoTag) {
  saved.value = false
  Object.assign(form, { open: true, id: tag?.id ?? 0, code: tag?.code ?? '', group: tag?.group ?? 'food', life: tag?.life ?? 'normal',
    sort: tag?.sort ?? ((page.value?.tags.length ?? 0) + 1) * 10, names: { ...(tag?.names ?? {}) }, words: (tag?.words ?? []).join('\n'), off: tag?.off ?? false,
    merged: !!tag?.merged_into, error: '' })
}
async function save() {
  busy.value = true; form.error = ''
  try {
    await saveRecoTag(form.id, { code: form.code.trim(), group: form.group, life: form.life, sort: Number(form.sort) || 0, names: form.names, words: wordsOf(form.words), off: form.off })
    form.open = false; saved.value = true
    await load()
  } catch (e) { form.error = recoError(e) } finally { busy.value = false }
}

// ---- merging a tag ----
const merge = reactive({ tag: null as RecoTag | null, into: 0, error: '' })
function openMerge(tag: RecoTag) { saved.value = false; merge.tag = tag; merge.into = 0; merge.error = '' }
async function doMerge() {
  if (!merge.tag || !merge.into) return
  busy.value = true; merge.error = ''
  try { await mergeRecoTag(merge.tag.id, merge.into); merge.tag = null; saved.value = true; await load() }
  catch (e) { merge.error = recoError(e) } finally { busy.value = false }
}

// ---- the keywords ----
const kw = ref<RecoKeywordList | null>(null)
const q = ref(''), state = ref<'' | 'off' | 'all'>(''), pageNo = ref(1)
const lastPage = computed(() => kw.value ? Math.max(1, Math.ceil(kw.value.total / kw.value.size)) : 1)
let asked = 0
async function loadKw() {
  const n = ++asked
  try {
    const out = await recoKeywords(q.value.trim(), state.value, pageNo.value)
    if (n !== asked) return
    kw.value = out; unread.kw = ''
    // the last of the last page was switched off or merged: the page before it (review bea0966 F30b-3)
    if (pageNo.value > lastPage.value) pageNo.value = lastPage.value
  } catch (e) { if (n === asked) unread.kw = recoError(e) }
}
watch(sub, v => { error.value = ''; unread.kw = ''; saved.value = false; void load(); if (v === 'kw') void loadKw() })
watch([state, pageNo], () => { void loadKw() })
function search() { if (pageNo.value !== 1) pageNo.value = 1; else void loadKw() }
async function turn(k: RecoKeyword) {
  if (!k.off && !confirm(t('cy.rk.off_confirm', { word: k.shown, n: k.posts }))) return
  error.value = ''
  try { await setRecoKeyword(k.id, !k.off); await Promise.all([loadKw(), load()]) } catch (e) { error.value = recoError(e) }
}
// into: the one picked; it is merged once that is said again, for it is not
// undone (review bea0966 F30b-15)
const km = reactive({ from: null as RecoKeyword | null, q: '', found: [] as RecoKeyword[], into: null as RecoKeyword | null, busy: false, error: '' })
function openKm(k: RecoKeyword) { Object.assign(km, { from: k, q: '', found: [], into: null, busy: false, error: '' }) }
let kmAsked = 0
watch(() => km.q, async v => {
  const n = ++kmAsked
  km.into = null
  if (!v.trim()) { km.found = []; return }
  try { const out = await recoKeywords(v.trim(), '', 1); if (n === kmAsked) km.found = out.items.filter(x => x.id !== km.from?.id).slice(0, 8) } catch { /* typed on */ }
})
async function doKm() {
  if (!km.from || !km.into || km.busy) return
  km.error = ''; km.busy = true
  try { await mergeRecoKeyword(km.from.id, km.into.id); km.from = null; await Promise.all([loadKw(), load()]) } catch (e) { km.error = recoError(e) } finally { km.busy = false }
}
</script>

<template>
  <div class="rt" data-testid="reco-tags">
    <div class="row bar">
      <div class="seg light">
        <button type="button" :class="{ on: sub === 'tags' }" data-testid="rt-sub-tags" @click="sub = 'tags'">{{ t('cy.rt.tab_tags') }}</button>
        <button type="button" :class="{ on: sub === 'kw' }" data-testid="rt-sub-kw" @click="sub = 'kw'">{{ t('cy.rt.tab_kw') }}<template v-if="page"> · {{ page.keywords }}</template></button>
      </div>
      <span class="grow"></span>
      <span v-if="saved" class="small ok" data-testid="rt-saved">✓ {{ t('cy.rt.saved') }}</span>
      <button v-if="sub === 'tags'" type="button" class="btn primary" data-testid="rt-add" @click="edit()">{{ t('cy.rt.add') }}</button>
    </div>
    <div v-if="shownError" class="banner bad" data-testid="rt-error">{{ shownError }}</div>

    <!-- 标签 -->
    <template v-if="sub === 'tags' && page">
      <p class="muted small intro">{{ t('cy.rt.intro') }}</p>
      <div class="card sum" data-testid="rt-sum" :data-posts="page.posts" :data-tagged="page.tagged" :data-waiting="page.waiting">
        {{ t('cy.rt.sum', { posts: page.posts, tagged: page.tagged, ai: page.by_model, waiting: page.waiting }) }}
        <small class="muted">{{ t('cy.rt.ai_off_hint') }}</small>
        <div v-if="page.waiting > 0 || ran >= 0" class="row">
          <button v-if="page.waiting > 0" type="button" class="btn small" :disabled="busy" data-testid="rt-run" @click="runNow">{{ t('cy.rt.run') }}</button>
          <span v-if="ran >= 0" class="small ok" data-testid="rt-ran" :data-n="ran">✓ {{ t('cy.rt.ran', { n: ran }) }}</span>
        </div>
      </div>
      <div v-if="grow" class="card growc" data-testid="rt-grow" :data-model="grow.model_on || undefined" :data-day="grow.last?.day" :data-note="grow.last?.note"
        :data-made="grow.last?.made.length" :data-hot="grow.last?.hot.length">
        <div class="row between"><b>{{ t('cy.rg.title') }}</b>
          <span class="row"><span v-if="looked" class="small ok" data-testid="rt-grow-ran">✓ {{ t('cy.rg.ran') }}</span>
            <button type="button" class="btn small" :disabled="busy" data-testid="rt-grow-run" @click="growNow">{{ t('cy.rg.run') }}</button></span></div>
        <p class="muted small">{{ t('cy.rg.how', { days: grow.days, posts: grow.min_posts, writers: grow.min_writers, night: grow.night_max, max: grow.live_max, keep: grow.keep_days }) }}</p>
        <p v-if="!grow.model_on" class="banner" data-testid="rt-grow-nomodel">{{ t('cy.rg.no_model') }}</p>
        <p v-if="!grow.last" class="small" data-testid="rt-grow-never">{{ t('cy.rg.never') }}</p>
        <template v-else>
          <p data-testid="rt-grow-last">{{ t('cy.rg.last', { when: fmtDateTime(grow.last.ran_at), posts: grow.last.posts, loose: grow.last.loose }) }}
            <template v-if="growNote && grow.last.note !== 'no_model'"> {{ growNote }}</template>
            <template v-else-if="grow.last.asked && !grow.last.made.length && !grow.last.dropped.length"> {{ t('cy.rg.nothing') }}</template></p>
          <p v-if="grow.last.made.length" class="small list"><span class="muted">{{ t('cy.rg.made') }}</span>
            <span v-for="m in grow.last.made" :key="m.code" class="tag ok" data-testid="rt-grow-made" :data-code="m.code" :data-posts="m.posts" :data-writers="m.writers">{{ t('cy.rg.made_row', { name: m.name, posts: m.posts, writers: m.writers }) }}</span></p>
          <p v-if="grow.last.dropped.length" class="small list"><span class="muted">{{ t('cy.rg.dropped') }}</span>
            <span v-for="d in grow.last.dropped" :key="d.code + d.why" class="tag" data-testid="rt-grow-dropped" :data-code="d.code" :data-why="d.why">{{ t('cy.rg.dropped_row', { name: d.name, why: t('cy.rg.w.' + d.why, { posts: d.posts, writers: d.writers }) }) }}</span></p>
          <p v-if="grow.last.retired.length" class="small list"><span class="muted">{{ t('cy.rg.retired') }}</span>
            <span v-for="m in grow.last.retired" :key="m.code" class="tag" data-testid="rt-grow-retired" :data-code="m.code">{{ m.name }}</span></p>
          <p class="small list"><span class="muted">{{ t('cy.rg.hot') }}</span>
            <span v-if="!grow.last.hot.length" class="muted">{{ t('cy.rg.hot_none') }}</span>
            <span v-for="k in grow.last.hot" :key="k.id" class="tag hot" data-testid="rt-grow-hot" :data-word="k.word" :data-posts="k.posts" :data-writers="k.writers"
              :title="t('cy.rg.hot_tip', { days: grow.days, posts: k.posts, writers: k.writers })">{{ t('cy.rg.hot_row', { word: k.word, posts: k.posts }) }}
              <button type="button" class="btn link small" data-testid="rt-grow-make" @click="makeOf(k)">{{ t('cy.rg.make') }}</button></span></p>
        </template>
      </div>
      <div class="card agree" data-testid="rt-agree" :data-posts="page.agree.posts" :data-first="page.agree.same_first" :data-share="page.agree.share" :data-none="page.agree.none">
        <b>{{ t('cy.rt.ag_title') }}</b>
        <p v-if="!page.agree.posts" class="muted small">{{ t('cy.rt.ag_none', { days: page.agree.days }) }}</p>
        <template v-else>
          <p>{{ t('cy.rt.ag_sum', { days: page.agree.days, posts: page.agree.posts, first: pct(page.agree.same_first, page.agree.posts), share: pct(page.agree.share, page.agree.posts), none: pct(page.agree.none, page.agree.posts) }) }}</p>
          <p v-if="page.agree.by_lang.length > 1" class="small langs"><span class="muted">{{ t('cy.rt.ag_lang') }}</span>
            <span v-for="l in page.agree.by_lang" :key="l.lang" class="tag" data-testid="rt-agree-lang" :data-lang="l.lang" :data-posts="l.posts" :data-share="l.share">{{ t('cy.rt.ag_lang_row', { lang: langName(l.lang), posts: l.posts, pct: pct(l.share, l.posts) }) }}</span></p>
        </template>
        <small class="muted">{{ t('cy.rt.ag_hint') }}</small>
      </div>
      <div class="card">
        <div class="scroll">
          <table class="tbl" data-testid="rt-table">
            <thead><tr><th>{{ t('cy.rt.h_tag') }}</th><th>{{ t('cy.rt.h_life') }}</th><th>{{ t('cy.rt.h_words') }}</th><th class="num">{{ t('cy.rt.h_posts') }}</th><th class="num" :title="t('cy.rt.h_fans_tip')">{{ t('cy.rt.h_fans') }}</th><th class="num" :title="t('cy.rt.h_rule_tip')">{{ t('cy.rt.h_rule') }}</th><th>{{ t('cy.rt.h_state') }}</th><th></th></tr></thead>
            <tbody v-for="g in groups" :key="g.key">
              <tr class="grp"><td colspan="8">{{ t('cy.rt.g.' + g.key) }} <small class="muted">{{ g.tags.filter(x => !x.off).length }}</small></td></tr>
              <tr v-for="tag in g.tags" :key="tag.id" :class="{ dim: tag.off }" data-testid="rt-row" :data-code="tag.code" :data-off="tag.off || undefined" :data-posts="tag.posts" :data-fans="tag.fans"
                :data-made="tag.made_by" :data-kept="tag.kept || undefined" :data-retired="tag.retired || undefined">
                <td><b>{{ tag.names.zh }}</b><small class="muted code">{{ tag.code }}<template v-if="tag.names.en"> · {{ tag.names.en }}</template></small>
                  <small v-if="tag.made_by === 'auto' && tag.made_of" class="muted code" data-testid="rt-auto-of">{{ t('cy.rg.auto_of', { day: tag.made_of.day ?? '', posts: tag.made_of.posts ?? 0, writers: tag.made_of.writers ?? 0 }) }}{{ tag.made_of.why }}</small></td>
                <td>{{ t('cy.rt.life.' + tag.life) }}</td>
                <td class="words" :title="tag.words.join('、')" data-testid="rt-words" :data-n="tag.words.length">{{ tag.words.slice(0, WORDS_SHOWN).join('、') }}<small v-if="tag.words.length > WORDS_SHOWN" class="muted"> {{ t('cy.rt.words_more', { n: tag.words.length }) }}</small></td>
                <td class="num">{{ tag.posts }}</td>
                <td class="num">{{ tag.fans }}</td>
                <td class="num" data-testid="rt-rule" :data-by-model="tag.by_model" :data-by-rule="tag.by_rule">{{ tag.by_model ? pct(tag.by_rule, tag.by_model) + '%' : '—' }}<small v-if="tag.by_model" class="muted"> {{ tag.by_rule }}/{{ tag.by_model }}</small></td>
                <td><span v-if="tag.merged_into" class="tag">{{ t('cy.rt.merged', { name: nameOf(tag.merged_into) }) }}</span>
                  <span v-else class="tag" :class="tag.off ? '' : 'ok'">{{ t(tag.off ? (tag.retired ? 'cy.rg.cold' : 'cy.rt.off') : 'cy.rt.on') }}</span>
                  <span v-if="tag.made_by === 'auto'" class="tag auto" data-testid="rt-auto">{{ t(tag.kept ? 'cy.rg.auto_kept' : 'cy.rg.auto') }}</span></td>
                <td class="ops"><template v-if="!tag.merged_into">
                  <button type="button" class="btn small" data-testid="rt-edit" @click="edit(tag)">{{ t('cy.rt.edit') }}</button>
                  <button type="button" class="btn small" data-testid="rt-merge" @click="openMerge(tag)">{{ t('cy.rt.merge') }}</button></template></td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </template>

    <!-- 关键词 -->
    <template v-if="sub === 'kw'">
      <p class="muted small intro">{{ t('cy.rk.intro') }}</p>
      <div class="card">
        <div class="row wrap filters">
          <form class="find" @submit.prevent="search"><input v-model="q" type="search" :placeholder="t('cy.rk.search')" data-testid="rk-q" />
            <button type="submit" class="btn small" data-testid="rk-go">{{ t('cy.rk.search') }}</button></form>
          <div class="seg light">
            <button type="button" :class="{ on: state === '' }" data-testid="rk-s-on" @click="state = ''; pageNo = 1">{{ t('cy.rk.s_on') }}</button>
            <button type="button" :class="{ on: state === 'off' }" data-testid="rk-s-off" @click="state = 'off'; pageNo = 1">{{ t('cy.rk.s_off') }}</button>
            <button type="button" :class="{ on: state === 'all' }" data-testid="rk-s-all" @click="state = 'all'; pageNo = 1">{{ t('cy.rk.s_all') }}</button>
          </div>
          <span class="grow"></span>
          <span v-if="kw" class="small muted" data-testid="rk-total" :data-n="kw.total">{{ t('cy.rk.total', { n: kw.total }) }}</span>
        </div>
        <p v-if="kw && !kw.items.length" class="muted small none" data-testid="rk-none">{{ t(q.trim() || state ? 'cy.rk.none_q' : 'cy.rk.none') }}</p>
        <div v-else-if="kw" class="scroll">
          <table class="tbl" data-testid="rk-table">
            <thead><tr><th>{{ t('cy.rk.h_word') }}</th><th>{{ t('cy.rk.h_key') }}</th><th class="num">{{ t('cy.rk.h_posts') }}</th><th class="num">{{ t('cy.rk.h_30') }}</th><th class="num" :title="t('cy.rt.h_fans_tip')">{{ t('cy.rt.h_fans') }}</th><th>{{ t('cy.rt.h_state') }}</th><th></th></tr></thead>
            <tbody>
              <tr v-for="k in kw.items" :key="k.id" :class="{ dim: k.off }" data-testid="rk-row" :data-word="k.word" :data-off="k.off || undefined" :data-posts="k.posts" :data-fans="k.fans">
                <td><b>{{ k.shown }}</b></td><td class="muted">{{ k.word }}</td><td class="num">{{ k.posts }}</td><td class="num">{{ k.posts_30 }}</td><td class="num">{{ k.fans }}</td>
                <td><span v-if="k.into" class="tag">{{ t('cy.rk.into', { word: k.into }) }}</span>
                  <span v-else class="tag" :class="k.off ? '' : 'ok'">{{ t(k.off ? 'cy.rt.off' : 'cy.rt.on') }}</span></td>
                <td class="ops"><template v-if="!k.into">
                  <button v-if="!k.off" type="button" class="btn small" data-testid="rk-merge" @click="openKm(k)">{{ t('cy.rk.merge') }}</button>
                  <button type="button" class="btn small" data-testid="rk-turn" @click="turn(k)">{{ t(k.off ? 'cy.rk.turn_on' : 'cy.rk.turn_off') }}</button></template></td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-if="lastPage > 1" class="row pager">
          <button type="button" class="btn small" :disabled="pageNo <= 1" @click="pageNo--">{{ t('cy.ht.prev') }}</button><span class="small muted">{{ pageNo }} / {{ lastPage }}</span>
          <button type="button" class="btn small" :disabled="pageNo >= lastPage" @click="pageNo++">{{ t('cy.ht.next') }}</button>
        </div>
      </div>
    </template>

    <!-- a tag's form -->
    <div v-if="form.open" class="shade" @click.self="form.open = false">
      <aside class="drawer" data-testid="rt-form">
        <div class="row between"><h3>{{ t(form.id ? 'cy.rt.f_title' : 'cy.rt.f_title_new') }}</h3>
          <button type="button" class="btn link" :aria-label="t('cy.ht.close')" @click="form.open = false">✕</button></div>
        <div v-if="form.error" class="banner bad" data-testid="rt-form-error">{{ form.error }}</div>
        <label class="fld"><span>{{ t('cy.rt.f_code') }}</span>
          <input v-model="form.code" type="text" maxlength="24" :disabled="!!form.id" data-testid="rt-f-code" /><small v-if="!form.id" class="muted">{{ t('cy.rt.f_code_hint') }}</small></label>
        <div class="two">
          <label class="fld"><span>{{ t('cy.rt.f_group') }}</span>
            <select v-model="form.group" data-testid="rt-f-group"><option v-for="g in page?.groups ?? []" :key="g" :value="g">{{ t('cy.rt.g.' + g) }}</option></select></label>
          <label class="fld"><span>{{ t('cy.rt.f_sort') }}</span><input v-model.number="form.sort" type="number" min="0" max="100000" data-testid="rt-f-sort" /></label>
        </div>
        <label class="fld"><span>{{ t('cy.rt.f_life') }}</span>
          <select v-model="form.life" data-testid="rt-f-life"><option v-for="l in RECO_LIVES" :key="l" :value="l">{{ t('cy.rt.life.' + l) }}</option></select>
          <small class="muted">{{ t('cy.rt.f_life_hint') }}</small></label>
        <div class="fld"><span>{{ t('cy.rt.f_names') }}</span><small class="muted">{{ t('cy.rt.f_names_hint') }}</small>
          <label v-for="[code, name] in RECO_LANGS" :key="code" class="nmrow"><i>{{ name }}</i>
            <input v-model="form.names[code]" type="text" maxlength="40" :dir="code === 'ar' ? 'rtl' : undefined" :data-testid="'rt-f-name-' + code" /></label></div>
        <label class="fld"><span>{{ t('cy.rt.f_words') }}</span>
          <textarea v-model="form.words" rows="5" data-testid="rt-f-words"></textarea><small class="muted">{{ t('cy.rt.f_words_hint') }}</small></label>
        <label v-if="!form.merged" class="tick"><input v-model="form.off" type="checkbox" data-testid="rt-f-off" /> {{ t('cy.rt.f_off') }}</label>
        <div class="row end">
          <button type="button" class="btn" @click="form.open = false">{{ t('cy.rt.cancel') }}</button>
          <button type="button" class="btn primary" :disabled="busy || !(form.names.zh ?? '').trim() || (!form.id && !form.code.trim())" data-testid="rt-f-save" @click="save">{{ t('cy.rt.save') }}</button>
        </div>
      </aside>
    </div>

    <!-- merging a tag -->
    <div v-if="merge.tag" class="shade mid" @click.self="merge.tag = null">
      <div class="dialog" data-testid="rt-merge-box">
        <h3>{{ t('cy.rt.m_title', { name: merge.tag.names.zh }) }}</h3>
        <div v-if="merge.error" class="banner bad">{{ merge.error }}</div>
        <select v-model.number="merge.into" data-testid="rt-merge-into">
          <option :value="0">{{ t('cy.rt.m_pick') }}</option>
          <option v-for="x in live.filter(x => x.id !== merge.tag!.id)" :key="x.id" :value="x.id">{{ t('cy.rt.g.' + x.group) }} · {{ x.names.zh }}</option>
        </select>
        <p class="small muted">{{ t('cy.rt.m_hint', { n: merge.tag.posts }) }}</p>
        <div class="row end">
          <button type="button" class="btn" @click="merge.tag = null">{{ t('cy.rt.cancel') }}</button>
          <button type="button" class="btn primary" :disabled="busy || !merge.into" data-testid="rt-merge-go" @click="doMerge">{{ t('cy.rt.m_go') }}</button>
        </div>
      </div>
    </div>

    <!-- merging a keyword -->
    <div v-if="km.from" class="shade mid" @click.self="km.from = null">
      <div class="dialog" data-testid="rk-merge-box">
        <h3>{{ t('cy.rk.m_title', { word: km.from.shown }) }}</h3>
        <div v-if="km.error" class="banner bad">{{ km.error }}</div>
        <input v-model="km.q" type="search" :placeholder="t('cy.rk.m_ph')" data-testid="rk-merge-q" />
        <div class="picks">
          <button v-for="x in km.found" :key="x.id" type="button" class="btn small" :class="{ primary: km.into?.id === x.id }" :aria-pressed="km.into?.id === x.id" data-testid="rk-merge-pick" :data-word="x.word" @click="km.into = x">{{ x.shown }} <small class="muted">{{ x.posts }}</small></button>
        </div>
        <p class="small muted">{{ t('cy.rk.m_hint', { word: km.from.shown }) }}</p>
        <div class="row end">
          <button type="button" class="btn" @click="km.from = null">{{ t('cy.rt.cancel') }}</button>
          <button type="button" class="btn primary" :disabled="km.busy || !km.into" data-testid="rk-merge-go" @click="doKm">{{ km.into ? t('cy.rk.m_go', { word: km.into.shown }) : t('cy.rt.m_go') }}</button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
/* one column no wider than the page: on a phone the table scrolls inside its card */
.rt { display: grid; grid-template-columns: minmax(0, 1fr); gap: 12px; }
.row { display: flex; gap: 8px; align-items: center; }
.row.wrap { flex-wrap: wrap; }
.row.between { justify-content: space-between; }
.row.end { justify-content: flex-end; }
.grow { flex: 1; }
.intro { margin: 0; max-width: 980px; }
.sum { display: grid; gap: 4px; font-size: 14px; }
.scroll { overflow-x: auto; }
.tbl { width: 100%; border-collapse: collapse; font-size: 14px; }
.tbl th, .tbl td { text-align: start; padding: 8px 10px; border-bottom: 1px solid var(--line); vertical-align: top; }
.tbl th { font-size: 12px; color: var(--muted); font-weight: 600; white-space: nowrap; }
.tbl .num { text-align: end; font-variant-numeric: tabular-nums; white-space: nowrap; }
.tbl .grp td { background: #faf7f2; font-weight: 600; font-size: 13px; padding: 6px 10px; }
.tbl tr.dim td { color: var(--muted); }
.code { display: block; font-size: 12px; }
.agree p { margin: 6px 0; }
.growc { display: grid; gap: 6px; }
.growc p { margin: 0; }
.growc .list { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; }
.growc .hot { display: inline-flex; gap: 6px; align-items: center; }
.tag.auto { margin-inline-start: 4px; background: #eef4ff; color: #2c4a7c; }
.agree .langs { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; }
.words { max-width: 360px; color: #5d4a3c; font-size: 13px; overflow-wrap: anywhere; }
.ops { white-space: nowrap; text-align: end; }
.ops .btn + .btn { margin-inline-start: 6px; }
.filters { margin-bottom: 10px; }
.find { display: flex; gap: 6px; }
.find input { font: inherit; border: 1px solid var(--line); border-radius: 8px; padding: 6px 10px; width: 220px; }
.none { text-align: center; padding: 24px 0; margin: 0; }
.pager { justify-content: center; margin-top: 10px; }
.shade { position: fixed; inset: 0; background: rgba(0, 0, 0, .35); z-index: 60; display: flex; justify-content: flex-end; }
.shade.mid { justify-content: center; align-items: center; padding: 16px; }
.drawer { width: min(460px, 100vw); height: 100%; overflow-y: auto; background: var(--card, #fff); padding: 16px; display: grid; gap: 12px; align-content: start; box-shadow: -8px 0 24px rgba(0, 0, 0, .15); }
.drawer h3, .dialog h3 { margin: 0; font-size: 16px; }
.dialog { width: min(440px, 100%); background: var(--card, #fff); border-radius: 12px; padding: 16px; display: grid; gap: 12px; }
.fld { display: grid; gap: 4px; font-size: 14px; }
.fld > span { font-weight: 600; }
.fld input, .fld select, .fld textarea, .dialog select, .dialog input { font: inherit; border: 1px solid var(--line); border-radius: 8px; padding: 6px 10px; width: 100%; box-sizing: border-box; }
.two { display: grid; grid-template-columns: 1fr 120px; gap: 10px; }
.nmrow { display: grid; grid-template-columns: 96px 1fr; gap: 8px; align-items: center; font-size: 13px; }
.nmrow i { font-style: normal; color: var(--muted); }
.tick { display: flex; gap: 8px; align-items: flex-start; font-size: 14px; }
.picks { display: flex; flex-wrap: wrap; gap: 6px; min-height: 30px; }
</style>
