// "Paste a message and we fill it in" on the address form
// (docs/ADDRESS_PICK_DESIGN.md section 9, Q11): customers copy "name, number,
// address" from WeChat or WhatsApp. Read with plain rules, no model: the
// number, the name, the unit; what is left is the address (to look up, never
// placed by itself) and, on the lines after it, a note for the rider.
// Tested by itself (tests/pastetext.test.mjs).
import { e164, phoneOk, splitPhone } from './dial.ts'

export interface Pasted {
  name: string; title: '' | 'mr' | 'ms'
  phone: string // "+639175550123", or '' when there was none
  unit: string; address: string; note: string
}

// "收货人：陈志明", "Name: Lisa Wong" …
const NAMED = /(?:收货人|收件人|联系人|姓名|名字|recipient|receiver|contact|name)\s*[:：]\s*([^\n,，;；:：\d+]{1,30})/i
const ADDRESS_LABEL = /^(?:收货地址|详细地址|地址|address|addr)\s*[:：]\s*/i
const NOTE_LABEL = /^(?:备注|骑手备注|留言|note|remarks?)\s*[:：]\s*/i
const PHONE_LABEL = /(?:电话|手机号?|联系电话|号码|phone|mobile|tel|whatsapp)\s*[:：]?\s*$/i

// The unit: floors, rooms, blocks ("12楼1203室", "5栋2单元801", "Unit 1203",
// "12F", "#12-03"). A building's own name ("Tower 2") stays in the address:
// it is what the search finds.
const CN_UNIT = /(?:[A-Za-z\d]+\s*(?:栋|幢|座|号楼)\s*)?(?:\d+\s*单元\s*)?(?:-?\d+\s*(?:楼|层)\s*)?(?:[A-Za-z]?\d+[A-Za-z]?\s*(?:室|号房|房))?/g
const EN_UNIT = /(?:\b(?:unit|rm|room|flat|apt|apartment|suite)\.?\s*#?\s*[A-Za-z\d-]{1,8}\b|\b\d{1,3}\s*\/?\s*F\b|#\s*\d{1,3}-\d{1,5}\b)/gi

const TITLE_END: [RegExp, 'mr' | 'ms'][] = [[/\s*先生$/, 'mr'], [/\s*(?:女士|小姐|太太)$/, 'ms'], [/\s*\(?mr\.?\)?$/i, 'mr'], [/\s*\(?(?:ms|mrs|miss)\.?\)?$/i, 'ms']]
const TITLE_START: [RegExp, 'mr' | 'ms'][] = [[/^mr\.?\s+/i, 'mr'], [/^(?:ms|mrs|miss)\.?\s+/i, 'ms']]
const tidy = (s: string) => s.replace(/\s+/g, ' ').replace(/^[\s,，;；:：、.。-]+|[\s,，;；:：、.。-]+$/g, '')

// A name with the title that came with it ("陈先生" → 陈 + Mr; "Ms Lisa" → Lisa + Ms).
function titled(raw: string): { name: string; title: '' | 'mr' | 'ms' } {
  let name = tidy(raw), title: '' | 'mr' | 'ms' = ''
  for (const [re, x] of TITLE_START) if (re.test(name)) { name = name.replace(re, ''); title = x; break }
  if (!title) for (const [re, x] of TITLE_END) {
    const m = name.match(re)
    if (m && m.index! > 0) { name = name.slice(0, m.index); title = x; break }
  }
  return { name: tidy(name), title }
}

// A number: written with its code, or as dialled at home (0917 …, 917 …),
// which takes the code of the store's country.
function findPhone(text: string, dial: string): { phone: string; at: number; len: number } | null {
  for (const m of text.matchAll(/\+?\(?\d[\d \t().-]{5,18}\d/g)) {
    const raw = m[0], digits = raw.replace(/\D/g, '')
    if (digits.length < 7 || digits.length > 15) continue
    if (raw.startsWith('+')) {
      const s = splitPhone('+' + digits)
      if (s && phoneOk(s.dial, s.local)) return { phone: e164(s.dial, s.local), at: m.index!, len: raw.length }
    } else if (phoneOk(dial, raw)) return { phone: e164(dial, raw), at: m.index!, len: raw.length }
  }
  return null
}

// A short name standing by itself: 2–4 Chinese letters, or up to three words
// of letters; with a title or not.
const NAME_ALONE = /^(?:(?:mr|ms|mrs|miss)\.?\s+)?(?:[\p{Script=Han}]{1,4}(?:先生|女士|小姐|太太)?|[\p{Script=Han}]{2,4}|[A-Za-z][A-Za-z.'-]*(?:\s+[A-Za-z][A-Za-z.'-]*){0,2})$/iu

// words of places, not of people: "Ayala Tower One 917…" is an address before the number
const PLACEY = /\b(?:tower|towers|residences?|st|street|ave|avenue|road|rd|blvd|building|bldg|mall|plaza|condo|condominium|village|center|centre|hall|park|gardens?|suites|place|square|hotel|school|hospital|market|city)\b/i
const nameLike = (s: string) => NAME_ALONE.test(s) && !PLACEY.test(s)

// asName: a line that can only be a name ("王小姐", "Ms Lisa Wong"), with its title;
// null for anything that may be a place. Where a pasted map link already says where,
// a line like this left over is who to ask for, not the address.
export function asName(line: string): { name: string; title: '' | 'mr' | 'ms' } | null {
  const l = tidy(line)
  return l && nameLike(l) ? titled(l) : null
}

export function parsePaste(text: string, dial: string): Pasted {
  const out: Pasted = { name: '', title: '', phone: '', unit: '', address: '', note: '' }
  let s = text.normalize('NFKC').replace(/\r/g, '')

  // the number first: its line is where the name usually is
  let phoneLine = -1
  const ph = findPhone(s, dial)
  if (ph) {
    out.phone = ph.phone
    phoneLine = s.slice(0, ph.at).split('\n').length - 1
    // the name is usually right before the number ("陈志明 0917…", "Ms Lisa Wong 917…"),
    // or a Chinese one right after it
    const start = s.lastIndexOf('\n', ph.at - 1) + 1
    const head = s.slice(start, ph.at), cut = Math.max(...[',', '，', ';', '；'].map(c => head.lastIndexOf(c))) + 1
    const before = tidy(head.slice(cut).replace(PHONE_LABEL, ''))
    const tail = s.slice(ph.at + ph.len), stop = tail.search(/[\n,，;；]/)
    const after = tidy(stop < 0 ? tail : tail.slice(0, stop))
    let from = ph.at, to = ph.at + ph.len
    if (before && nameLike(before)) { Object.assign(out, titled(before)); from = start + cut }
    else if (after && /^\p{Script=Han}/u.test(after) && NAME_ALONE.test(after)) { Object.assign(out, titled(after)); to += stop < 0 ? tail.length : stop }
    s = s.slice(0, from) + ' ' + s.slice(to)
  }

  // a name after its label …
  const named = out.name ? null : s.match(NAMED)
  if (named) {
    Object.assign(out, titled(named[1]))
    s = s.replace(named[0], ' ')
  }

  // the unit
  const units: { at: number; s: string }[] = []
  for (const re of [CN_UNIT, EN_UNIT]) {
    for (const m of s.matchAll(re)) {
      const u = m[0].trim()
      if (u && /[楼层室房单元栋幢座\d]/.test(u) && (re === EN_UNIT || /[楼层室房单元栋幢座]/.test(u))) units.push({ at: m.index!, s: m[0] })
    }
  }
  if (units.length) {
    units.sort((a, b) => a.at - b.at)
    // the first run of unit pieces, next to each other
    const run = [units[0]]
    for (const u of units.slice(1)) {
      const last = run[run.length - 1]
      if (/^[\s,，]*$/.test(s.slice(last.at + last.s.length, u.at))) run.push(u)
    }
    out.unit = tidy(run.map(u => u.s.trim()).join(' '))
    const from = run[0].at, to = run[run.length - 1].at + run[run.length - 1].s.length
    s = s.slice(0, from) + ' ' + s.slice(to)
  }

  // what is left, line by line
  const lines = s.split('\n').map((l, i) => ({ i, l: tidy(i === phoneLine ? l.replace(PHONE_LABEL, '') : l) })).filter(x => x.l)
  const rest: string[] = [], notes: string[] = []
  for (const { i, l } of lines) {
    // … or the name standing next to the number
    if (!out.name && i === phoneLine && nameLike(l)) { Object.assign(out, titled(l)); continue }
    if (NOTE_LABEL.test(l)) { notes.push(tidy(l.replace(NOTE_LABEL, ''))); continue }
    const line = tidy(l.replace(ADDRESS_LABEL, ''))
    if (!line) continue
    // the first line left is the address; those after it are for the rider
    if (!rest.length && /[\p{L}]/u.test(line)) rest.push(line)
    else notes.push(line)
  }
  // a name on a line of its own before the address
  if (!out.name && rest.length && NAME_ALONE.test(rest[0]) && notes.length && /\p{Script=Han}/u.test(rest[0]) && [...rest[0]].length <= 6) {
    Object.assign(out, titled(rest[0]))
    rest[0] = notes.shift()!
  }
  out.address = rest[0] ?? ''
  out.note = notes.filter(Boolean).join('，')
  return out
}
