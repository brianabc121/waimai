// A staff member's own 常用备注 (docs/NOTE_MEMORY_DESIGN.md), shared by the
// dine-in desk and the delivery desk: read once when a desk opens, again
// after every round or order that went through (the server keeps the new
// phrases then), and changed at once when one is taken out.
import { ref } from 'vue'
import { del, get } from './api'
import { forgetLocal, type MemField, type NoteMemory } from './noteMemory'
import './noteMemoryStrings'
import { oneList } from './retry'

export const staffMemory = ref<NoteMemory | null>(null)
const list = oneList()

// loadStaffMemory reads the list; a failure leaves the old one (the desk
// works without it).
export async function loadStaffMemory() {
  try { await list.read(() => get<NoteMemory>('/merchant/note-memory'), m => { staffMemory.value = m }) } catch { /* the desk works without it */ }
}

export async function forgetStaffNote(field: MemField, text: string) {
  if (staffMemory.value) staffMemory.value = forgetLocal(staffMemory.value, field, text)
  try { await list.change(() => del<NoteMemory>('/merchant/note-memory', { field, text }), m => { staffMemory.value = m }) } catch { await loadStaffMemory() }
}
