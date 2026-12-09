<script setup lang="ts">
// "学习 → 考试" (docs/TRAINING_EXAM_DESIGN.md §7.2, 效果图 05 right): the
// exams to take (the nearest due first, the tries left), the certificates,
// the exams taken.
import { onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { locale, t } from '../../i18n'
import { errText } from '../../training'
import { examErr, examTitle, loadMyExams, md, myExams, type MyExam } from './exams'
import './examStrings'
import './examStrings2'
import './examStrings3'

const props = defineProps<{ place: 'work' | 'office' }>()
const emit = defineEmits<{ count: [n: number] }>()
const router = useRouter()
const error = ref('')
async function load() {
  try {
    const x = await loadMyExams(locale.value)
    error.value = ''
    emit('count', x.pending.filter(e => e.left > 0 || e.open).length)
  } catch (e) { error.value = examErr(e) ?? errText(e) }
}
onMounted(load)
watch(locale, load)
const open = (e: { id: number }) => router.push(props.place === 'work' ? `/work/exam/${e.id}` : `/merchant/training/exam/${e.id}`)
const soon = (e: MyExam) => e.overdue || e.due_soon
const last = (e: MyExam) => e.history[0]
</script>

<template>
  <div class="trl exh" data-testid="exams-home">
    <div v-if="error" class="banner bad">{{ error }}</div>
    <template v-if="myExams">
      <h3 class="trl-h">{{ t('exm.w.pending') }}<em v-if="myExams.pending.length" class="exh-n">{{ myExams.pending.length }}</em></h3>
      <div v-if="!myExams.pending.length" class="trl-empty muted" data-testid="exams-none">{{ t('exm.w.none') }}</div>
      <div v-for="e in myExams.pending" :key="e.id" class="trl-item must exh-card" :class="{ soon: soon(e) }" data-testid="exam-pending" :data-id="e.id">
        <span class="trl-main">
          <b>{{ examTitle(e) }}<em v-if="e.renew" class="exh-renew" data-testid="exam-renew">{{ t('exm.w.renew') }}</em></b>
          <span v-if="e.renew && e.due_on" class="small exh-renew-note">{{ t('exm.w.renew_note', { day: md(e.due_on) }) }}</span>
          <span class="small muted">{{ t('exm.w.rules', { n: e.questions, m: e.minutes, p: e.pass }) }}</span>
          <span class="small"><b v-if="e.due_on" class="trl-due" :class="{ late: e.overdue, soon: soon(e) }">{{ e.overdue ? t('trn.my.overdue', { day: md(e.due_on) }) : t('exm.w.by', { day: md(e.due_on) }) }}</b>
            <template v-if="e.waiting"> · {{ t('exm.w.waiting') }}</template>
            <template v-else> · {{ t('exm.w.left', { n: e.left }) }}</template>
            <template v-if="last(e)"> · {{ t('exm.w.last', { s: last(e).score ?? 0 }) }}</template></span>
          <span class="row exh-acts">
            <button class="btn primary small grow" data-act="take" :disabled="e.waiting && !e.open" @click="open(e)">{{ e.open ? t('exm.w.resume') : t('exm.w.start') }}</button></span>
        </span>
      </div>

      <template v-if="myExams.certs.length">
        <h3 class="trl-h">{{ t('exm.w.certs') }}</h3>
        <button v-for="c in myExams.certs" :key="c.exam" class="trl-item exh-cert" :class="{ expired: c.expired }" data-testid="exam-cert-item" @click="open({ id: c.exam })">
          <span class="exq-medal">🏅</span>
          <span class="trl-main"><b>{{ examTitle(c) }}</b>
            <span class="small">{{ t('exm.w.cert_sub', { s: c.score }) }} · {{ c.expired ? t('exm.c.expired') : c.valid_to ? t('exm.w.valid_to', { day: c.valid_to }) : t('exm.c.forever') }}
              <em v-if="c.renewing" class="exh-renew">{{ t('exm.c.renewing') }}</em></span></span>
          <span class="rtl-flip muted">›</span></button>
      </template>

      <template v-if="myExams.done.filter(e => !e.passed_at).length">
        <h3 class="trl-h">{{ t('exm.w.taken') }}</h3>
        <button v-for="e in myExams.done.filter(x => !x.passed_at)" :key="e.id" class="trl-item" @click="open(e)">
          <span class="trl-main"><b>{{ examTitle(e) }}</b>
            <span class="small muted">{{ t('exm.w.best', { s: e.best ?? 0 }) }} · {{ t('exm.w.n_tries', { n: e.history.length }) }}</span></span>
          <span class="rtl-flip muted">›</span></button>
      </template>
    </template>
  </div>
</template>

<style>
.exh-n { font-style: normal; display: inline-grid; place-items: center; min-width: 18px; height: 18px; border-radius: 9px; background: var(--bad); color: #fff; font-size: 11px; margin-inline-start: 6px; padding: 0 5px; }
.exh-card { cursor: default; }
.exh-acts { gap: 8px; margin-top: 6px; }
.exh-cert { background: #fffaf0; border-color: #ecd49a; }
.exh-cert.expired { background: #f6f6f6; border-color: var(--line); }
.exq-medal { font-size: 30px; }
.exh-renew { font-style: normal; font-size: 11px; font-weight: 600; background: #fdf0d8; color: #8a5a00; border-radius: 4px; padding: 1px 6px; margin-inline-start: 6px; vertical-align: 2px; }
.exh-renew-note { color: #8a5a00; }
</style>
