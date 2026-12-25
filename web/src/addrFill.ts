// What picking a saved address writes into the customer's edit form, and what
// picking another one takes back. No Vue and no texts here, so
// tests/addrfill.test.mjs runs it as it is.

export interface AddrForm { customer_name: string; phone: string; address_unit: string; address_note: string }

// addrFill keeps what the form had. The unit and the way belong to the
// address: another one (null: the order's own again) puts back those the form
// had at first. The name and the phone go back only while they are still what
// the address wrote: a number typed by hand after picking B was lost, without
// a word, when C was picked (review d70f746 F14-5).
export function addrFill() {
  let first: AddrForm | null = null
  let wrote: { [k in 'customer_name' | 'phone']?: { now: string; was: string } } = {}
  return (form: AddrForm, a: Partial<AddrForm> | null): AddrForm => {
    const out = { ...form }
    if (first) {
      out.address_unit = first.address_unit; out.address_note = first.address_note
      for (const k of ['customer_name', 'phone'] as const) if (wrote[k] && form[k] === wrote[k]!.now) out[k] = wrote[k]!.was
    }
    wrote = {}
    if (!a) { first = null; return out }
    first ??= { ...form }
    for (const k of ['customer_name', 'phone'] as const) if (a[k]) { wrote[k] = { now: a[k]!, was: out[k] }; out[k] = a[k]! }
    if (a.address_unit !== undefined) out.address_unit = a.address_unit
    if (a.address_note !== undefined) out.address_note = a.address_note
    return out
  }
}
