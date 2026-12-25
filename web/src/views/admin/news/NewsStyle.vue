<script setup lang="ts">
// 写法词表 (docs/NEWS_DESK_DESIGN.md §6.3): the style rules the writing page
// marks in the text — each on or off, with why — the platform's word list
// (which word is written how, and why), the model's check (off until turned
// on), and what editors said with "这条规则不对？". Every editor sees them;
// only the platform's administrators change them.
import { computed, onMounted, reactive, ref } from 'vue'
import { t } from '../../../i18n'
import { session } from '../../../session'
import { fmtDateTime } from '../util'
import { deleteStyleWord, deskError, doneStyleReport, newsStyle, saveStyleWord, setStyleRule, type NewsStylePage, type NewsStyleRule, type NewsStyleWord } from './newsAdmin'
import './newsWriteStrings'

const page = ref<NewsStylePage | null>(null)
const error = ref(''), busy = ref(false)
const admin = computed(() => !!session.user?.is_platform_admin)
const add = reactive({ word: '', suggest: '', note: '' })
const edit = reactive<{ id: number; word: string; suggest: string; note: string; active: boolean }>({ id: 0, word: '', suggest: '', note: '', active: true })
const why = reactive<Record<string, string>>({})
// the reasons as last read: one typed over since and not sent yet is kept
// when something else on the page is saved (review d70f746 F24-37)
const read: Record<string, string> = {}

async function load() {
  try {
    page.value = await newsStyle()
    for (const r of page.value.rules) {
      if ((why[r.rule] ?? '') === (read[r.rule] ?? '')) why[r.rule] = r.why
      read[r.rule] = r.why
    }
  } catch (e) { error.value = deskError(e) }
}
onMounted(load)
// rule: the one sent, whose reason is the server's again
async function run(f: () => Promise<unknown>, rule = '') {
  busy.value = true; error.value = ''
  try { await f(); if (rule) read[rule] = why[rule]; await load() } catch (e) { error.value = deskError(e) }
  busy.value = false
}
const ruleName = (r: string) => r === 'ai' ? t('ad.nw.sty.ai') : t('ad.nw.d.st.' + r)
const ruleHint = (r: string) => r === 'ai' ? t('ad.nw.sty.ai_hint') : t('ad.nw.d.st_hint.' + r, { want: '₱' })
const flip = (r: NewsStyleRule) => run(() => setStyleRule(r.rule, !r.active, r.active ? why[r.rule] ?? '' : ''), r.rule)
const addWord = () => run(async () => { await saveStyleWord({ ...add, active: true }); Object.assign(add, { word: '', suggest: '', note: '' }) })
function open(w: NewsStyleWord) { Object.assign(edit, { id: w.id, word: w.word, suggest: w.suggest, note: w.note, active: w.active }) }
const saveEdit = () => run(async () => { await saveStyleWord({ ...edit }); edit.id = 0 })
const toggleWord = (w: NewsStyleWord) => run(() => saveStyleWord({ id: w.id, word: w.word, suggest: w.suggest, note: w.note, active: !w.active }))
const dropWord = (w: NewsStyleWord) => run(() => deleteStyleWord(w.id))
const rulesOff = (rule: string) => run(() => setStyleRule(rule, false, why[rule] ?? ''), rule)
</script>

