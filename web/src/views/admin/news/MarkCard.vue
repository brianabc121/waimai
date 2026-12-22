<script setup lang="ts">
// The card of a mark in the text (docs/NEWS_DESK_DESIGN.md §6.2, 效果图 03):
// a fact to check — what the material says, "已核对，没问题 / 照来源改 /
// 打开原文"; one checked — who, when, on what, "取消核对"; one the material
// does not say — change it, add a source, or write another ground; words too
// like the material — say them again or quote them; a style note — its
// rule, what to write instead, "这处不改", "这条规则不对？". It opens under the
// words and closes with Esc or a click elsewhere.
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { t } from '../../../i18n'
import { fmtDateTime } from '../util'
import type { NewsFact, NewsFactState, NewsMark } from './newsAdmin'

const props = defineProps<{ mark: NewsMark; fact?: NewsFact; state?: NewsFactState; x: number; y: number; top: number; editable: boolean; url: string }>()
const emit = defineEmits<{ do: [string, string?]; close: [] }>()
const el = ref<HTMLElement | null>(null)
const basis = ref(props.fact?.basis ?? '')
const asking = ref(false)

// under the words, or over them when there is no room below
const W = 330
const style = computed(() => {
  const left = Math.max(8, Math.min(props.x, window.innerWidth - W - 8))
  const below = props.y + 8, room = window.innerHeight - below
  return room < 240 ? { left: left + 'px', bottom: window.innerHeight - props.top + 8 + 'px' } : { left: left + 'px', top: below + 'px' }
})
const rule = computed(() => props.mark.rule === 'word' ? t('ad.nw.d.st.word') : t('ad.nw.d.st.' + (props.mark.rule ?? '')))
const ruleHint = computed(() => {
  const r = props.mark.rule ?? ''
  if (r === 'word' || r === 'ai') return props.mark.hint ?? ''
  return t('ad.nw.d.st_hint.' + r, { want: props.mark.hint ?? '' })
})
const how = computed(() => props.fact?.how === 'other' ? t('ad.nw.d.mk.how_other') : props.fact?.how === 'fixed' ? t('ad.nw.d.mk.how_fixed') : t('ad.nw.d.mk.how_ok'))

function away(e: MouseEvent) { if (el.value && !el.value.contains(e.target as Node)) emit('close') }
function key(e: KeyboardEvent) { if (e.key === 'Escape') emit('close') }
onMounted(() => { setTimeout(() => document.addEventListener('mousedown', away, true)); document.addEventListener('keydown', key) })
onUnmounted(() => { document.removeEventListener('mousedown', away, true); document.removeEventListener('keydown', key) })
</script>

