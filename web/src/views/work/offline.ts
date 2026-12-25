// Rider steps taken without signal. Each step is kept on the phone and sent
// in order once the network is back. The server ignores a step it already
// has, so sending one twice is harmless.
import { reactive } from 'vue'
import { newKey, post } from '../../api'
import type { Order } from '../../types'

import { opQueue, type Op, type Rejected } from './opqueue'
export type { Op, Rejected }

// The queue belongs to the signed-in account (opqueue.ts): useQueue(user)
// when the workbench opens, dropQueue() on signing out.
export const queue = reactive<{ ops: Op[] }>({ ops: [] })
const q = opQueue(localStorage, op => post(`/rider/tasks/${op.task}/${op.action}`, { ...op.body, op_id: op.id, at: op.at }), queue)
export const useQueue = (user: number) => q.own(user)
export const dropQueue = () => q.drop()

export function enqueue(o: Order, action: string, body: Record<string, unknown>) {
  q.enqueue({ id: newKey(), task: o.delivery!.id, order: o.id, no: o.public_no, action, body, at: new Date().toISOString() })
}

// What a queued step will do to a task, so the screen moves on while offline.
const after: Record<string, [string, string]> = {
  pickup: ['picked_up', 'out_for_delivery'], arrive: ['arrived', 'arrived'],
  deliver: ['delivered', 'delivered'],
  // a 商家拼单's bag left at the shelf: without it the order stayed open, and a second tap queued a second step (review d70f746 F02-2)
  leave: ['delivered', 'delivered'], fail: ['failed', 'delivery_failed'],
}
const rank = ['assigned', 'picked_up', 'arrived', 'delivered', 'failed']
export function overlay(tasks: Order[]): Order[] {
  if (!queue.ops.length) return tasks
  return tasks.map(o => {
    let out = o
    for (const op of queue.ops) {
      if (op.order !== o.id || !out.delivery) continue
      const d = out.delivery
      // the wait at the door starts when the phone said so; calls and
      // messages are counted (docs/DELIVERY_FAIL_DESIGN.md §4.1)
      if (op.action === 'wait') {
        if (!d.wait_started_at && (d.status === 'picked_up' || d.status === 'arrived'))
          out = { ...out, fulfillment_status: 'arrived', delivery: { ...d, status: 'arrived', wait_started_at: op.at, wait_minutes: d.wait_for || 10 } }
        continue
      }
      if (op.action === 'contact') {
        out = op.body.kind === 'text' ? { ...out, delivery: { ...d, texts: (d.texts ?? 0) + 1 } } : { ...out, delivery: { ...d, calls: (d.calls ?? 0) + 1 } }
        continue
      }
      const next = after[op.action]
      if (op.order !== o.id || !next || !out.delivery || rank.indexOf(next[0]) <= rank.indexOf(out.delivery.status)) continue
      out = { ...out, fulfillment_status: next[1], delivery: { ...out.delivery, status: next[0] } }
    }
    return out
  })
}

export const send = () => q.send()
export const sendAll = () => q.sendAll()
