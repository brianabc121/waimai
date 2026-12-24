<script setup lang="ts">
// "词库" (docs/FEED_PLAZA_DESIGN.md §11.1, mockup 12): blocked words stop
// what is written, doubtful ones hold it for review, unkind ones bring a
// reminder first. New words can be checked against what is already out.
// A fourth kind breaks no rule: words that ask for likes ("点赞抽奖"), by
// which a hot post is marked doubtful before it is read further away
// (docs/PLAZA_HEAT_DESIGN.md §10).
import { computed, onMounted, reactive, ref } from 'vue'
import { t } from '../../../i18n'
import { communityError } from '../../../posts'
import { fmtDate } from '../util'
import { addWords, dropWord, RULES, scanWords, words, type CommunityWord } from './community'

const list = ref<CommunityWord[]>([]), error = ref(''), note = ref(''), busy = ref(false)
const f = reactive({ words: '', kind: 'block' as CommunityWord['kind'], rule: 1 })
const ticked = reactive(new Set<number>())
async function load() {
  try { list.value = (await words()).words } catch (e) { error.value = communityError(e) }
}
onMounted(load)
const KINDS = ['block', 'watch', 'rude', 'heat'] as const
const groups = computed(() => KINDS.map(k => ({ kind: k, words: list.value.filter(w => w.kind === k) })))
async function run(fn: () => Promise<string>) {
  busy.value = true; error.value = ''; note.value = ''
  try { note.value = await fn(); await load() } catch (e) { error.value = communityError(e) } finally { busy.value = false }
}
const add = () => run(async () => {
  const n = (await addWords(f.words, f.kind, f.rule)).added
  f.words = ''
  return t('cy.w.added', { n })
})
const scan = () => run(async () => t('cy.w.found', { n: (await scanWords([...ticked])).found }))
function drop(w: CommunityWord) {
  if (!confirm(t('cy.w.delete_confirm'))) return
  void run(async () => { await dropWord(w.id); ticked.delete(w.id); return '' })
}
// words that ask for likes are not looked for in what is already out
const toggle = (w: CommunityWord) => { if (w.kind === 'heat') return; if (ticked.has(w.id)) ticked.delete(w.id); else ticked.add(w.id) }
</script>

<template>
  <div class="page cyw" data-testid="community-words">
    <div v-if="error" class="banner bad" data-testid="cyw-error">{{ error }}</div>
    <div v-if="note" class="banner ok" data-testid="cyw-note">{{ note }}</div>
    <form class="card add" @submit.prevent="add">
      <h3>{{ t('cy.w.add') }}</h3>
      <textarea v-model="f.words" rows="4" :placeholder="t('cy.w.words')" required data-testid="cyw-words"></textarea>
      <div class="kinds">
        <label v-for="k in KINDS" :key="k"><input v-model="f.kind" type="radio" :value="k" :data-kind="k" /> {{ t('cy.w.' + k) }}</label>
      </div>
      <div class="row">
        <select v-if="f.kind !== 'heat'" v-model.number="f.rule" data-testid="cyw-rule"><option v-for="r in RULES" :key="r" :value="r">{{ t('cy.rule.' + r) }}</option></select>
        <small v-else class="muted" data-testid="cyw-heat-hint">{{ t('cy.w.heat_hint') }}</small>
        <button class="btn primary" :disabled="busy || !f.words.trim()" data-testid="cyw-add">{{ t('cy.w.add') }}</button>
      </div>
    </form>
    <div class="card">
      <div class="row between">
        <small class="muted">{{ t('cy.w.scan_hint') }}</small>
        <button type="button" class="btn" :disabled="busy" data-testid="cyw-scan" @click="scan">{{ t('cy.w.scan') }}<template v-if="ticked.size"> ({{ ticked.size }})</template></button>
      </div>
      <div v-for="g in groups" :key="g.kind" class="grp" :data-kind="g.kind">
        <h3>{{ t('cy.w.k.' + g.kind) }} <small class="muted">{{ g.words.length }}</small></h3>
        <small v-if="g.kind === 'heat'" class="muted">{{ t('cy.w.heat_sub') }}</small>
        <div v-if="!g.words.length" class="small muted">{{ t('cy.w.none') }}</div>
        <div class="words">
          <span v-for="w in g.words" :key="w.id" class="w" :class="{ on: ticked.has(w.id) }" data-testid="cyw-word" :data-word="w.word"
            :title="`${w.kind === 'heat' ? t('cy.w.k.heat') : t('cy.rule.' + w.rule)} · ${w.by || '—'} · ${fmtDate(w.created_at)}`">
            <button type="button" class="pick" @click="toggle(w)">{{ w.word }} <small>{{ t('cy.w.hits', { n: w.hits }) }}</small></button>
            <button type="button" class="x" :aria-label="t('fd.delete')" @click="drop(w)">✕</button>
          </span>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.cyw { display: grid; gap: 12px; max-width: 980px; }
.add { display: grid; gap: 10px; }
h3 { margin: 0; font-size: 15px; }
textarea { font: inherit; border: 1px solid var(--line); border-radius: 8px; padding: 8px 10px; }
.kinds { display: grid; gap: 6px; }
.kinds label { display: flex; gap: 8px; align-items: center; }
.row { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.row.between { justify-content: space-between; }
select { font: inherit; padding: 6px 8px; border: 1px solid var(--line); border-radius: 6px; width: auto; }
.grp { margin-top: 14px; display: grid; gap: 8px; }
.words { display: flex; flex-wrap: wrap; gap: 6px; }
.w { display: inline-flex; align-items: center; border: 1px solid var(--line); border-radius: 999px; background: #fff; overflow: hidden; }
.w.on { border-color: var(--brand); background: #fff4ef; }
.w button { border: 0; background: none; cursor: pointer; font: inherit; font-size: 13px; padding: 3px 6px 3px 10px; }
.w small { color: var(--muted); }
.w .x { padding: 3px 8px 3px 4px; color: var(--muted); }
</style>
