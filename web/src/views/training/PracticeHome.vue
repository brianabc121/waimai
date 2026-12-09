<script setup lang="ts">
// "练习" (docs/TRAINING_EXAM_DESIGN.md §6.1, 效果图 05): like a driving-test
// app. On top what the person did (questions done of all, the share right,
// the wrong book); big buttons for practising in order (going on from where
// they stopped) and at random; the chapters (one a manual they may read), the
// wrong book, the starred, reciting. The wrong book lists its questions by
// chapter, each can be taken out by hand (§6.3). The third batch: a mock
// exam (§6.5), the store's hardest questions, the last mock scores and the
// exams waiting (§6.1).
import { computed, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { locale, t } from '../../i18n'
import { errText } from '../../training'
import { loadPractice, mark, practice, practiceKept, ptx, savedAt, summary, type PChapter, type PMode, type PQuestion } from './practice'
import { examTitle, loadMyExams, md, myExams, type MyExam } from './exams'
import { MOCK_ALL } from './mock'
import './examStrings'
import './examStrings2'
import './examStrings3'

const props = defineProps<{ place: 'work' | 'office' }>()
const router = useRouter()
const error = ref('')
type View = 'home' | 'chapters' | 'wrong'
const view = ref<View>((sessionStorage.getItem('exm-view') as View) || 'home')
watch(view, v => sessionStorage.setItem('exm-view', v))

async function load() {
  try { await loadPractice(locale.value); error.value = '' } catch (e) { error.value = errText(e) }
  // the exams waiting; without signal, none shown
  try { await loadMyExams(locale.value) } catch { /* offline */ }
}
onMounted(load)
watch(locale, load)

const p = computed(() => practice.value)
const all = computed(() => p.value ? summary(p.value) : null)
const tx = (key: string, orig?: string) => p.value ? ptx(p.value, key, orig, false) : orig ?? ''
const chName = (c: PChapter) => c.manual ? tx(c.key, c.title) : t('exm.others')
const orderAt = computed(() => Math.min(savedAt('order'), Math.max(0, (all.value?.total ?? 1) - 1)) + 1)
const runBase = computed(() => props.place === 'work' ? '/work/practice' : '/merchant/training/practice')
function run(mode: PMode, chapter?: string) {
  router.push({ path: runBase.value, query: chapter ? { mode, chapter } : { mode } })
}
const chapters = computed(() => (p.value?.chapters ?? []).map(c => ({ c, s: summary(p.value!, c.key) })))
const wrongBy = computed(() => {
  const out: { c: PChapter; qs: PQuestion[] }[] = []
  for (const c of p.value?.chapters ?? []) {
    const qs = p.value!.questions.filter(q => q.chapter === c.key && p.value!.mine[q.key]?.book)
    if (qs.length) out.push({ c, qs })
  }
  return out
})
// mock exams (§6.5): of an exam of theirs, or the whole bank
const mockOf = computed(() => [...(myExams.value?.pending ?? []), ...(myExams.value?.done ?? [])])
const choosing = ref(false)
function mock(e: MyExam | null) {
  choosing.value = false
  const path = props.place === 'work' ? '/work/mock' : '/merchant/training/mock'
  router.push({ path, query: e ? { exam: String(e.id) } : {} })
}
const lastMock = computed(() => p.value?.mocks?.[0] ?? null)
const mockAvg = computed(() => {
  const ms = (p.value?.mocks ?? []).slice(0, 3)
  return ms.length >= 3 ? Math.round(ms.reduce((a, m) => a + m.score, 0) / ms.length) : null
})
const waiting = computed(() => (myExams.value?.pending ?? []).filter(e => e.left > 0 || e.open))
const openExam = (e: MyExam) => router.push(props.place === 'work' ? `/work/exam/${e.id}` : `/merchant/training/exam/${e.id}`)
const clearN = computed(() => p.value?.chapters[0]?.clear ?? 2)
const rateClass = (r: number | null) => r === null ? '' : r >= 90 ? 'ok' : r >= 70 ? 'mid' : 'low'
</script>

<template>
  <div class="exh" :class="place" data-testid="practice-home">
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="practiceKept" class="banner info small" data-testid="practice-kept">{{ t('exm.kept') }}</div>
    <template v-if="p && all">
      <div v-if="!all.total" class="exh-empty muted" data-testid="practice-empty">{{ t('exm.empty.all') }}</div>

      <template v-else-if="view === 'home'">
        <div class="exh-stats">
          <div><b data-testid="practice-done">{{ all.done }}<small>/{{ all.total }}</small></b><span>{{ t('exm.h.done') }}</span></div>
          <div><b>{{ all.rate === null ? '–' : all.rate + '%' }}</b><span>{{ t('exm.col.rate') }}</span></div>
          <div><b data-testid="practice-book">{{ all.book }}</b><span>{{ t('exm.h.book') }}</span></div>
        </div>
        <div class="exh-big">
          <button class="order" data-act="order" @click="run('order')"><i>☰</i><b>{{ t('exm.mode.order') }}</b>
            <span>{{ all.done ? t('exm.order_sub', { n: orderAt }) : t('exm.order_new') }}</span></button>
          <button class="random" data-act="random" @click="run('random')"><i>⤮</i><b>{{ t('exm.mode.random') }}</b><span>{{ t('exm.random_sub') }}</span></button>
          <button class="mock" data-act="mock" @click="choosing = true"><i>⏱</i><b>{{ t('exm.mode.mock') }}</b><span>{{ t('exm.mock_sub') }}</span></button>
        </div>
        <p v-if="lastMock" class="small muted exh-mock-line" data-testid="practice-mock-line">{{ mockAvg === null
          ? t('exm.h.mock_one', { s: lastMock.score }) : t('exm.h.mock', { s: lastMock.score, a: mockAvg }) }}</p>
        <div class="exh-grid four">
          <button data-act="chapters" @click="view = 'chapters'"><i class="c1">▤</i><b>{{ t('exm.chapters') }}</b>
            <span>{{ t('exm.n_chapters', { n: p.chapters.length }) }}</span></button>
          <button data-act="wrong" @click="view = 'wrong'"><i class="c2">✗</i><b>{{ t('exm.mode.wrong') }}</b>
            <span><em v-if="all.book" class="exh-n">{{ all.book }}</em><template v-else>0</template></span></button>
          <button data-act="star" @click="run('star')"><i class="c3">★</i><b>{{ t('exm.mode.star') }}</b><span>{{ all.star }}</span></button>
          <button data-act="hard" @click="run('hard')"><i class="c4">!</i><b>{{ t('exm.mode.hard') }}</b>
            <span data-testid="practice-hard">{{ p.hard?.length ? t('exm.hard_sub', { n: p.hard.length }) : 0 }}</span></button>
        </div>
        <button class="exh-row" data-act="recite" @click="run('recite')">
          <i>📖</i><span class="grow"><b>{{ t('exm.mode.recite') }}</b><br /><span class="small muted">{{ t('exm.recite_sub') }}</span></span>
          <span class="rtl-flip muted">›</span></button>

        <template v-if="waiting.length">
          <h3 class="trl-h exh-h">{{ t('exm.h.pending') }}</h3>
          <button v-for="e in waiting" :key="e.id" class="exh-row exh-exam" data-testid="practice-exam" :data-id="e.id" @click="openExam(e)">
            <i>📝</i><span class="grow"><b>{{ examTitle(e) }}</b><br />
              <span class="small muted"><template v-if="e.due_on">{{ t('exm.w.by', { day: md(e.due_on) }) }} · </template>{{ t('exm.w.left', { n: e.left }) }}</span></span>
            <span class="btn small primary">{{ e.open ? t('exm.w.resume') : t('exm.w.start') }}</span></button>
        </template>
      </template>

      <template v-else-if="view === 'chapters'">
        <div class="exh-sub"><button class="exh-back" data-act="home" @click="view = 'home'"><span class="rtl-flip">‹</span></button><b>{{ t('exm.mode.chapter') }}</b></div>
        <button v-for="{ c, s } in chapters" :key="c.key" class="exh-ch" data-testid="practice-chapter" :data-ch="c.key" @click="run('chapter', c.key)">
          <span class="grow"><b>{{ chName(c) }}</b>
            <span class="small">{{ t('exm.ch_done', { a: s.done, b: s.total }) }} ·
              <template v-if="s.rate === null">{{ t('exm.ch_none') }}</template>
              <template v-else>{{ t('exm.col.rate') }} <em :class="rateClass(s.rate)">{{ s.rate }}%</em></template></span>
            <span class="exh-bar"><i :style="{ width: (s.total ? s.done / s.total * 100 : 0) + '%' }"></i></span></span>
          <span class="rtl-flip muted">›</span></button>
        <p class="small muted center">{{ t('exm.ch_note') }}</p>
      </template>

      <template v-else>
        <div class="exh-sub"><button class="exh-back" data-act="home" @click="view = 'home'"><span class="rtl-flip">‹</span></button><b>{{ t('exm.mode.wrong') }}</b></div>
        <p class="small muted" style="margin: 0">{{ t('exm.wrong_sub', { n: clearN }) }}</p>
        <div v-if="!wrongBy.length" class="exh-empty muted" data-testid="wrong-empty">{{ t('exm.empty.wrong') }}</div>
        <template v-else>
          <button class="btn primary block" data-act="practise-wrong" @click="run('wrong')">{{ t('exm.practise_wrong', { n: all.book }) }}</button>
          <section v-for="{ c, qs } in wrongBy" :key="c.key" class="exh-wch">
            <div class="row between"><b>{{ chName(c) }}</b>
              <button class="btn small" data-act="wrong-chapter" @click="run('wrong', c.key)">{{ t('exm.practise_n', { n: qs.length }) }}</button></div>
            <div v-for="q in qs" :key="q.key" class="exh-wq" data-testid="wrong-q" :data-key="q.key">
              <span class="grow">{{ tx(q.key, q.text) }}<br /><span class="small muted">{{ t('exm.misses', { n: p.mine[q.key]?.misses ?? 1 }) }}</span></span>
              <button class="btn small link" data-act="out" @click="mark(q.key, { out: true })">{{ t('exm.take_out') }}</button>
            </div>
          </section>
        </template>
      </template>
    </template>

    <div v-if="choosing" class="sheet-mask" @click.self="choosing = false">
      <div class="sheet exh-choose" data-testid="mock-choose">
        <b>{{ t('exm.m.choose') }}</b>
        <p class="small muted">{{ t('exm.m.choose_sub') }}</p>
        <button v-for="e in mockOf" :key="e.id" class="exh-row" data-act="mock-exam" :data-id="e.id" @click="mock(e)">
          <span class="grow"><b>{{ examTitle(e) }}</b><br /><span class="small muted">{{ t('exm.w.rules', { n: e.questions, m: e.minutes, p: e.pass }) }}</span></span>
          <span class="rtl-flip muted">›</span></button>
        <button class="exh-row" data-act="mock-all" @click="mock(null)">
          <span class="grow"><b>{{ t('exm.m.all') }}</b><br /><span class="small muted">{{ t('exm.m.all_rules', { n: MOCK_ALL.questions, m: MOCK_ALL.minutes, p: MOCK_ALL.pass }) }}</span></span>
          <span class="rtl-flip muted">›</span></button>
        <button class="btn block" @click="choosing = false">{{ t('exm.w.wait') }}</button>
      </div>
    </div>
  </div>
</template>

<style>
.exh { display: grid; gap: 10px; }
.exh.office { max-width: 760px; }
.exh-empty { text-align: center; padding: 36px 12px; }
.exh-stats { display: grid; grid-template-columns: repeat(3, 1fr); background: linear-gradient(120deg, #d9531e, #ee8a3c); color: #fff; border-radius: 14px; padding: 14px 6px; }
.exh-stats > div { display: grid; justify-items: center; gap: 2px; }
.exh-stats > div + div { border-inline-start: 1px solid rgba(255,255,255,.3); }
.exh-stats b { font-size: 26px; font-variant-numeric: tabular-nums; } .exh-stats small { font-size: 13px; font-weight: 600; opacity: .9; }
.exh-stats span { font-size: 12.5px; opacity: .92; }
.exh-big { display: grid; grid-template-columns: repeat(3, 1fr); gap: 8px; }
.exh-big button { display: grid; justify-items: center; gap: 4px; border: 0; border-radius: 14px; padding: 16px 8px; color: #fff; font: inherit; cursor: pointer; }
.exh-big .order { background: linear-gradient(160deg, #3b74c2, #2a5797); } .exh-big .random { background: linear-gradient(160deg, #2e9a66, #1f7a50); }
.exh-big .mock { background: linear-gradient(160deg, #e0803a, #c45a1c); }
.exh-big i { font-style: normal; font-size: 22px; width: 42px; height: 42px; border-radius: 50%; background: rgba(255,255,255,.18); display: grid; place-items: center; }
.exh-big b { font-size: 16px; } .exh-big span { font-size: 12.5px; opacity: .9; }
.exh-grid { display: grid; grid-template-columns: repeat(3, 1fr); background: #fff; border: 1px solid var(--line); border-radius: 14px; padding: 10px 4px; }
.exh-grid button { display: grid; justify-items: center; gap: 3px; border: 0; background: none; font: inherit; cursor: pointer; padding: 4px; }
.exh-grid i { font-style: normal; width: 40px; height: 40px; border-radius: 12px; display: grid; place-items: center; color: #fff; font-size: 18px; }
.exh-grid.four { grid-template-columns: repeat(4, 1fr); }
.exh-grid .c1 { background: #6a63e8; } .exh-grid .c2 { background: #d83a2e; } .exh-grid .c3 { background: #e08a1e; } .exh-grid .c4 { background: #b23a8a; font-weight: 800; }
.exh-mock-line { margin: -2px 4px 0; text-align: center; }
.exh-h { margin: 6px 2px 0; }
.exh-exam .btn { flex: none; }
.exh-choose { display: grid; gap: 8px; }
.exh-choose p { margin: 0; }
.exh-grid b { font-size: 14px; } .exh-grid span { font-size: 12px; color: var(--muted); }
.exh-n { font-style: normal; background: #d83a2e; color: #fff; border-radius: 999px; padding: 0 7px; font-weight: 700; }
.exh-row, .exh-ch { display: flex; align-items: center; gap: 12px; width: 100%; text-align: start; background: #fff; border: 1px solid var(--line); border-radius: 12px; padding: 12px; font: inherit; cursor: pointer; }
.exh-row > i { font-style: normal; font-size: 22px; width: 44px; height: 44px; border-radius: 10px; background: #eef2fb; display: grid; place-items: center; flex: none; }
.exh-ch .grow { display: grid; gap: 4px; min-width: 0; }
.exh-ch em { font-style: normal; font-weight: 700; } .exh-ch em.ok { color: #2f7a2a; } .exh-ch em.mid { color: #a15c07; } .exh-ch em.low { color: var(--bad); }
.exh-bar { height: 4px; border-radius: 4px; background: #f1ebe3; overflow: hidden; } .exh-bar i { display: block; height: 100%; background: var(--brand); }
.exh-sub { display: flex; align-items: center; gap: 6px; font-size: 16px; }
.exh-back { border: 0; background: none; font-size: 24px; line-height: 1; padding: 0 6px; cursor: pointer; color: var(--ink); }
.exh-wch { display: grid; gap: 6px; background: #fff; border: 1px solid var(--line); border-radius: 12px; padding: 10px 12px; }
.exh-wq { display: flex; align-items: center; gap: 8px; border-top: 1px solid var(--line); padding-top: 6px; font-size: 14px; }
</style>