<template>
  <div class="page nsty" data-testid="news-style">
    <p class="muted small intro">{{ t('ad.nw.sty.intro') }}</p>
    <div v-if="error" class="banner bad" data-testid="news-style-error">{{ error }}</div>

    <section v-if="page?.reports.length" class="card" data-testid="news-style-reports">
      <h3>{{ t('ad.nw.sty.reports') }}</h3>
      <div v-for="r in page.reports" :key="r.id" class="rep" :data-id="r.id">
        <div><b>{{ r.rule === 'word' ? r.word : ruleName(r.rule) }}</b> · <span class="hit">{{ r.text }}</span>
          <small class="muted"> {{ r.by }} · {{ fmtDateTime(r.created_at) }}<template v-if="r.title"> · {{ t('ad.nw.sty.in', { title: r.title }) }}</template></small>
          <p v-if="r.context" class="ctx">{{ r.context }}</p></div>
        <span v-if="admin" class="row">
          <button v-if="r.rule !== 'word' && page.rules.find(x => x.rule === r.rule)?.active" type="button" class="btn sm" :disabled="busy" @click="rulesOff(r.rule)">{{ t('ad.nw.sty.turn_off') }}</button>
          <button type="button" class="btn sm" :disabled="busy" data-testid="news-style-done" @click="run(() => doneStyleReport(r.id))">{{ t('ad.nw.sty.done') }}</button>
        </span>
      </div>
    </section>

    <section class="card">
      <h3>{{ t('ad.nw.sty.rules') }} <small v-if="!admin" class="muted">{{ t('ad.nw.sty.admin_only') }}</small></h3>
      <div v-for="r in page?.rules ?? []" :key="r.rule" class="rule" :class="{ off: !r.active }" :data-rule="r.rule">
        <div>
          <b>{{ ruleName(r.rule) }}</b><small v-if="r.reports" class="rn">{{ t('ad.nw.sty.reports_n', { n: r.reports }) }}</small>
          <p class="muted small">{{ ruleHint(r.rule) }}</p>
          <p v-if="!r.active && r.why" class="small why">{{ r.why }}<template v-if="r.by"> — {{ r.by }}</template></p>
          <input v-if="admin && r.active && r.rule !== 'ai'" v-model="why[r.rule]" class="whyin" :placeholder="t('ad.nw.sty.why_ph')" />
        </div>
        <button type="button" class="sw" :class="{ on: r.active }" :disabled="!admin || busy" :data-testid="'news-style-rule-' + r.rule" @click="flip(r)">
          {{ r.active ? t('ad.nw.sty.on') : t('ad.nw.sty.off') }}</button>
      </div>
    </section>

    <section class="card">
      <h3>{{ t('ad.nw.sty.words') }}</h3>
      <form v-if="admin" class="addw" @submit.prevent="addWord">
        <input v-model="add.word" maxlength="30" :placeholder="t('ad.nw.sty.word')" data-testid="news-style-word" />
        <input v-model="add.suggest" maxlength="60" :placeholder="t('ad.nw.sty.suggest')" data-testid="news-style-suggest" />
        <input v-model="add.note" maxlength="120" :placeholder="t('ad.nw.sty.note')" data-testid="news-style-note" />
        <button type="submit" class="btn primary sm" :disabled="busy || !add.word.trim()" data-testid="news-style-add">{{ t('ad.nw.sty.add') }}</button>
      </form>
      <table class="data">
        <thead><tr><th>{{ t('ad.nw.sty.word') }}</th><th>{{ t('ad.nw.sty.suggest') }}</th><th>{{ t('ad.nw.sty.note') }}</th><th></th></tr></thead>
        <tbody>
          <tr v-if="page && !page.words.length"><td colspan="4" class="muted">{{ t('ad.nw.sty.none') }}</td></tr>
          <tr v-for="w in page?.words ?? []" :key="w.id" :class="{ off: !w.active }" data-testid="news-style-row" :data-word="w.word">
            <template v-if="edit.id === w.id">
              <td><input v-model="edit.word" maxlength="30" /></td><td><input v-model="edit.suggest" maxlength="60" /></td><td><input v-model="edit.note" maxlength="120" /></td>
              <td class="ops"><button type="button" class="btn primary sm" :disabled="busy" @click="saveEdit">{{ t('ad.nw.sty.save') }}</button>
                <button type="button" class="btn link sm" @click="edit.id = 0">×</button></td>
            </template>
            <template v-else>
              <td><b>{{ w.word }}</b></td><td>{{ w.suggest || '—' }}</td><td class="small">{{ w.note }}</td>
              <td class="ops">
                <template v-if="admin">
                  <button type="button" class="sw sm" :class="{ on: w.active }" :disabled="busy" @click="toggleWord(w)">{{ w.active ? t('ad.nw.sty.on') : t('ad.nw.sty.off') }}</button>
                  <button type="button" class="btn link sm" @click="open(w)">✎</button>
                  <button type="button" class="btn link sm danger" :disabled="busy" @click="dropWord(w)">{{ t('ad.nw.sty.del') }}</button>
                </template>
              </td>
            </template>
          </tr>
        </tbody>
      </table>
    </section>
  </div>
</template>

<style scoped>
.nsty { display: grid; gap: 14px; max-width: 980px; }
.intro { margin: 0; }
.card { padding: 14px 16px; display: grid; gap: 8px; }
h3 { margin: 0; font-size: 15px; }
.row { display: flex; gap: 6px; align-items: center; flex-wrap: wrap; }
.rule { display: grid; grid-template-columns: 1fr auto; gap: 12px; align-items: start; padding: 8px 0; border-top: 1px solid #f0e9df; }
.rule:first-of-type { border-top: 0; }
.rule p { margin: 2px 0 0; }
.rule.off b { color: #9a8b7d; }
.rule .why { color: #7a5600; }
.rule .rn { margin-inline-start: 8px; font-size: 12px; color: #9b1c1c; }
.whyin { margin-top: 4px; width: 100%; max-width: 420px; font-size: 12.5px; }
.sw { min-width: 52px; border: 1px solid #d8c9b6; background: #f6f1ea; color: #7a6a5c; border-radius: 999px; padding: 3px 12px; font: inherit; font-size: 12.5px; cursor: pointer; }
.sw.on { background: #e6f2e6; border-color: #b9dcb9; color: #2f6b2f; font-weight: 600; }
.sw:disabled { cursor: default; opacity: .8; }
.addw { display: grid; grid-template-columns: 1fr 1fr 2fr auto; gap: 6px; }
@media (max-width: 720px) { .addw { grid-template-columns: 1fr; } }
table.data td input { width: 100%; }
tr.off td { color: #9a8b7d; }
.ops { white-space: nowrap; text-align: end; }
.danger { color: #9b1c1c; }
.rep { display: grid; grid-template-columns: 1fr auto; gap: 10px; align-items: start; padding: 8px 0; border-top: 1px solid #f0e9df; }
.rep:first-of-type { border-top: 0; }
.rep .hit { text-decoration: underline wavy #2f6fdf 1px; text-underline-offset: 3px; }
.ctx { margin: 4px 0 0; font-size: 12.5px; color: #6f5a4b; background: #faf6f0; border-radius: 6px; padding: 4px 8px; }
</style>
