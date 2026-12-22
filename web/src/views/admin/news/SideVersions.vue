<script setup lang="ts">
// 版本 (docs/NEWS_DESK_DESIGN.md §11.2): on top the 修改稿 not out yet (to
// throw away) and what is out now, then each update before, who and when
// and what changed (the correction or the note). Any one is compared with
// what is out, and brought back: it becomes the 修改稿, out at 更新.
import { computed } from 'vue'
import { t } from '../../../i18n'
import { fmtDateTime } from '../util'
import type { NewsDeskArticle, NewsVersion } from './newsAdmin'

const props = defineProps<{ a: NewsDeskArticle; editable: boolean; dirty: boolean; busy: boolean }>()
const emit = defineEmits<{ diff: [NewsVersion | null]; restore: [number]; discard: [] }>()
const updates = computed(() => props.a.versions.filter(v => v.kind !== 'submit'))
const out = computed(() => props.a.status === 'published')
</script>

<template>
  <div class="vers" data-testid="nf-versions">
    <div v-if="out && (a.pending || dirty)" class="ver pend" data-testid="nf-ver-pending">
      <b>{{ t('ad.nw.d.vs.pending') }}</b>
      <small v-if="a.pending" class="muted">{{ a.pending.by }}<template v-if="a.pending_at"> · {{ fmtDateTime(a.pending_at) }}</template></small>
      <span class="row">
        <button type="button" class="btn sm" data-testid="nf-ver-pending-diff" @click="emit('diff', null)">{{ t('ad.nw.d.vs.diff') }}</button>
        <button v-if="editable && a.pending && !a.pending_review" type="button" class="btn link sm del" :disabled="busy" @click="emit('discard')">{{ t('ad.nw.d.vs.discard') }}</button>
      </span>
    </div>
    <div v-if="out" class="ver live" data-testid="nf-ver-live">
      <b>{{ t('ad.nw.d.vs.live', { n: updates.length + 1 }) }}</b>
      <small class="muted">{{ fmtDateTime(a.modified_at ?? a.published_at ?? a.updated_at) }}</small>
    </div>
    <p v-if="!updates.length" class="muted">{{ t('ad.nw.v.none') }}</p>
    <div v-for="(v, i) in updates" :key="v.id" class="ver" data-testid="nf-ver" :data-id="v.id">
      <b>v{{ updates.length - i }} · {{ v.title }}</b>
      <small class="muted">{{ t('ad.nw.v.by', { by: v.by || '—', at: fmtDateTime(v.at) }) }}<i v-if="v.fact_changed" class="tag">{{ t('ad.nw.d.vs.fact') }}</i></small>
      <span v-if="v.note">{{ v.note }}</span>
      <span class="row">
        <button type="button" class="btn sm" data-testid="nf-ver-diff" @click="emit('diff', v)">{{ t('ad.nw.d.vs.diff') }}</button>
        <button v-if="editable && out && !a.pending_review" type="button" class="btn sm" :disabled="busy" data-testid="nf-ver-restore" @click="emit('restore', v.id)">{{ t('ad.nw.d.vs.restore') }}</button>
      </span>
    </div>
    <template v-if="a.corrections.length"><b>{{ t('ad.nw.corrections') }}</b>
      <div v-for="(c, i) in a.corrections" :key="i" class="ver"><small class="muted">{{ fmtDateTime(c.at) }}</small><span>{{ c.note }}</span></div></template>
    <small class="muted">{{ t('ad.nw.times', { made: fmtDateTime(a.created_at), changed: fmtDateTime(a.updated_at) }) }}</small>
    <small v-if="a.published_at" class="muted">{{ t('ad.nw.col.time') }} {{ fmtDateTime(a.published_at) }}</small>
  </div>
</template>

<style scoped>
.vers { display: grid; gap: 8px; }
.vers > p { margin: 0; }
.ver { display: grid; gap: 3px; padding: 8px 0; border-top: 1px solid var(--line); }
.ver.pend { background: #fff7e8; border-radius: 10px; padding: 8px 10px; border: 0; }
.ver.live b { color: #2f6b2f; }
.row { display: flex; gap: 6px; flex-wrap: wrap; align-items: center; }
.tag { font-style: normal; margin-inline-start: 6px; font-size: 11px; background: #fde2e2; color: #9b1c1c; border-radius: 4px; padding: 0 5px; }
.del { color: var(--bad); }
</style>
