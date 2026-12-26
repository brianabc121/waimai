// A signed-in customer's own 常用备注 (docs/NOTE_MEMORY_DESIGN.md §6.3, §7):
// shared by the item sheet (store page and scanned table) and checkout. Read
// when a note first shows, again after an order or a round went through (the
// server keeps the new phrases then), and changed at once when one is taken
// out, all are cleared or keeping is turned off.
import { ref, watch } from 'vue'
import { del, get, put } from './api'
import { customer } from './customer'
import { forgetLocal, type MemField, type NoteMemory } from './noteMemory'
import './noteMemoryStrings'
import { oneList } from './retry'

export const customerMemory = ref<NoteMemory | null>(null)
let readFor = '' // the account the list is of
let stale = true
const turns = oneList()

// The list is one account's. Signed out, or another account signed in, it
// is gone at once: on a shared device the next customer saw the phrases the
// one before had written, under their own note, for as long as their own
// list was being read, and for good when that failed (review 21f1e0c F02-9).
watch(() => [customer.verified, customer.phone], () => {
  if (!customer.verified || readFor !== customer.phone) { customerMemory.value = null; readFor = ''; stale = true }
}, { flush: 'sync' })

// loadCustomerMemory reads the list when it is not read yet for this
// account, or an order went through since; a failure leaves the account's
// own old one (never another account's).
export async function loadCustomerMemory(force = false) {
  if (!customer.verified) { customerMemory.value = null; readFor = ''; return }
  if (readFor !== customer.phone) { customerMemory.value = null; readFor = '' }
  if (!force && !stale && readFor === customer.phone) return
  const who = customer.phone
  try {
    await turns.read(() => get<NoteMemory>('/customer/note-memory'), list => {
      if (!customer.verified || customer.phone !== who) return // signed out, or someone else, while it was read
      customerMemory.value = list
      readFor = who; stale = false
    })
  } catch { /* the note works without it */ }
}

// customerMemoryStale: an order or a round went through, read again next time.
export function customerMemoryStale() { stale = true }

// changed keeps the list a change answers with, when it is still the same
// account's: signed out and another in meanwhile, the next customer had the
// phrases of the one before under their own note (review d70f746 F02…-8).
async function changed(ask: () => Promise<NoteMemory>): Promise<boolean> {
  const who = customer.phone
  const same = () => customer.verified && customer.phone === who
  await turns.change(() => same() ? ask() : Promise.reject(new Error('another account')), list => {
    if (!same()) return
    customerMemory.value = list
    readFor = who
  })
  return same()
}

export async function forgetCustomerNote(field: MemField, text: string) {
  if (customerMemory.value) customerMemory.value = forgetLocal(customerMemory.value, field, text)
  try { await changed(() => del<NoteMemory>('/customer/note-memory', { field, text })) } catch { await loadCustomerMemory(true) }
}

// clearCustomerNotes is 清空全部.
export async function clearCustomerNotes() {
  if (customerMemory.value) customerMemory.value = { ...customerMemory.value, item: [], order: [] }
  try { await changed(() => del<NoteMemory>('/customer/note-memory/all')) } catch { await loadCustomerMemory(true) }
}

// setRememberNotes is 记住我写的备注 (Q10): off clears what was kept.
export async function setRememberNotes(on: boolean): Promise<boolean> {
  try {
    if (!await changed(() => put<NoteMemory>('/customer/note-memory/settings', { remember: on }))) return false
    stale = false
    return true
  } catch { return false }
}
