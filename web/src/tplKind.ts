// What a stock template loses when its kind is changed with rows in it
// (review 21f1e0c F05a+F05b-13): a row of a stock item the new kind cannot
// hold leaves, a write-off template holds 20 rows and not 100, and a way of
// filling the new kind does not have (补到标准量 on a write-off) becomes
// another. The editor did all that without a word, and changing the kind
// back brought nothing back: it asks first now, with these numbers.
// No imports: the unit tests load it by itself.

export interface KindRow { stock_item_id: number; how: string }

export function kindLoss(rows: KindRow[], fits: (id: number) => boolean, hows: string[], max: number): { gone: number; how: number } {
  const filled = rows.filter(r => r.stock_item_id).length
  // as the editor does it: what does not fit leaves, then the first so many
  // rows stay (an empty row among them takes a place too)
  const kept = rows.filter(r => !r.stock_item_id || fits(r.stock_item_id)).slice(0, max).filter(r => r.stock_item_id)
  return { gone: filled - kept.length, how: kept.filter(r => !hows.includes(r.how)).length }
}
