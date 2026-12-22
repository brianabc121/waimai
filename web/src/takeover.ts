// The cards of the rider sent to take bags over (docs/RIDER_SWAP_DESIGN.md §4.4), one for each rider who broke
// down. The server sends the lines that ended (called off, not taken, taken over) for 30 minutes along with the ones
// still going, oldest arrangement first, each with its own meeting point; what the card says on top is of a line
// still going (review R11 F03-4: a hand-over called off at one place and arranged again at another showed and
// navigated to the first).
import type { SwapLine } from './riderSwap'

export interface TakeGroup {
  id: number; lines: SwapLine[]; going: SwapLine[]
  // the line the top of the card reads: the first still going, else the first of all
  first: SwapLine
  // the orders this card is about: still to take or taken, not the ones called off or not taken
  n: number
  // "the other rider cannot be found" told to the store
  lost: boolean
  // all taken over: nothing still going, some taken, none left with the other rider as "not taken"
  allTaken: boolean
}

export function takeGroups(swaps: SwapLine[]): TakeGroup[] {
  const m = new Map<number, SwapLine[]>()
  for (const s of swaps) m.set(s.trouble_id, [...(m.get(s.trouble_id) ?? []), s])
  return [...m.values()].map(lines => {
    const going = lines.filter(s => s.status === 'going')
    const done = lines.filter(s => s.status === 'done').length
    return {
      id: lines[0].trouble_id, lines, going, first: going[0] ?? lines[0],
      n: going.length + done || lines.length,
      lost: going.some(s => !!s.lost_at),
      allTaken: !going.length && done > 0 && !lines.some(s => s.status === 'missed'),
    }
  })
}