<template>
  <div ref="el" class="mkc" :class="'k-' + mark.kind" :style="style" role="dialog" data-testid="nf-mark-card" :data-kind="mark.kind">
    <button type="button" class="x" :aria-label="t('ad.nw.d.mk.close')" @click="emit('close')">×</button>

    <template v-if="mark.kind === 'fact'">
      <h5>{{ t('ad.nw.d.mk.fact') }}</h5>
      <p class="w">{{ mark.text }}</p>
      <p class="lbl">{{ t('ad.nw.d.mk.src') }}</p>
      <blockquote v-if="state?.src" data-testid="nf-mk-src">{{ state.src }}</blockquote>
      <p v-else class="muted">{{ t('ad.nw.d.mk.src_none') }}</p>
      <div v-if="editable" class="acts">
        <button type="button" class="btn primary sm" data-testid="nf-mk-ok" @click="emit('do', 'verify')">{{ t('ad.nw.d.mk.ok') }}</button>
        <button type="button" class="btn sm" data-testid="nf-mk-fix-src" @click="emit('do', 'select')">{{ t('ad.nw.d.mk.fix_src') }}</button>
        <a v-if="url" class="btn link sm" :href="url" target="_blank" rel="noopener">{{ t('ad.nw.d.mk.open') }} ↗</a>
      </div>
    </template>

    <template v-else-if="mark.kind === 'fact_ok'">
      <h5>✓ {{ t('ad.nw.d.mk.fact_ok') }}</h5>
      <p class="w">{{ mark.text }}</p>
      <p class="muted small" data-testid="nf-mk-who">{{ t('ad.nw.d.mk.who', { by: fact?.by || t('ad.nw.d.mk.you'), at: fact?.at ? fmtDateTime(fact.at) : t('ad.nw.d.mk.unsaved'), how }) }}</p>
      <p v-if="fact?.how === 'other' && fact.basis" class="basis">{{ fact.basis }}</p>
      <blockquote v-else-if="state?.src">{{ state.src }}</blockquote>
      <div v-if="editable" class="acts">
        <button type="button" class="btn sm" data-testid="nf-mk-undo" @click="emit('do', 'unverify')">{{ t('ad.nw.d.mk.undo') }}</button>
      </div>
    </template>

    <template v-else-if="mark.kind === 'nosrc'">
      <h5>{{ t('ad.nw.d.mk.nosrc') }}</h5>
      <p class="w">{{ mark.text }}</p>
      <p class="muted small">{{ t('ad.nw.d.mk.nosrc_hint') }}</p>
      <div v-if="editable && !asking" class="acts">
        <button type="button" class="btn sm" @click="emit('do', 'select')">{{ t('ad.nw.d.mk.change') }}</button>
        <button type="button" class="btn sm" @click="emit('do', 'sources')">{{ t('ad.nw.d.mk.add_src') }}</button>
        <button type="button" class="btn sm" data-testid="nf-mk-other" @click="asking = true">{{ t('ad.nw.d.mk.other') }}</button>
      </div>
      <div v-else-if="editable" class="ask">
        <textarea v-model="basis" rows="2" maxlength="200" :placeholder="t('ad.nw.d.mk.basis_ph')" data-testid="nf-mk-basis"></textarea>
        <div class="acts">
          <button type="button" class="btn primary sm" :disabled="!basis.trim()" data-testid="nf-mk-basis-save" @click="emit('do', 'basis', basis)">{{ t('ad.nw.d.mk.basis_save') }}</button>
          <button type="button" class="btn link sm" @click="asking = false">{{ t('ad.nw.d.mk.cancel') }}</button>
        </div>
      </div>
    </template>

    <template v-else-if="mark.kind === 'similar'">
      <h5>{{ t('ad.nw.d.mk.similar') }}</h5>
      <p class="w">{{ mark.text }}</p>
      <p class="muted small">{{ t('ad.nw.d.mk.similar_hint') }}</p>
      <div v-if="editable" class="acts">
        <button type="button" class="btn sm" @click="emit('do', 'select')">{{ t('ad.nw.d.mk.rewrite') }}</button>
        <button type="button" class="btn sm" data-testid="nf-mk-quote" @click="emit('do', 'quote')">{{ t('ad.nw.d.mk.quote') }}</button>
      </div>
    </template>

    <template v-else>
      <h5>{{ rule }}</h5>
      <p class="w">{{ mark.text }}</p>
      <p v-if="ruleHint" class="muted small">{{ ruleHint }}</p>
      <p v-if="mark.fix !== undefined" class="fix">{{ t('ad.nw.d.mk.fix_to') }} <b>{{ mark.fix || t('ad.nw.d.mk.fix_del') }}</b></p>
      <div v-if="editable" class="acts">
        <button v-if="mark.fix !== undefined" type="button" class="btn primary sm" data-testid="nf-mk-fix" @click="emit('do', 'fix')">{{ t('ad.nw.d.mk.fix') }}</button>
        <button type="button" class="btn sm" data-testid="nf-mk-skip" @click="emit('do', 'skip')">{{ t('ad.nw.d.mk.skip') }}</button>
        <button v-if="mark.rule !== 'ai'" type="button" class="btn link sm" data-testid="nf-mk-report" @click="emit('do', 'report')">{{ t('ad.nw.d.mk.report') }}</button>
      </div>
    </template>
  </div>
</template>

<style scoped>
.mkc { position: fixed; z-index: 60; width: 330px; max-width: calc(100vw - 16px); background: #fff; border: 1px solid #e3d9cc; border-radius: 12px;
  box-shadow: 0 10px 30px rgba(60, 40, 20, .18); padding: 12px 14px; display: grid; gap: 6px; font-size: 13.5px; line-height: 1.55; border-top: 4px solid #2f6fdf; }
.mkc.k-fact { border-top-color: #e0b000; }
.mkc.k-fact_ok { border-top-color: #3f9a4a; }
.mkc.k-nosrc, .mkc.k-similar { border-top-color: #c62828; }
.x { position: absolute; top: 6px; right: 8px; border: 0; background: none; font-size: 18px; color: #9a8b7d; cursor: pointer; }
h5 { margin: 0; font-size: 14px; color: #3d3027; padding-right: 20px; }
.w { margin: 0; font-weight: 600; color: #2b211b; }
.lbl { margin: 4px 0 0; font-size: 12px; color: #8a7767; }
blockquote { margin: 0; padding: 6px 10px; background: #faf6f0; border-left: 3px solid #d8c9b6; border-radius: 4px; color: #4a3d33; font-size: 13px; }
.basis { margin: 0; padding: 6px 10px; background: #eef7ee; border-radius: 6px; font-size: 13px; }
.fix { margin: 0; }
.acts { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 4px; align-items: center; }
.ask { display: grid; gap: 6px; }
.ask textarea { width: 100%; font: inherit; font-size: 13px; padding: 6px 8px; border: 1px solid #d8c9b6; border-radius: 8px; resize: vertical; }
</style>
