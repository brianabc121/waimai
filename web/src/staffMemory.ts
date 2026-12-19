// A staff member's own 常用备注 (docs/NOTE_MEMORY_DESIGN.md), shared by the
// dine-in desk and the delivery desk: read once when a desk opens, again
// after every round or order that went through (the server keeps the new
// phrases then), and changed at once when one is taken out.
import { ref } from 'vue'
import { del, get } from './api'
import { forgetLocal, type MemField, type NoteMemory } from './noteMemory'
import './noteMemoryStrings'

export const staffMemory = ref<NoteMemory | null>(null)

// loadStaffMemory reads the list; a failure leaves the old one (the desk
// works without it).
export async function loadStaffMemory() {
  try { staffMemory.value = await get<NoteMemory>('/merchant/note-memory') } catch { /* the desk works without it */ }
}

export async function forgetStaffNote(field: MemField, text: string) {
  if (staffMemory.value) staffMemory.value = forgetLocal(staffMemory.value, field, text)
  try { staffMemory.value = await del<NoteMemory>('/merchant/note-memory', { field, text }) } catch { await loadStaffMemory() }
}
