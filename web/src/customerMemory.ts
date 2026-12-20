// A signed-in customer's own 常用备注 (docs/NOTE_MEMORY_DESIGN.md §6.3, §7):
// shared by the item sheet (store page and scanned table) and checkout. Read
// when a note first shows, again after an order or a round went through (the
// server keeps the new phrases then), and changed at once when one is taken
// out, all are cleared or keeping is turned off.
import { ref } from 'vue'
import { del, get, put } from './api'
import { customer } from './customer'
import { forgetLocal, type MemField, type NoteMemory } from './noteMemory'
import './noteMemoryStrings'

export const customerMemory = ref<NoteMemory | null>(null)
let readFor = '' // the account the list is of
let stale = true

// loadCustomerMemory reads the list when it is not read yet for this
// account, or an order went through since; a failure leaves the old one.
export async function loadCustomerMemory(force = false) {
  if (!customer.verified) { customerMemory.value = null; readFor = ''; return }
  if (!force && !stale && readFor === customer.phone) return
  try {
    customerMemory.value = await get<NoteMemory>('/customer/note-memory')
    readFor = customer.phone; stale = false
  } catch { /* the note works without it */ }
}

// customerMemoryStale: an order or a round went through, read again next time.
export function customerMemoryStale() { stale = true }

export async function forgetCustomerNote(field: MemField, text: string) {
  if (customerMemory.value) customerMemory.value = forgetLocal(customerMemory.value, field, text)
  try { customerMemory.value = await del<NoteMemory>('/customer/note-memory', { field, text }) } catch { await loadCustomerMemory(true) }
}

// clearCustomerNotes is 清空全部.
export async function clearCustomerNotes() {
  if (customerMemory.value) customerMemory.value = { ...customerMemory.value, item: [], order: [] }
  try { customerMemory.value = await del<NoteMemory>('/customer/note-memory/all') } catch { await loadCustomerMemory(true) }
}

// setRememberNotes is 记住我写的备注 (Q10): off clears what was kept.
export async function setRememberNotes(on: boolean): Promise<boolean> {
  try {
    customerMemory.value = await put<NoteMemory>('/customer/note-memory/settings', { remember: on })
    readFor = customer.phone; stale = false
    return true
  } catch { return false }
}
