<script setup lang="ts">
// The quiz at the end of a manual (docs/TRAINING_DESIGN.md §6.6, §8.3): one
// question a screen; handed in, the server marks it and answers which were
// right with the right answers; passed, the manual is learned (when every
// step was read); not passed, it is taken again at once.
import { computed, reactive, ref } from 'vue'
import { post } from '../../api'
import { t } from '../../i18n'
import { errText, fileUrl, trText, type TProgress, type TQuestionRead, type TQuizResult, type TRead } from '../../training'
import './checkStrings'

const props = defineProps<{ id: number; read: TRead; original: boolean }>()
const emit = defineEmits<{ done: [p: TProgress]; step: [n: number]; back: [] }>()

const questions = computed(() => props.read.quiz?.questions ?? [])
const total = computed(() => questions.value.length)
const idx = ref(0)
const answers = reactive<Record<string, number[]>>({})
const result = ref<TQuizResult | null>(null)
const busy = ref(false), error = ref('')
const q = computed<TQuestionRead | null>(() => questions.value[idx.value] ?? null)

const tx = (key: string, orig?: string) => trText(props.read, key, orig, props.original)
const opts = (x: TQuestionRead) => x.kind === 'yesno' ? [t('trn.q.yes'), t('trn.q.no')] : (x.options ?? []).map((o, i) => tx(`q${x.id}.o${i}`, o))
const chosen = (x: TQuestionRead, i: number) => (answers[x.id] ?? []).includes(i)
function choose(x: TQuestionRead, i: number) {
  const a = answers[x.id] ?? []
  answers[x.id] = x.kind === 'many' ? (a.includes(i) ? a.filter(k => k !== i) : [...a, i]) : [i]
}
const answered = (x: TQuestionRead | null) => !!x && (answers[x.id]?.length ?? 0) > 0
const allAnswered = computed(() => questions.value.every(answered))
const pic = (x: TQuestionRead) => !!x.picture && props.read.files[x.picture]?.state === 'ready'

async function submit() {
  busy.value = true; error.value = ''
  try {
    result.value = await post<TQuizResult>(`/work/training/${props.id}/quiz`, { answers: { ...answers } })
    emit('done', result.value.progress)
    window.scrollTo({ top: 0 })
  } catch (e) { error.value = errText(e) } finally { busy.value = false }
}
function restart() {
  for (const k of Object.keys(answers)) delete answers[k]
  result.value = null; idx.value = 0; error.value = ''
}
const right = (x: TQuestionRead) => !!result.value?.right[String(x.id)]
const answerText = (x: TQuestionRead) => (result.value?.answers[String(x.id)] ?? []).map(i => opts(x)[i]).join(t('trn.ver.sep'))
const steps = (ns: number[]) => ns.join(t('trn.ver.sep'))
</script>

<template>
  <div class="trq" data-testid="quiz">
    <template v-if="!result && q">
      <div class="trd-bar"><i :style="{ width: ((idx + 1) / total * 100) + '%' }"></i></div>
      <div class="trq-body" :data-q="idx + 1">
        <span class="trq-n">{{ t('trn.q.title') }} · {{ idx + 1 }} / {{ total }}</span>
        <img v-if="pic(q)" class="trq-pic" :src="fileUrl(q.picture!)" alt="" draggable="false" />
        <h2>{{ tx('q' + q.id, q.text) }}</h2>
        <span v-if="q.kind === 'many'" class="small muted">{{ t('trn.q.pick_n', { n: q.many ?? 2 }) }}</span>
        <div class="trq-opts">
          <button v-for="(o, i) in opts(q)" :key="i" type="button" class="trq-opt" :class="[q.kind, { on: chosen(q, i) }]" :data-opt="i" @click="choose(q, i)">
            <span class="box">{{ chosen(q, i) ? '✓' : '' }}</span><span>{{ o }}</span></button>
        </div>
      </div>
      <div v-if="error" class="trd-pad"><div class="banner bad small" data-testid="quiz-error">{{ error }}</div></div>
      <footer class="trd-foot">
        <button class="btn" data-act="q-prev" @click="idx === 0 ? emit('back') : idx--">{{ idx === 0 ? t('trn.q.to_manual') : t('trn.r.prev') }}</button>
        <button v-if="idx < total - 1" class="btn primary grow" :disabled="!answered(q)" data-act="q-next" @click="idx++">{{ t('trn.r.next') }}</button>
        <button v-else class="btn primary grow" :disabled="busy || !allAnswered" data-act="q-submit" @click="submit">{{ t('trn.q.submit') }}</button>
      </footer>
    </template>
    <template v-else-if="result">
      <div class="trq-body">
        <div class="trq-score" :class="result.passed ? 'ok' : 'bad'" data-testid="quiz-score" :data-passed="result.passed ? '1' : '0'">
          <b>{{ result.score }}%</b>
          <span>{{ result.passed ? t('trn.q.passed') : t('trn.q.failed', { pass: result.pass }) }}</span></div>
        <div v-if="result.passed && result.missing?.length" class="banner warn small" data-testid="quiz-missing">
          {{ t('trn.q.missing', { list: steps(result.missing) }) }}
          <button class="btn small" data-act="q-read" @click="emit('step', result.missing[0])">{{ t('trn.q.go_read') }}</button></div>
        <div v-else-if="result.passed && result.progress.done" class="banner ok small" data-testid="quiz-learned">{{ t('trn.r.done_ok') }}</div>
        <div v-for="(x, i) in questions" :key="x.id" class="trq-review" :class="{ wrong: !right(x) }" data-testid="quiz-review" :data-right="right(x) ? '1' : '0'">
          <span>{{ right(x) ? '✓' : '✗' }} {{ i + 1 }}. {{ tx('q' + x.id, x.text) }}</span>
          <span v-if="!right(x)" class="ans">{{ t('trn.q.answer', { a: answerText(x) }) }}</span>
        </div>
      </div>
      <footer class="trd-foot">
        <template v-if="!result.passed">
          <button class="btn" data-act="q-manual" @click="emit('back')">{{ t('trn.q.to_manual') }}</button>
          <button class="btn primary grow" data-act="q-again" @click="restart">{{ t('trn.q.again') }}</button>
        </template>
        <button v-else class="btn primary grow" data-act="q-close" @click="emit('back')">{{ t('trn.q.close') }}</button>
      </footer>
    </template>
  </div>
</template>
