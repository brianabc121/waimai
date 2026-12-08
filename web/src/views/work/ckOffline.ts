// Checklist items done without signal (docs/CHECKLIST_DESIGN.md §7.7): kept
// on the phone under the person's account, apart from the rider's steps, and
// sent once the network is back with the phone's time; the server marks
// them "sent later" and refuses any done more than two hours before. Photos
// are not kept: they are taken with signal.
import { reactive } from 'vue'
import { newKey, post } from '../../api'
import { opQueue, type Op, type Rejected } from './opqueue'
export type { Rejected }

// the same queue as the rider's, under keys of its own ("ck-work-ops:12")
const keep = {
  getItem: (k: string) => localStorage.getItem('ck-' + k),
  setItem: (k: string, v: string) => localStorage.setItem('ck-' + k, v),
  removeItem: (k: string) => localStorage.removeItem('ck-' + k),
}
export const ckQueue = reactive<{ ops: Op[] }>({ ops: [] })
// task is the item (a refused one takes nothing else with it), order its time
const q = opQueue(keep, op => post(`/work/checklist-marks/${op.task}`, { ...op.body, offline: true, at: op.at }), ckQueue)
export const ownCkQueue = (user: number) => q.own(user)
export const dropCkQueue = () => q.drop()
export const sendCkQueue = (): Promise<Rejected[]> => q.send()
export function queueMark(runID: number, markID: number, name: string, body: Record<string, unknown>) {
  q.enqueue({ id: newKey(), task: markID, order: runID, no: name, action: 'mark', body, at: new Date().toISOString() })
}
// the items of a time waiting to be sent
export const queuedIn = (runID: number) => new Set(ckQueue.ops.filter(o => o.order === runID).map(o => o.task))
