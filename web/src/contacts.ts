// The people and numbers offered on the address form (docs/ADDRESS_PICK_DESIGN.md
// section 8): only those of the customer's own saved addresses, and the login
// number, worked out on the phone. Nothing is asked of the server and nobody
// else's contacts can ever be among them. Free of imports, so it is tested by
// itself (tests/contacts.test.mjs).

export type Title = '' | 'mr' | 'ms'
// What one saved address says about who it is for.
export interface Saved { contact_name: string; title: Title; phone: string; last_used_at?: string | null }

// One person: a name as it was last written, Mr or Ms, and the numbers used with it.
export interface Person { key: string; name: string; title: Title; phones: string[] }
// One number: whose it is, and whether it is the login number.
export interface Phone { phone: string; people: { key: string; name: string; title: Title }[]; login: boolean }

// at most this many names, and numbers for one name
export const MAX_PEOPLE = 5
export const MAX_PHONES = 3

// Words that say Mr or Ms at the end of a name ("陈先生", "Lisa Wong (Ms)").
// The Latin words only as a word of their own ("Lisa Ms"), never the end of
// one: "Williams", "Adams" and "Amr" are names (review 5b80f72 F12-1). Right
// after a name not written in Latin letters they are a word of their own
// too: "陈Mr", "王Miss" (review 21f1e0c F12-16). What stands before the word
// is looked at here and not in the pattern: iPhones before iOS 16.4 cannot
// read a pattern that looks behind, and the address form did not open there
// (review d70f746 F12-3).
const TITLES = [
  { is: 'mr', any: /\s*(?:先生|\(mr\.?\))$/iu, word: /mr\.?$/iu },
  { is: 'ms', any: /\s*(?:女士|小姐|太太|\(ms\.?\)|\(mrs\.?\))$/iu, word: /(?:ms\.?|mrs\.?|miss)$/iu },
] as const
// titleAt: where the title at the end of a name begins, with the space
// before it; 0 when there is none, or nothing before it
function titleAt(n: string, x: typeof TITLES[number]): number {
  const m = n.match(x.any)
  if (m) return m.index!
  const w = n.match(x.word)
  if (!w) return 0
  const before = n.slice(0, w.index)
  if (/\s$/.test(before)) return before.trimEnd().length
  return /\p{Script=Latin}$/u.test(before) ? 0 : before.length
}

// A name as it is compared: full and half width alike, spaces squeezed, case ignored.
export const bare = (s: string) => s.normalize('NFKC').trim().replace(/\s+/g, ' ').toLowerCase()

// The name without the Mr / Ms at its end, and the title it said. "朱" with
// Mr and "朱先生" with Mr are one person, as the form shows both as 朱先生.
export function who(name: string, title: Title): { base: string; title: Title } {
  const n = bare(name)
  for (const x of TITLES) {
    const at = titleAt(n, x)
    if (at > 0 && (title === '' || title === x.is)) return { base: n.slice(0, at), title: x.is }
  }
  return { base: n, title }
}
// Whether a name already ends in Mr or Ms ("陈志明先生", "林小姐"): the list
// then shows no Mr / Ms of its own after it.
export function saysTitle(name: string): boolean {
  const n = bare(name)
  return TITLES.some(x => titleAt(n, x) > 0)
}
export const personKey = (name: string, title: Title) => { const w = who(name, title); return w.base + '|' + w.title }

// contactsOf: the people, the most recently used first, each with up to three
// numbers; and every number once, with whose it is. The login number is one
// of them even when no address has it.
export function contactsOf(saved: Saved[], login: string): { people: Person[]; phones: Phone[] } {
  // the most recently used address first; the server's order where it does not say
  const order = saved.map((a, i) => ({ a, i, at: a.last_used_at ? Date.parse(a.last_used_at) || 0 : 0 }))
    .sort((x, y) => y.at - x.at || x.i - y.i).map(x => x.a)
  const people: Person[] = [], phones: Phone[] = []
  const byKey = new Map<string, Person>(), byPhone = new Map<string, Phone>()
  for (const a of order) {
    const name = a.contact_name.trim(), phone = a.phone.trim()
    if (!name && !phone) continue
    let p: Person | undefined
    if (name) {
      const key = personKey(name, a.title)
      p = byKey.get(key)
      if (!p) { p = { key, name, title: who(name, a.title).title, phones: [] }; byKey.set(key, p); people.push(p) }
      if (phone && !p.phones.includes(phone) && p.phones.length < MAX_PHONES) p.phones.push(phone)
    }
    if (phone) {
      let n = byPhone.get(phone)
      if (!n) { n = { phone, people: [], login: phone === login }; byPhone.set(phone, n); phones.push(n) }
      if (p && !n.people.some(x => x.key === p!.key)) n.people.push({ key: p.key, name: p.name, title: p.title })
    }
  }
  if (login && !byPhone.has(login)) phones.push({ phone: login, people: [], login: true })
  return { people: people.slice(0, MAX_PEOPLE), phones }
}

// The people to offer for what is typed in the name box: all of them while it
// is empty, else those whose name has it in it. Nothing when what is typed is
// already one of them, or matches nobody.
export function peopleFor(people: Person[], typed: string): Person[] {
  const q = bare(typed)
  if (!q) return people
  if (people.some(p => bare(p.name) === q)) return []
  return people.filter(p => bare(p.name).includes(q))
}

// The numbers to offer in the phone box: the named person's first (when the
// name box holds one of the people), then the others; those with the typed
// digits in them. A box that holds one of them already (the login number a
// new address starts with) offers them all, to change it for another.
export function phonesFor(c: { people: Person[]; phones: Phone[] }, name: string, title: Title, typed: string): { mine: Phone[]; others: Phone[] } {
  let digits = typed.replace(/\D/g, '').replace(/^0+/, '')
  if (digits.length >= 7 && c.phones.some(p => p.phone.replace(/\D/g, '').endsWith(digits))) digits = ''
  const has = (p: Phone) => !digits || p.phone.replace(/\D/g, '').includes(digits)
  const key = name.trim() ? personKey(name, title) : ''
  const person = key ? c.people.find(p => p.key === key || personKey(p.name, '') === personKey(name, '')) : undefined
  const mine = person ? person.phones.map(x => c.phones.find(p => p.phone === x)!).filter(has) : []
  const others = c.phones.filter(p => !mine.includes(p) && has(p))
  return { mine, others }
}
