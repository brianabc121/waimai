// A mock exam (docs/TRAINING_EXAM_DESIGN.md §6.5): an exam of the person's
// (or the whole bank) done as the real one, from the questions they
// practise (never the exam-only ones), on the phone: no tries used, nothing
// for the store but how many and the best. The answers go as practice
// answers (the wrong book, the bank's numbers); the score is kept for the
// person (the last ten).
import { post } from '../../api'
import { answer, isRight, type PQuestion, type TPractice } from './practice'
import type { ExamTry, ExamTryQ, MyExam } from './exams'

// the whole bank: as the design's default exam
export const MOCK_ALL = { questions: 30, minutes: 20, pass: 90 }

export interface Mock {
  v: ExamTry
  // the questions as practised, and the options as shown (each shown
  // option's place among the question's own)
  src: Record<string, { q: PQuestion; order: number[] }>
  exam: number | null
}

const shuffled = <T>(xs: T[]) => {
  const a = [...xs]
  for (let i = a.length - 1; i > 0; i--) { const j = Math.floor(Math.random() * (i + 1)); [a[i], a[j]] = [a[j], a[i]] }
  return a
}

// drawMock draws as the server draws an exam (§7.4): so many of each manual,
// topped up from the others chosen; the order and the options shuffled.
export function drawMock(p: TPractice, exam: MyExam | null, title: string): Mock {
  const n = exam?.questions ?? MOCK_ALL.questions
  const ofManual = (m: number) => p.questions.filter(q => m ? q.chapter === 'm' + m : q.chapter.startsWith('o'))
  let picked: PQuestion[] = []
  if (!exam || exam.all_bank || !exam.scope?.length) picked = shuffled(p.questions).slice(0, n)
  else {
    const rest: PQuestion[] = []
    for (const s of exam.scope) {
      const qs = shuffled(ofManual(s.manual))
      picked.push(...qs.slice(0, s.n)); rest.push(...qs.slice(s.n))
    }
    if (picked.length < n) picked.push(...shuffled(rest).slice(0, n - picked.length))
    picked = shuffled(picked).slice(0, n)
  }
  const now = new Date()
  const minutes = exam ? exam.minutes : MOCK_ALL.minutes
  const src: Mock['src'] = {}
  const tr: Record<string, string> = { title: exam?.title_tr || title }
  const questions: ExamTryQ[] = picked.map(q => {
    const order = q.kind === 'yesno' ? [0, 1] : shuffled(q.options.map((_, i) => i))
    src[q.key] = { q, order }
    if (p.tr[q.key]) tr[q.key] = p.tr[q.key]
    if (p.tr[q.key + '.x']) tr[q.key + '.x'] = p.tr[q.key + '.x']
    if (q.step && p.tr['s' + q.step]) tr['s' + q.step] = p.tr['s' + q.step]
    order.forEach((o, i) => { const s = p.tr[`${q.key}.o${o}`]; if (s) tr[`${q.key}.o${i}`] = s })
    return {
      key: q.key, kind: q.kind, text: q.text, picture: q.picture, options: q.kind === 'yesno' ? [] : order.map(o => q.options[o]),
      manual: q.chapter.startsWith('m') ? Number(q.chapter.slice(1)) : undefined, step: q.step, step_n: q.step_n, step_title: q.step_title,
    }
  })
  return {
    exam: exam?.id ?? null, src,
    v: {
      id: 0, exam: exam?.id ?? 0, title, round: 0, questions, picked: {}, marked: [], started_at: now.toISOString(),
      deadline: minutes > 0 ? new Date(now.getTime() + minutes * 60000).toISOString() : null, now: now.toISOString(),
      pass: exam?.pass ?? MOCK_ALL.pass, total: questions.length, hopeless: false, done: false, submitted_at: null, seconds: 0,
      score: null, rights: null, passed: null, review: 'all', left: 0, waiting: false, valid_to: null, passed_at: null, name: '', store: '',
      tr, files: p.files, watermark: p.watermark,
    },
  }
}

// gradeMock judges it on the phone, sends the answers as practice answers
// and keeps the score (best effort: without signal the answers wait, the
// score is not kept).
export function gradeMock(m: Mock, picked: Record<string, number[]>): ExamTry {
  const v = m.v
  let rights = 0
  const qs = v.questions.map(x => {
    const s = m.src[x.key]
    const got = (picked[x.key] ?? []).map(i => s.order[i])
    const right = got.length > 0 && isRight(s.q, got)
    if (right) rights++
    if (got.length) answer(s.q, got)
    return { ...x, answer: s.q.answer.map(a => s.order.indexOf(a)).sort((a, b) => a - b), right, explain: s.q.explain }
  })
  const end = new Date()
  const seconds = Math.round((end.getTime() - Date.parse(v.started_at)) / 1000)
  const score = v.total ? Math.floor((rights * 200 + v.total) / (2 * v.total)) : 0
  void post('/work/practice/mock', { exam: m.exam, total: v.total, rights, seconds }).catch(() => undefined)
  return { ...v, questions: qs, picked: { ...picked }, done: true, submitted_at: end.toISOString(), seconds, rights, score, passed: score >= v.pass }
}
