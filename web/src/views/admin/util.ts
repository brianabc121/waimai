import { t } from '../../i18n'

const pad = (n: number) => String(n).padStart(2, '0')

export function fmtDate(iso: string | null): string {
  if (!iso) return '—'
  const d = new Date(iso)
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
}

export function fmtDateTime(iso: string | null): string {
  if (!iso) return '—'
  const d = new Date(iso)
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

export function fmtTime(iso: string | null): string {
  if (!iso) return '—'
  const d = new Date(iso)
  return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`
}

// ago is a short relative time: "3 秒前", "6 分钟前"; older than a day falls back to the date and time.
export function ago(iso: string | null, now = Date.now()): string {
  if (!iso) return '—'
  const s = Math.max(0, Math.round((now - new Date(iso).getTime()) / 1000))
  if (s < 60) return t('ago.s', { n: s })
  if (s < 3600) return t('ago.m', { n: Math.floor(s / 60) })
  if (s < 86400) return t('ago.h', { n: Math.floor(s / 3600) })
  return fmtDateTime(iso)
}

// fmtBytes is a size as people read it: "640 KB", "12 MB", "1.4 GB".
export function fmtBytes(n: number): string {
  if (n < 1048576) return Math.ceil(n / 1024) + ' KB'
  if (n < 1073741824) return (n / 1048576).toFixed(n < 10485760 ? 1 : 0) + ' MB'
  return (n / 1073741824).toFixed(1) + ' GB'
}

export const pages = (total: number, size: number) => Math.max(1, Math.ceil(total / size))

export function qs(params: Record<string, string | number | null | undefined>): string {
  const u = new URLSearchParams()
  for (const [k, v] of Object.entries(params)) if (v !== null && v !== undefined && v !== '' && v !== 0) u.set(k, String(v))
  const s = u.toString()
  return s ? '?' + s : ''
}

// ms shows a duration: "182 ms", "1.9 s".
export const ms = (v: number) => (v >= 1000 ? `${(v / 1000).toFixed(1)} s` : `${Math.round(v)} ms`)
// pct shows a share between 0 and 1: "0.12%", "3.0%", "12%".
export function pct(v: number): string {
  const p = v * 100
  return `${p === 0 ? '0' : p < 1 ? p.toFixed(2) : p < 10 ? p.toFixed(1) : p.toFixed(0)}%`
}
export const count = (v: number) => Math.round(v).toLocaleString('en-US')
// rate shows requests per minute: whole numbers once they are big enough to read that way.
export const rate = (v: number) => (v >= 10 || v === 0 ? count(v) : v.toFixed(1))

// Chart colours, checked for colour-blind separation: 2xx, 4xx, 5xx and the two latency lines.
export const COLORS = { ok: '#2a78d6', c4: '#e0a100', c5: '#d03b2b', p50: '#2a78d6', p95: '#d9480f' }
