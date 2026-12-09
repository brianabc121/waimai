<script setup lang="ts">
// 培训手册 → 考试 (docs/TRAINING_EXAM_DESIGN.md §8, 效果图 01): three parts,
// 考试 | 题库 | 成绩. The exams: what is running, who is still to pass, the
// share passed this month, the people whose tries all failed; an exam a row
// with where its questions come from, its rules, who takes it, how it goes
// (passed / failed / not yet), the average, how long a pass holds.
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { del, get, post } from '../../api'
import { t } from '../../i18n'
import { errText, trainingBase } from '../../training'
import BankTab from './BankTab.vue'
import ExamScores from './ExamScores.vue'
import { examErr, md, type TExam, type TExams } from './exams'
import './examStrings'
import './examStrings2'

const props = defineProps<{ bid: number; viewing: boolean }>()
const emit = defineEmits<{ stuck: [n: number] }>()
const route = useRoute(), router = useRouter()
const base = trainingBase(props.bid)
type Part = 'exams' | 'bank' | 'scores'
const part = computed<Part>(() => route.query.tab === 'bank' ? 'bank' : (['bank', 'scores'].includes(String(route.query.part)) ? route.query.part as Part : 'exams'))
const pick = (p: Part) => router.replace({ query: { tab: 'exam', part: p } })

const data = ref<TExams | null>(null)
const error = ref(''), note = ref(''), busy = ref(false)
async function load() {
  if (props.viewing) return
  try { data.value = await get<TExams>(`${base}/exams`); error.value = ''; emit('stuck', data.value.stuck) } catch (e) { error.value = examErr(e) ?? errText(e) }
}
onMounted(load)
async function act(f: () => Promise<unknown>, done?: string) {
  error.value = ''; note.value = ''; busy.value = true
  try { await f(); if (done) note.value = done; await load() } catch (e) { error.value = examErr(e) ?? errText(e) } finally { busy.value = false }
}

const manualN = (e: TExam) => e.all_bank ? t('exm.x.all_bank') : e.scope.length === 1
  ? (data.value?.manuals.find(m => m.id === e.scope[0].manual)?.title || t('exm.others')) : t('exm.x.n_manuals', { n: e.scope.length })
const who = (e: TExam) => e.rules.map(r => r.target === 'role' ? t('role.' + r.ref) : r.target === 'all' || r.target === 'new_hire'
  ? t('trn.must.t.' + r.target) : r.name || t('trn.post.' + r.ref)).join('、')
const bar = (e: TExam) => {
  const n = Math.max(1, e.takers)
  return { p: e.passed / n * 100, f: e.failed / n * 100 }
}
const due = (e: TExam) => e.due_date ? md(e.due_date) : e.due_days ? t('exm.x.in_days', { n: e.due_days }) : '—'
const stateText = (e: TExam) => t('exm.st.' + e.status)
const statePill = (e: TExam) => e.status === 'live' ? 'ok' : e.status === 'draft' ? 'warn' : ''
const edit = (e: TExam) => router.push(`/merchant/training/exams/${e.id}`)
const scores = () => pick('scores')
const copy = (e: TExam) => act(async () => {
  const c = await post<TExam>(`${base}/exams/${e.id}/copy`)
  await router.push(`/merchant/training/exams/${c.id}`)
})
const nudge = (e: TExam) => act(async () => {
  const r = await post<{ reminded: number }>(`${base}/exams/${e.id}/nudge`)
  note.value = t('exm.x.nudged', { n: r.reminded })
})
const end = (e: TExam) => { if (confirm(t('exm.x.end_ask', { title: e.title }))) void act(() => post(`${base}/exams/${e.id}/end`), t('exm.x.ended')) }
const drop = (e: TExam) => { if (confirm(t('exm.x.delete_ask', { title: e.title }))) void act(() => del(`${base}/exams/${e.id}`)) }
const drafts = computed(() => (data.value?.exams ?? []).filter(e => e.status === 'draft').length)
const ended = computed(() => (data.value?.exams ?? []).filter(e => e.status === 'ended').length)
</script>

