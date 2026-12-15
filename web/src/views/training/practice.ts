// Practice, like a driving-test app (docs/TRAINING_EXAM_DESIGN.md §6): every
// question the person may practise comes with its answer, so that it is
// judged at once and works without signal (§6.6). The answers wait on the
// phone and are sent in batches; the server counts one sent twice once. All
// of it belongs to the account and goes with signing out (offline.ts).
import { ref } from 'vue'
import { get, post } from '../../api'
import { session } from '../../session'
import { fileUrl, type QKind, type TFile } from '../../training'
import { keepPictures, offline, refused } from './offline'

export interface PChapter { key: string; manual?: number; title: string; clear: number }
export interface PQuestion {
  key: string; chapter: string; kind: QKind; text: string; picture?: number; options: string[]; answer: number[]; explain?: string
  step?: number; step_n?: number; step_title?: string
}
export interface PMine {
  answered: number; rights: number; last_right?: boolean; book: boolean; misses: number; streak: number; wrong_at?: string; star: boolean
  last_at?: string
}
export interface PDaily { day: string; keys: string[]; closed: boolean }
export interface PMock { id: number; exam: number | null; total: number; rights: number; score: number; pass: number; seconds: number; at: string }
export interface TPractice {
  chapters: PChapter[]; questions: PQuestion[]; tr: Record<string, string>; files: Record<number, TFile>; mine: Record<string, PMine>
  watermark: string
  hard: string[] // the hardest of the store (§6.1)
  daily: PDaily | null // the day's three (§6.4)
  mocks: PMock[] // the last mock exams, the newest first (§6.5)
}
export type PMode = 'order' | 'random' | 'chapter' | 'wrong' | 'star' | 'recite' | 'daily' | 'hard'
type Op = { k: 'a'; key: string; picked: number[]; at: string } | { k: 'm'; key: string; star?: boolean; out?: boolean }

export const practice = ref<TPractice | null>(null)
export const practiceKept = ref(false)

const me = () => session.user?.id ?? 0
export const keepKey = (user: number) => `exm-keep:${user}`
export const opsKey = (user: number) => `exm-ops:${user}`
export const posKey = (user: number) => `exm-pos:${user}`

function readJSON<T>(k: string, empty: T): T {
  try { const v = JSON.parse(localStorage.getItem(k) || 'null'); return v ?? empty } catch { return empty }
}
function writeJSON(k: string, v: unknown) { try { localStorage.setItem(k, JSON.stringify(v)) } catch { /* storage full */ } }

// loadPractice sends what waited, then reads the questions; without signal,
// what was kept.
export async function loadPractice(lang: string): Promise<TPractice> {
  await sendPracticeOps()
  try {
    const p = await get<TPractice>(`/work/practice?lang=${encodeURIComponent(lang)}`)
    // answers given meanwhile on this phone, not sent yet
    for (const op of pending()) if (op.k === 'a') judgeLocally(p, op.key, op.picked)
    practice.value = p; practiceKept.value = false
    const user = me()
    if (user) {
      writeJSON(keepKey(user), p)
      void keepPictures(user, Object.keys(p.files).filter(id => p.files[Number(id)]?.state === 'ready').map(id => fileUrl(Number(id))))
    }
    return p
  } catch (e) {
    const k = offline(e) && me() ? readJSON<TPractice | null>(keepKey(me()), null) : null
    if (!k) throw e
    practice.value = k; practiceKept.value = true
    return k
  }
}

export const isRight = (q: PQuestion, picked: number[]) => {
  const got = [...new Set(picked)].sort((a, b) => a - b)
  return got.length === q.answer.length && got.every((x, i) => x === q.answer[i])
}

// judgeLocally does what the server does with an answer (§6.3): wrong puts it
// in the wrong book; right ones in a row take it out.
function judgeLocally(p: TPractice, key: string, picked: number[]) {
  const q = p.questions.find(x => x.key === key)
  if (!q) return
  const clear = p.chapters.find(c => c.key === q.chapter)?.clear || 2
  const m: PMine = { ...(p.mine[key] ?? { answered: 0, rights: 0, book: false, misses: 0, streak: 0, star: false }) }
  const right = isRight(q, picked)
  m.answered++; m.last_right = right
  if (right) {
    m.rights++
    if (m.book && m.streak + 1 >= clear) { m.book = false; m.streak = 0 } else if (m.book) m.streak++
  } else { m.misses++; m.book = true; m.streak = 0; m.wrong_at = new Date().toISOString() }
  p.mine[key] = m
}

