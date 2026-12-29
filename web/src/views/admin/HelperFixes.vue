<script setup lang="ts">
// 给开发的改进单, on the 成长 tab (docs/HELPER_GROW_DESIGN.md ZS64, 7.7,
// 第三批下): each Monday what the people who write the code should look at:
// ways that broke, buttons not where the catalog says, the hardest to find,
// the live test sentences to copy into questions.json, what people want.
// 复制成一段话 gives them as Markdown (for them, or a Claude or codex
// conversation); each is marked 改好了 or 忽略, and one done that comes again
// next week is listed again.
import { computed, ref, watch } from 'vue'
import { get, post } from '../../api'
import { t } from '../../i18n'
import { FIX_KINDS, fixesMarkdown, type Fix, type Side } from './helperAdmin'

const props = defineProps<{ side: Side | '' }>()
const list = ref<Fix[] | null>(null), error = ref(''), busy = ref(false), note = ref(''), text = ref('')
let turn = 0
async function load() {
  const n = ++turn
  try {
    const v = await get<{ items: Fix[] }>(`/admin/helper/fixes?side=${props.side}`)
    if (n === turn) { list.value = v.items; error.value = '' }
  } catch (e) { if (n === turn) error.value = (e as Error).message }
}
watch(() => props.side, load, { immediate: true })
defineExpose({ load })
const open = computed(() => (list.value ?? []).filter(f => f.status === 'new'))
const done = computed(() => (list.value ?? []).filter(f => f.status !== 'new'))
const byKind = computed(() => FIX_KINDS.map(k => ({ k, rows: open.value.filter(f => f.kind === k) })).filter(g => g.rows.length))
async function act(f: Fix, a: 'done' | 'ignored' | 'new') {
  if (busy.value) return
  busy.value = true
  try {
    await post(`/admin/helper/fixes/${f.id}/${a}`)
    await load()
  } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}
async function copy() {
  text.value = fixesMarkdown(open.value)
  const copied = await navigator.clipboard.writeText(text.value).then(() => true, () => false)
  note.value = t(copied ? 'ad.fh.fx.copied' : 'ad.fh.fx.not_copied', { n: open.value.length })
}
const d = (f: Fix, k: string) => String(f.detail[k] ?? '')
</script>

<template>
  <div class="card flush" data-testid="fh-fixes">
    <div class="head"><h3>{{ t('ad.fh.fx.title') }}</h3>
      <button class="btn small" :disabled="!open.length" data-testid="fh-fixes-copy" @click="copy">{{ t('ad.fh.fx.copy') }}</button></div>
    <p class="muted small fh-pad">{{ t('ad.fh.fx.hint') }}</p>
    <div v-if="error" class="banner bad fh-pad">{{ error }}</div>
    <div v-if="note" class="banner fh-pad" data-testid="fh-fixes-note">{{ note }}</div>
    <textarea v-if="text" class="fh-fix-text" readonly :value="text" data-testid="fh-fixes-text" />
    <div v-if="list && !open.length" class="muted small fh-pad" data-testid="fh-fixes-empty">{{ t('ad.fh.fx.empty') }}</div>
    <div v-for="g in byKind" :key="g.k" class="fh-fix-group">
      <h4 class="fh-pad">{{ t('ad.fh.fx.k.' + g.k) }} <span class="muted small">{{ t('ad.fh.fx.k_hint.' + g.k) }}</span></h4>
      <table class="data">
        <tbody><tr v-for="f in g.rows" :key="f.id" data-testid="fh-fix" :data-kind="f.kind">
          <td><b>{{ f.kind === 'wish' ? d(f, 'phrase') : f.kind === 'test' ? '“' + d(f, 'q') + '”' : f.title }}</b>
            <span v-if="f.again" class="fh-chip fh-again" data-testid="fh-fix-again">{{ t('ad.fh.fx.again') }}</span>
            <div class="muted small">{{ t('ad.fh.side.' + f.side) }}
              <template v-if="f.kind === 'broken_step'"> · <code>{{ d(f, 'anchor') }}</code></template>
              <template v-if="f.kind === 'hard' && d(f, 'where')"> · {{ d(f, 'where') }}</template>
              <template v-if="f.kind === 'test'"> → {{ f.title }} · {{ d(f, 'lang') }}</template>
              <template v-if="f.kind !== 'wish' && f.kind !== 'test'"> · <code>{{ f.entry }}</code></template></div>
            <div v-if="f.asked?.length" class="muted small">{{ f.asked.map(q => '“' + q + '”').join(' ') }}</div></td>
          <td class="right nowrap">{{ f.kind === 'test' ? '' : t('ad.fh.fx.people', { n: f.people }) }}</td>
          <td class="nowrap small muted">{{ t('ad.fh.fx.week', { d: f.week }) }}</td>
          <td class="nowrap"><button class="btn small" :disabled="busy" data-testid="fh-fix-done" @click="act(f, 'done')">{{ t('ad.fh.fx.done') }}</button>
            <button class="btn small link" :disabled="busy" data-testid="fh-fix-ignored" @click="act(f, 'ignored')">{{ t('ad.fh.fx.ignored') }}</button></td>
        </tr></tbody>
      </table>
    </div>
    <details v-if="done.length" class="fh-pad fh-fix-done">
      <summary class="small">{{ t('ad.fh.fx.handled', { n: done.length }) }}</summary>
      <div v-for="f in done" :key="f.id" class="small fh-fix-row" data-testid="fh-fix-handled">
        <span class="fh-chip">{{ t('ad.fh.fx.st.' + f.status) }}</span> {{ t('ad.fh.fx.k.' + f.kind) }} ·
        {{ f.kind === 'wish' ? d(f, 'phrase') : f.kind === 'test' ? d(f, 'q') : f.title }}
        <span v-if="f.by" class="muted">· {{ f.by }}</span>
        <button class="btn small link" :disabled="busy" data-testid="fh-fix-undo" @click="act(f, 'new')">{{ t('ad.fh.wi.new') }}</button>
      </div>
    </details>
    <div v-else-if="!list" class="muted fh-pad">…</div>
  </div>
</template>

<style scoped>
.fh-pad { padding: 0 12px; }
.fh-fix-group h4 { margin: 10px 0 4px; font-size: 13px; }
.fh-fix-text { width: calc(100% - 24px); margin: 0 12px 8px; min-height: 120px; font-family: monospace; font-size: 12px; }
.fh-again { background: #fde8e6; color: #a02c20; margin-left: 6px; }
.fh-fix-done { padding-bottom: 10px; }
.fh-fix-row { display: flex; gap: 6px; align-items: center; flex-wrap: wrap; padding: 2px 0; }
</style>
