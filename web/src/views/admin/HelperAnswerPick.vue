<script setup lang="ts">
// The platform's own lines on a helper question taken to its support
// (docs/HELPER_GROW_DESIGN.md ZS55): what the 👎 said was wrong (ZS54), what
// the person found on their own after (ZS53), and 答案是…: the answer as the
// platform's support knows it, one to three places of the catalog, or "the
// system has no such feature", or "it is a fault". A link of the system the
// support pasted in its reply after the card is offered as 是这条吗？, and
// counts only once pressed. Nothing here is money.
import { computed, ref, watch } from 'vue'
import { get, post } from '../../api'
import { t } from '../../i18n'
import type { HelperBit } from '../../cards'
import { catalog, titleOf as catTitle } from '../../help/catalog'
import { pageOf } from '../../help/taught'
import './helperAdmin'
import type { Added, Pick } from './helperAdmin'

const props = defineProps<{ party: string; ask: number; bit: HelperBit; links: string[] }>()

// chosen is what is kept; draft what the open box has until 保存: closed
// without it the card said what nobody kept, and the next press kept it
// (review 1184f67 F31-6)
interface Ref { id: string; title: string }
const as = ref(props.bit.support_as ?? '')
const chosen = ref<Ref[]>(props.bit.support.map(x => ({ id: x.id, title: x.title })))
const draft = ref<Ref[]>([])
watch(() => props.bit, b => { as.value = b.support_as ?? ''; chosen.value = b.support.map(x => ({ id: x.id, title: x.title })) })

const open = ref(false), busy = ref(false), error = ref(''), find = ref('')
const picks = ref<Pick[]>([])
async function show() {
  open.value = !open.value
  draft.value = [...chosen.value]
  find.value = ''
  if (open.value && !picks.value.length) {
    try { picks.value = (await get<Added>(`/admin/helper/added?side=${props.bit.side}`)).entries } catch (e) { error.value = (e as Error).message }
  }
}
const found = computed(() => {
  const q = find.value.trim().toLowerCase()
  if (!q) return []
  return picks.value.filter(p => !draft.value.some(c => c.id === p.id) && (p.title.toLowerCase().includes(q) || p.where.toLowerCase().includes(q) || p.id.includes(q))).slice(0, 6)
})
function add(p: Pick) { if (draft.value.length < 3) draft.value = [...draft.value, { id: p.id, title: p.title }]; find.value = '' }
const drop = (id: string) => { draft.value = draft.value.filter(c => c.id !== id) }

async function save(body: { entries?: string[]; none?: boolean; bug?: boolean }) {
  busy.value = true; error.value = ''
  try {
    const m = await post<{ as: '' | 'entries' | 'none' | 'bug'; entries: { id: string; title: string }[] }>(`/admin/support/${props.party}/helper-asks/${props.ask}/answer`, { entries: [], ...body })
    as.value = m.as; chosen.value = m.entries; open.value = false
    linked.value = [] // answered: not asked again until another link (F31-5)
  } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}

// 是这条吗？: the page a link of the system pasted after the card leads to, while
// there is room for it (three at most: a fourth was sent and not kept, review
// 1184f67 F31-4) and the support has not said there is no such thing
const linked = ref<Ref[]>([])
const hint = computed(() => as.value === 'none' || as.value === 'bug' || chosen.value.length >= 3 ? null
  : linked.value.find(l => !chosen.value.some(c => c.id === l.id)) ?? null)
watch(() => props.links.join(' '), async now => {
  linked.value = []
  if (!props.links.length) return
  const cat = await catalog(props.bit.side).catch(() => null)
  if (!cat || props.links.join(' ') !== now) return
  for (const l of props.links) {
    let u: URL
    try { u = new URL(l, location.origin) } catch { continue }
    if (u.origin !== location.origin) continue
    const e = pageOf(cat.entries, u.pathname, u.searchParams, u.hash, '')
    if (e && !linked.value.some(l => l.id === e.id)) linked.value.push({ id: e.id, title: catTitle(cat, e) })
  }
}, { immediate: true })

const markText = computed(() => as.value === 'none' ? t('ad.fh.sp.none') : as.value === 'bug' ? t('ad.fh.sp.bug')
  : as.value === 'entries' ? t('ad.fh.sp.is', { e: chosen.value.map(c => '「' + c.title + '」').join('') }) : '')