const pending = (): Op[] => { const u = me(); return u ? readJSON<Op[]>(opsKey(u), []) : [] }
function queue(op: Op) {
  const user = me()
  if (!user) return
  writeJSON(opsKey(user), [...pending(), op].slice(-2000))
}
function keepNow() { const user = me(); if (user && practice.value) writeJSON(keepKey(user), practice.value) }

// answer judges an answer at once and sends it when it can.
export function answer(q: PQuestion, picked: number[]): boolean {
  if (practice.value) judgeLocally(practice.value, q.key, picked)
  queue({ k: 'a', key: q.key, picked, at: new Date().toISOString() })
  keepNow()
  void sendPracticeOps()
  return isRight(q, picked)
}

// mark stars a question or takes it off, or takes it out of the wrong book.
export function mark(key: string, what: { star?: boolean; out?: boolean }) {
  const p = practice.value
  if (p) {
    const m: PMine = { ...(p.mine[key] ?? { answered: 0, rights: 0, book: false, misses: 0, streak: 0, star: false }) }
    if (what.star !== undefined) m.star = what.star
    if (what.out) { m.book = false; m.streak = 0 }
    p.mine[key] = m
  }
  queue({ k: 'm', key, ...what })
  keepNow()
  void sendPracticeOps()
}

let sending = false
// sendPracticeOps sends what waited, in order: answers together, up to 200
// at once. A refusal (a 4xx about the answers) drops what was refused (a
// question no longer practised); no signal, a server error, too many requests
// or being signed out stops it and keeps the queue.
export async function sendPracticeOps() {
  const user = me()
  if (!user || sending) return
  sending = true
  try {
    for (;;) {
      const list = pending()
      if (!list.length) break
      let n = 1
      try {
        if (list[0].k === 'a') {
          while (n < list.length && n < 200 && list[n].k === 'a') n++
          const batch = list.slice(0, n) as Extract<Op, { k: 'a' }>[]
          const res = await post<{ mine: Record<string, PMine> }>('/work/practice/answers',
            { answers: batch.map(x => ({ key: x.key, picked: x.picked, at: x.at })) })
          const rest = pending().slice(n)
          if (practice.value) {
            for (const [k, m] of Object.entries(res.mine ?? {})) if (!rest.some(x => x.key === k)) practice.value.mine[k] = m
          }
        } else {
          const op = list[0]
          const m = await post<PMine>('/work/practice/mark', { key: op.key, star: op.star, out: !!op.out })
          if (practice.value && !pending().slice(1).some(x => x.key === op.key)) practice.value.mine[op.key] = m
        }
      } catch (e) { if (!refused(e)) break }
      writeJSON(opsKey(user), pending().slice(n))
      keepNow()
    }
  } finally { sending = false }
}
if (typeof window !== 'undefined') window.addEventListener('online', () => { void sendPracticeOps() })

// where "顺序练习" (and a chapter, and reciting) goes on from
export const savedAt = (where: string): number => (me() ? readJSON<Record<string, number>>(posKey(me()), {})[where] ?? 0 : 0)
export function saveAt(where: string, i: number) {
  const user = me()
  if (!user) return
  writeJSON(posKey(user), { ...readJSON<Record<string, number>>(posKey(user), {}), [where]: i })
}

// what a person did: done, right, of how many
export function summary(p: TPractice, chapter?: string) {
  const qs = chapter ? p.questions.filter(q => q.chapter === chapter) : p.questions
  let done = 0, answered = 0, rights = 0, book = 0, star = 0
  for (const q of qs) {
    const m = p.mine[q.key]
    if (!m) continue
    if (m.answered) done++
    answered += m.answered; rights += m.rights
    if (m.book) book++
    if (m.star) star++
  }
  return { total: qs.length, done, rate: answered ? Math.round(rights / answered * 100) : null, book, star }
}

// the texts in the person's language, or as written
export const ptx = (p: TPractice, key: string, orig: string | undefined, original: boolean) => (!original && p.tr?.[key]) || orig || ''
