// The dispatch desk's blocks of a 商家拼单 that goes to one place (SJ27), and
// how many orders go in one hand-out. No Vue and no texts here, so
// tests/runblock.test.mjs runs it as it is.

// the most orders given to a rider at a time (the server's dispatchBatchMax)
export const PICK_MAX = 20

// blockOf: the orders of a run that stand together. Those a rider has are
// that rider's block: "选这一批" over two riders' orders gave the one's to the
// other (review d70f746 F14-3). One brought back by an outside courier has no
// rider and is not one still to go out either (review bea0966 F14-6). '' for
// an order of no such run.
export const blockOf = (run: number, given: boolean, rider: number) => run ? `${run}:${!given ? 0 : rider || 'back'}` : ''

// pickMore adds ids to those picked, as many as still go in one hand-out.
export const pickMore = (picked: number[], ids: number[]) =>
  [...new Set([...picked, ...ids])].slice(0, Math.max(PICK_MAX, picked.length))

// allIn: they are all picked, or as many as go in one hand-out and some of
// them among these: the box is ticked and the next tap unticks it.
export const allIn = (picked: number[], ids: number[]) => ids.length > 0
  && (ids.every(id => picked.includes(id)) || picked.length >= PICK_MAX && ids.some(id => picked.includes(id)))