<template>
  <div class="exm-tab" data-testid="exams-tab">
    <div class="row exm-parts">
      <div class="exb-seg" role="tablist">
        <button v-for="p in (['exams', 'bank', 'scores'] as const)" :key="p" type="button" :class="{ on: part === p }" :data-part="p" @click="pick(p)">
          {{ t('exm.part.' + p) }}</button>
      </div>
      <span class="grow"></span>
      <button v-if="part === 'exams' && !viewing" class="btn primary" data-testid="exam-new" @click="router.push('/merchant/training/exams/new')">＋ {{ t('exm.x.new') }}</button>
    </div>
    <BankTab v-if="part === 'bank'" :bid="bid" :viewing="viewing" />
    <ExamScores v-else-if="part === 'scores'" :bid="bid" :viewing="viewing" @stuck="emit('stuck', $event)" />
    <template v-else>
      <div v-if="viewing" class="banner info">{{ t('trn.platform_note') }}</div>
      <div v-if="note" class="banner ok" data-testid="exam-note">{{ note }}</div>
      <div v-if="error" class="banner bad" data-testid="exam-error">{{ error }}</div>
      <template v-if="data">
        <div class="ox-stats">
          <div class="ox-stat"><span class="l">{{ t('exm.x.live') }}</span><b class="v" data-testid="exam-live">{{ data.live }}</b>
            <small class="s">{{ t('exm.x.drafts', { a: drafts, b: ended }) }}</small></div>
          <div class="ox-stat"><span class="l">{{ t('exm.x.waiting') }}</span><b class="v">{{ data.waiting }}</b></div>
          <div class="ox-stat"><span class="l">{{ t('exm.x.rate') }}</span><b class="v">{{ data.pass_rate === null ? '—' : data.pass_rate + '%' }}</b>
            <i v-if="data.pass_rate !== null" class="exm-meter"><i :style="{ width: data.pass_rate + '%' }"></i></i></div>
          <button class="ox-stat exm-stuck" :class="{ on: data.stuck }" data-testid="exam-stuck" @click="scores">
            <span class="l">{{ t('exm.x.stuck') }}</span><b class="v" :class="{ red: data.stuck }">{{ data.stuck }}</b>
            <small v-if="data.stuck" class="s">{{ t('exm.x.stuck_go') }} <span class="rtl-flip">›</span></small></button>
        </div>
        <div class="ox-panel flush">
          <div class="ox-scroll">
            <table class="data exm-table">
              <thead><tr><th>{{ t('exm.x.col.exam') }}</th><th>{{ t('exm.x.col.from') }}</th><th>{{ t('exm.x.col.rules') }}</th><th>{{ t('exm.x.col.who') }}</th>
                <th>{{ t('exm.x.col.due') }}</th><th>{{ t('exm.x.col.how') }}</th><th class="right">{{ t('exm.x.col.avg') }}</th><th>{{ t('exm.x.col.valid') }}</th>
                <th>{{ t('exm.x.col.state') }}</th><th></th></tr></thead>
              <tbody>
                <tr v-if="!data.exams.length"><td colspan="10" class="ox-empty" data-testid="exam-empty">{{ t('exm.x.empty') }}</td></tr>
                <tr v-for="e in data.exams" :key="e.id" data-testid="exam-row" :data-id="e.id" :data-status="e.status">
                  <td><b>{{ e.title }}</b></td>
                  <td class="muted">{{ manualN(e) }}</td>
                  <td class="nowrap">{{ t('exm.x.rules', { n: e.questions, m: e.minutes, p: e.pass }) }}</td>
                  <td><span class="ox-tag">{{ who(e) || '—' }}</span></td>
                  <td class="nowrap">{{ due(e) }}</td>
                  <td class="nowrap">
                    <template v-if="e.status === 'draft'"><span class="muted">{{ t('exm.x.not_out') }}</span></template>
                    <template v-else>
                      <span class="exm-bar"><i class="p" :style="{ width: bar(e).p + '%' }"></i><i class="f" :style="{ width: bar(e).f + '%' }"></i></span>
                      <span class="small muted" data-testid="exam-how">{{ e.passed }} / <b class="bad">{{ e.failed }}</b> / {{ e.not_yet }}</span>
                      <span v-if="e.overdue" class="ox-tag brand">{{ t('exm.x.overdue', { n: e.overdue }) }}</span>
                    </template></td>
                  <td class="right"><b v-if="e.avg != null">{{ e.avg }}</b><span v-else class="muted">—</span></td>
                  <td><span v-if="e.valid_months" class="ox-tag gold">{{ t('exm.x.months', { n: e.valid_months }) }}</span><span v-else class="muted">{{ t('exm.x.no_valid') }}</span></td>
                  <td><span class="ox-pill" :class="statePill(e)">{{ stateText(e) }}</span></td>
                  <td class="nowrap right exm-acts">
                    <template v-if="!viewing">
                      <button v-if="e.status !== 'draft'" class="btn small" data-act="scores" @click="scores">{{ t('exm.x.see_scores') }}</button>
                      <button v-if="e.editable && e.status !== 'ended'" class="btn small" data-act="edit" @click="edit(e)">{{ t('exm.x.edit') }}</button>
                      <button v-if="e.status === 'live' && e.nudgable" class="btn small" data-act="nudge" :disabled="busy" @click="nudge(e)">{{ t('exm.x.nudge') }}</button>
                      <button class="btn small link" data-act="copy" :disabled="busy" @click="copy(e)">{{ t('exm.x.copy') }}</button>
                      <button v-if="e.editable && e.status === 'live'" class="btn small link" data-act="end" :disabled="busy" @click="end(e)">{{ t('exm.x.end') }}</button>
                      <button v-if="e.editable && e.status === 'draft'" class="btn small link" data-act="delete" :disabled="busy" @click="drop(e)">{{ t('trn.op.delete') }}</button>
                    </template></td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
        <div class="banner warn small">ⓘ {{ t('exm.x.note') }}</div>
      </template>
    </template>
  </div>
</template>

<style>
.exm-tab { display: grid; gap: 12px; }
.exm-parts { gap: 10px; align-items: center; }
.exm-meter { display: block; height: 6px; border-radius: 3px; background: #f1ebe3; overflow: hidden; }
.exm-meter i { display: block; height: 100%; background: var(--brand); }
.exm-stuck { text-align: start; font: inherit; cursor: pointer; }
.exm-stuck.on { background: #fff4f2; border-color: #f1b8b0; }
.exm-stuck .s { color: var(--brand); font-weight: 600; }
.exm-table td { vertical-align: middle; }
.exm-bar { display: flex; width: 120px; height: 6px; border-radius: 3px; background: #ddd5cb; overflow: hidden; margin-bottom: 3px; }
.exm-bar .p { background: #2f7a2a; } .exm-bar .f { background: #c0392b; }
.exm-table b.bad { color: var(--bad); }
.exm-acts .btn { margin-inline-start: 4px; }
</style>