const taughtText = computed(() => {
  const b = props.bit
  if (!b.taught || !b.taught_entry) return ''
  return t('ad.fh.sp.taught_' + b.taught, { e: b.taught_entry.title })
})
</script>

<template>
  <div class="hap" data-testid="card-helper-platform">
    <small v-if="bit.wrong" data-testid="card-helper-wrong">{{ t('ad.fh.sp.wrong', { w: t('ad.fh.w.' + bit.wrong) }) }}</small>
    <small v-if="taughtText" data-testid="card-helper-taught">{{ taughtText }}</small>
    <small v-if="markText" class="mk" data-testid="card-helper-mark">{{ markText }}</small>
    <div v-if="hint && !open" class="hap-row">
      <button type="button" class="btn small" :disabled="busy" data-testid="card-helper-hint" @click="save({ entries: [...chosen.map(c => c.id), hint.id] })">
        {{ t('ad.fh.sp.hint', { e: hint.title }) }}</button>
    </div>
    <div class="hap-row">
      <button type="button" class="btn small" :aria-expanded="open" data-testid="card-helper-answer" @click="show">{{ t(as ? 'ad.fh.sp.change' : 'ad.fh.sp.answer') }}</button>
    </div>
    <div v-if="open" class="hap-box" data-testid="card-helper-pick">
      <div v-if="draft.length" class="hap-chips">
        <span v-for="c in draft" :key="c.id" class="hap-chip">{{ c.title }}
          <button type="button" :aria-label="t('ad.fh.sp.drop')" @click="drop(c.id)">×</button></span>
      </div>
      <input v-if="draft.length < 3" v-model="find" type="search" :placeholder="t('ad.fh.sp.find')" :aria-label="t('ad.fh.sp.find')" data-testid="card-helper-find">
      <ul v-if="found.length" class="hap-found">
        <li v-for="p in found" :key="p.id"><button type="button" data-testid="card-helper-found" :data-id="p.id" @click="add(p)"><b>{{ p.title }}</b><small>{{ p.where }}</small></button></li>
      </ul>
      <div class="hap-row">
        <button type="button" class="btn small primary" :disabled="busy || !draft.length" data-testid="card-helper-save" @click="save({ entries: draft.map(c => c.id) })">{{ t('ad.fh.sp.save') }}</button>
        <button type="button" class="btn small" :disabled="busy" data-testid="card-helper-none" @click="save({ none: true })">{{ t('ad.fh.sp.none_btn') }}</button>
        <button type="button" class="btn small" :disabled="busy" data-testid="card-helper-bug" @click="save({ bug: true })">{{ t('ad.fh.sp.bug_btn') }}</button>
        <button v-if="as" type="button" class="btn small" :disabled="busy" data-testid="card-helper-clear" @click="save({})">{{ t('ad.fh.sp.clear') }}</button>
      </div>
    </div>
    <small v-if="error" class="err">{{ error }}</small>
  </div>
</template>

<style scoped>
.hap { display: flex; flex-direction: column; gap: 4px; margin-top: 4px; }
.hap .mk { color: #2a6b3a; }
.hap .err { color: var(--red, #a02c20); }
.hap-row { display: flex; flex-wrap: wrap; gap: 6px; }
.hap-box { display: flex; flex-direction: column; gap: 6px; padding: 8px; border: 1px solid #eadfcd; border-radius: 8px; background: #fffdf8; }
.hap-box input { width: 100%; }
.hap-chips { display: flex; flex-wrap: wrap; gap: 4px; }
.hap-chip { display: inline-flex; align-items: center; gap: 4px; padding: 0 6px; border-radius: 10px; background: #f4ead8; font-size: 12px; line-height: 22px; }
.hap-chip button { border: 0; background: none; cursor: pointer; padding: 0; }
.hap-found { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 2px; }
.hap-found button { width: 100%; text-align: left; border: 0; background: #fff; padding: 4px 6px; border-radius: 6px; cursor: pointer; display: flex; flex-direction: column; }
.hap-found button:hover { background: #f8f0e2; }
.hap-found small { color: #8a7a66; }
</style>
