<script setup lang="ts">
// 题库 → AI 出题 (docs/TRAINING_EXAM_DESIGN.md §5.1 4): pick manuals, five
// questions of each with the answer, why and the step; they wait in "AI 草稿"
// until looked at. Each manual is one of the writing help's asks of the day
// (培训手册第五批).
import { computed, ref } from 'vue'
import { post } from '../../api'
import { has, t } from '../../i18n'
import { errText, trainingBase } from '../../training'
import './examStrings4'

interface Chapter { id: number; title: string; status: string; editable: boolean; steps: { id: number }[] }
const props = defineProps<{ bid: number; chapters: Chapter[]; left: number }>()
const emit = defineEmits<{ close: []; done: [n: number] }>()
const MAX = 5

interface Made { id: number; title: string; made: number; code?: string }
const picked = ref<number[]>([])
const busy = ref(false), error = ref('')
const result = ref<{ made: number; manuals: Made[] } | null>(null)
const can = computed(() => props.chapters.filter(c => c.id && c.editable && c.steps.length))
function toggle(id: number) {
  picked.value = picked.value.includes(id) ? picked.value.filter(x => x !== id) : picked.value.length < MAX ? [...picked.value, id] : picked.value
}
async function go() {
  busy.value = true; error.value = ''
  try {
    result.value = await post(`${trainingBase(props.bid)}/bank/ai`, { manuals: picked.value })
    emit('done', result.value!.made)
  } catch (e) { error.value = has('exm.ai.e.' + (e as { code?: string }).code) ? t('exm.ai.e.' + (e as { code?: string }).code) : errText(e) } finally { busy.value = false }
}
const why = (code?: string) => code && has('exm.ai.e.' + code) ? t('exm.ai.e.' + code) : code ?? ''
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <div class="sheet center exa" data-testid="bank-ai">
      <div class="sheet-head"><b>✨ {{ t('exm.ai.title') }}</b>
        <button class="btn link" :aria-label="t('close')" @click="emit('close')">×</button></div>
      <div class="sheet-body">
        <p class="muted small">{{ t('exm.ai.sub') }}</p>
        <div v-if="error" class="banner bad small">{{ error }}</div>
        <template v-if="result">
          <div class="banner ok" data-testid="bank-ai-done">{{ t('exm.ai.made', { n: result.made }) }}</div>
          <div v-for="m in result.manuals" :key="m.id" class="row between exa-row">
            <span>{{ m.title }}</span>
            <span :class="m.code ? 'bad small' : 'small'">{{ m.code ? why(m.code) : t('exm.ai.n_made', { n: m.made }) }}</span></div>
        </template>
        <template v-else>
          <p v-if="!can.length" class="muted">{{ t('exm.ai.none') }}</p>
          <label v-for="c in can" :key="c.id" class="row exa-row" :class="{ on: picked.includes(c.id) }" data-testid="bank-ai-manual" :data-id="c.id">
            <input type="checkbox" :checked="picked.includes(c.id)" :disabled="!picked.includes(c.id) && picked.length >= MAX" @change="toggle(c.id)" />
            <span class="grow">{{ c.title }}</span>
            <span v-if="c.status === 'draft'" class="ox-tag">{{ t('trn.st.draft') }}</span></label>
          <p class="small muted">{{ t('exm.ai.left', { n: left }) }} · {{ t('exm.ai.max', { n: MAX }) }}</p>
        </template>
      </div>
      <div class="sheet-foot row">
        <span class="grow"></span>
        <button class="btn" @click="emit('close')">{{ t(result ? 'exm.r.done' : 'trn.cancel') }}</button>
        <button v-if="!result" class="btn primary" :disabled="busy || !picked.length || picked.length > left" data-act="ai-go" @click="go">
          {{ busy ? t('exm.ai.working') : t('exm.ai.go') }}</button>
      </div>
    </div>
  </div>
</template>

<style>
.exa .sheet-head { display: flex; justify-content: space-between; align-items: center; }
.exa-row { gap: 10px; align-items: center; padding: 9px 10px; border: 1px solid var(--line); border-radius: 10px; margin-bottom: 6px; cursor: pointer; }
.exa-row.on { border-color: var(--brand); background: #fdf6f1; }
.exa-row .bad { color: var(--bad); }
</style>
