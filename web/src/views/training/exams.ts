// Training exams, the second batch (docs/TRAINING_EXAM_DESIGN.md §7, §8):
// what the pages read and send. The paper comes without the answers; the
// time is the server's (the phone's clock may be off: the page counts from
// the server's "now").
import { ref } from 'vue'
import { ApiError, get } from '../../api'
import { t } from '../../i18n'
import type { QKind, TFile, TRule } from '../../training'

export interface ExamScope { manual: number; n: number; title?: string }
export interface TExam {
  id: number; branch_id: number; title: string; scope: ExamScope[]; all_bank: boolean; questions: number; minutes: number; pass: number
  tries: number; review: 'all' | 'score'; all_branches: boolean; branches: number[]; rules: TRule[]; due_days: number | null
  due_date: string | null; valid_months: number | null; learn_first: boolean; status: 'draft' | 'live' | 'ended'
  published_at: string | null; ended_at: string | null; updated_at: string; editable: boolean
  takers: number; passed: number; failed: number; not_yet: number; overdue: number; avg: number | null; nudgable: boolean
}
export interface ExamManual { id: number; title: string; questions: number; exam_only: number }
export interface TExams { exams: TExam[]; live: number; waiting: number; pass_rate: number | null; stuck: number; manuals: ExamManual[] }
export type ExamInput = Pick<TExam, 'title' | 'scope' | 'all_bank' | 'questions' | 'minutes' | 'pass' | 'tries' | 'review' | 'all_branches'
  | 'branches' | 'rules' | 'due_days' | 'due_date' | 'valid_months' | 'learn_first'>

// the scores (§8.2)
export type CellState = 'passed' | 'failed' | 'tried' | 'new' | 'open'
export interface ExamCell {
  state: CellState; active: boolean; best: number | null; tries: number; left: number; round: number; due_on: string | null
  overdue: boolean; valid_to: string | null; expired: boolean; soon: boolean; nudged: boolean
  renew?: boolean; flag?: boolean // asked again before the pass runs out; left the page often (§7.3, §10)
}
export interface ExamColumn { id: number; title: string; pass: number; status: string; takers: number; passed: number; failed: number; avg: number | null }
export interface ExamScoreRow {
  user_id: number; name: string; role: string; posts: string[]; cells: Record<string, ExamCell>
  practice: { days: number; answered: number; rate: number | null; mocks?: number; mock_best?: number | null }
}
export interface TExamScores { today: string; exams: ExamColumn[]; people: ExamScoreRow[]; posts: { target: string; ref: string; name: string }[]; stuck: number }
export interface ExamTryRow {
  id: number; round: number; started_at: string; submitted_at: string | null; seconds: number; total: number
  rights: number | null; score: number | null; passed: boolean | null; leaves?: number
}
// an exam's analysis (§8.2): each person's best in five bands, the
// questions most got wrong and the step of the manual that tells them
export interface ExamWorst {
  key: string; kind: string; text: string; manual?: number; manual_title?: string; step?: number; step_n?: number; step_title?: string
  asked: number; wrong: number
}
export interface ExamAnalysis {
  exam: number; title: string; pass: number; tries: number; people: number; passed: number; average: number | null; bands: number[]; worst: ExamWorst[]
}
export interface ExamPerson { name: string; title: string; pass: number; cell: ExamCell; tries: ExamTryRow[] }

// a try
export interface ExamTryQ {
  key: string; kind: QKind; text: string; picture?: number; options: string[]; manual?: number
  answer?: number[]; right?: boolean; explain?: string; step?: number; step_n?: number; step_title?: string
}
export interface ExamTry {
  id: number; exam: number; title: string; round: number; questions: ExamTryQ[]; picked: Record<string, number[]>; marked: string[]
  started_at: string; deadline: string | null; now: string; pass: number; total: number; hopeless: boolean; done: boolean
  submitted_at: string | null; seconds: number; score: number | null; rights: number | null; passed: boolean | null
  review: 'all' | 'score'; left: number; waiting: boolean; valid_to: string | null; passed_at: string | null; name: string; store: string
  tr: Record<string, string>; files: Record<number, TFile>; watermark: string; leaves?: number
}
export interface ExamSaved { saved_at: string; hopeless: boolean; picked: Record<string, number[]> }

// the person's exams
export interface MyExam {
  id: number; title: string; title_tr?: string; store: string; questions: number; minutes: number; pass: number; tries: number
  review: string; status: string; active: boolean; round: number; left: number; due_on: string | null; overdue: boolean; due_soon: boolean
  best: number | null; passed_at: string | null; valid_to: string | null; expired: boolean; open: number | null; waiting: boolean
  learn: { id: number; title: string }[]; history: ExamTryRow[]
  renew?: boolean; scope?: { manual: number; n: number }[]; all_bank?: boolean
}
export interface ExamCert {
  exam: number; title: string; title_tr?: string; name: string; store: string; score: number; passed_at: string; valid_to: string | null; expired: boolean
  renewing?: boolean // asked again before it runs out
}
export interface MyExams { pending: MyExam[]; done: MyExam[]; certs: ExamCert[] }

export const myExams = ref<MyExams | null>(null)

// the phone's own id (§10: one phone at a time), kept with the account
export function phoneId(): string {
  let id = localStorage.getItem('exm-phone') || ''
  if (!id) { id = Math.random().toString(36).slice(2) + Date.now().toString(36); try { localStorage.setItem('exm-phone', id) } catch { /* full */ } }
  return id
}
export async function loadMyExams(lang: string): Promise<MyExams> {
  myExams.value = await get<MyExams>(`/work/exams?lang=${encodeURIComponent(lang)}`)
  return myExams.value
}

export const examTitle = (x: { title: string; title_tr?: string }) => x.title_tr || x.title
export const md = (d: string) => d.slice(5).replace('-', '/')
export const mins = (s: number) => Math.max(1, Math.round(s / 60))

// the exams' errors, in words
export function examErr(e: unknown): string | null {
  if (!(e instanceof ApiError)) return null
  switch (e.code) {
    case 'EXAM_LIVE': return t('exm.e.live')
    case 'EXAM_NUDGED': return t('exm.e.nudged')
    case 'EXAM_ALL_DONE': return t('exm.e.all_done')
    case 'EXAM_NO_QUESTIONS': return t('exm.e.empty')
    case 'EXAM_NOBODY': return t('exm.e.nobody')
    case 'EXAM_PASSED': return t('exm.e.passed')
    case 'EXAM_NOT_LIVE': return t('exm.e.not_live')
    case 'EXAM_NO_TRIES': return t('exm.e.no_tries')
    case 'EXAM_HANDED_IN': return t('exm.e.handed_in')
    case 'EXAM_TIME_UP': return t('exm.e.time_up')
    case 'EXAM_OTHER_PHONE': return t('exm.e.other_phone')
  }
  return null
}
