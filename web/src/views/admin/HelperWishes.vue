<script setup lang="ts">
// 想要的功能, on the 成长 tab (docs/HELPER_GROW_DESIGN.md ZS63, 效果图 07,
// 第三批上): what people look for that the app does not have, the most asked
// first. The platform marks one 没有 (a card then says "现在还没有这个功能，
// 已经帮你记下了" to those who ask), plans it or ignores it; until then the
// hippo says it noted it.
import { ref, watch } from 'vue'
import { get, post } from '../../api'
import { t } from '../../i18n'
import { fmtDate } from './util'
import { WISH_STATUSES, type Side, type Wish, type WishStatus } from './helperAdmin'

const props = defineProps<{ side: Side | '' }>()
const emit = defineEmits<{ ran: [] }>()
const list = ref<Wish[] | null>(null), status = ref<WishStatus | ''>('new')
const error = ref(''), busy = ref(false)
let turn = 0
async function load() {
  const n = ++turn
  try {
    const v = await get<{ items: Wish[] }>(`/admin/helper/wishes?side=${props.side}&status=${status.value}`)
    if (n === turn) { list.value = v.items; error.value = '' }
  } catch (e) { if (n === turn) error.value = (e as Error).message }
}
watch(() => [props.side, status.value], load, { immediate: true })
defineExpose({ load })
// the title of the 没有 card, which everybody of that side reads: the phrase, or the platform's own words
const none = ref<{ id: number; title: string } | null>(null)
function askNone(w: Wish) { none.value = { id: w.id, title: w.lang === 'zh' ? [...w.phrase].slice(0, 40).join('') : '' } }
async function act(w: Wish, a: 'none' | 'planned' | 'ignored' | 'new') {
  if (busy.value) return
  busy.value = true
  try {
    await post<Wish>(`/admin/helper/wishes/${w.id}/${a}`, a === 'none' ? { title: none.value?.title.trim() } : undefined)
    none.value = null
    await load()
    emit('ran')
  } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}
const fmtN = (n: number) => String(Math.round(n * 10) / 10)
</script>

<template>
  <div class="card flush" data-testid="fh-wishes">
    <div class="head"><h3>{{ t('ad.fh.wi.title') }}</h3></div>
    <p class="muted small fh-pad">{{ t('ad.fh.wi.hint') }}</p>
    <div v-if="error" class="banner bad fh-pad">{{ error }}</div>
    <div class="fh-pad fh-chips fh-wish-filter">
      <button class="fh-chip" :class="{ on: !status }" @click="status = ''">{{ t('ad.fh.l.all') }}</button>
      <button v-for="s in WISH_STATUSES" :key="s" class="fh-chip" :class="{ on: status === s }" :data-testid="'fh-wish-st-' + s" @click="status = s">{{ t('ad.fh.wi.st.' + s) }}</button>
    </div>
    <div v-if="list && !list.length" class="muted small fh-pad" data-testid="fh-wishes-empty">{{ t('ad.fh.wi.empty') }}</div>
    <div v-else-if="list" class="fh-wish-list">
      <table class="data">
        <thead><tr><th>{{ t('ad.fh.wi.what') }}</th><th class="right">{{ t('ad.fh.wi.people') }}</th><th class="right">{{ t('ad.fh.wi.stores') }}</th>
          <th>{{ t('ad.fh.wi.where') }}</th><th>{{ t('ad.fh.wi.when') }}</th><th>{{ t('ad.fh.wi.act') }}</th></tr></thead>
        <tbody><tr v-for="w in list" :key="w.id" data-testid="fh-wish" :data-id="w.id">
          <td><b data-testid="fh-wish-phrase">{{ w.phrase }}</b>
            <div v-if="w.asked.length" class="muted small">{{ w.asked.slice(0, 3).map(q => '“' + q.text + '”').join(' ') }}</div>
            <div v-if="w.support" class="small fh-sup">{{ t('ad.fh.wi.support') }}</div>
            <div v-if="w.card" class="small muted" data-testid="fh-wish-card">{{ t('ad.fh.wi.card', { t: w.card.title }) }}</div></td>
          <td class="right">{{ fmtN(w.people) }}</td>
          <td class="right">{{ w.stores }}<span v-if="w.side === 'customer'" class="muted small"> {{ t('ad.fh.wi.devices') }}</span></td>
          <td class="small">{{ t('ad.fh.side.' + w.side) }}<div v-if="w.pages.length" class="muted">{{ w.pages.join('、') }}</div></td>
          <td class="nowrap small">{{ fmtDate(w.first_at) }} · {{ fmtDate(w.last_at) }}</td>
          <td class="fh-wish-acts">
            <span class="fh-chip" :class="'w-' + w.status" data-testid="fh-wish-status">{{ t('ad.fh.wi.st.' + w.status) }}</span>
            <template v-if="w.status === 'new'">
              <button v-if="!w.card" class="btn small" :disabled="busy" data-testid="fh-wish-none" @click="askNone(w)">{{ t('ad.fh.wi.none') }}</button>
              <button class="btn small" :disabled="busy" data-testid="fh-wish-planned" @click="act(w, 'planned')">{{ t('ad.fh.wi.planned') }}</button>
              <button class="btn small link" :disabled="busy" data-testid="fh-wish-ignored" @click="act(w, 'ignored')">{{ t('ad.fh.wi.ignored') }}</button>
            </template>
            <button v-else class="btn small link" :disabled="busy" data-testid="fh-wish-undo" @click="act(w, 'new')">{{ t('ad.fh.wi.new') }}</button>
            <form v-if="none && none.id === w.id && w.status === 'new'" class="fh-wish-none" @submit.prevent="act(w, 'none')">
              <label class="small">{{ t('ad.fh.wi.none_t') }}<input v-model="none.title" maxlength="40" required data-testid="fh-wish-none-title"></label>
              <p class="muted small">{{ t('ad.fh.wi.none_q') }}</p>
              <button class="btn small primary" :disabled="busy || !none.title.trim()" data-testid="fh-wish-none-ok">{{ t('ad.fh.wi.none_ok') }}</button>
              <button type="button" class="btn small link" :disabled="busy" @click="none = null">{{ t('cancel') }}</button>
            </form>
            <div v-if="w.by" class="muted small">{{ t('ad.fh.wi.by', { u: w.by }) }}</div>
          </td>
        </tr></tbody>
      </table>
    </div>
    <div v-else class="muted fh-pad">…</div>
  </div>
</template>

<style scoped>
.fh-pad { padding: 0 12px; }
.fh-wish-filter { padding-bottom: 8px; }
.fh-wish-filter button.fh-chip { border: 0; cursor: pointer; }
.fh-wish-list { overflow-x: auto; }
.fh-wish-none { flex: 1 0 100%; margin-top: 4px; }
.fh-wish-none input { display: block; width: 100%; min-width: 180px; margin-top: 2px; }
.fh-wish-none p { margin: 4px 0; white-space: normal; }
.fh-wish-acts { display: flex; flex-wrap: wrap; gap: 4px 6px; align-items: center; }
.fh-chip.w-new { background: #fff3d6; color: #8a5a12; } .fh-chip.w-planned { background: #e5eefb; color: #1f4f8f; }
.fh-chip.w-none_card { background: #eef0f2; } .fh-chip.w-ignored { background: #eef0f2; color: #6b7280; }
.fh-sup { color: #8a5a12; }
</style>
