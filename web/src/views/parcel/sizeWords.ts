// A parcel typed, in words (docs/PARCEL_DESIGN.md §23): its volume, its
// volume weight and its weight, and which of them each line charges by. The
// size card of a forwarder's page and 寄快递's one line say it alike. Every
// number is the server's (StoreQuote).
import { t } from '../../i18n'
import { cbm, kg, type ParcelLine, type StoreQuote } from '../../parcel'
import { weightGroups, type WeightGroup } from './parcelPick'

export const num = (n: number) => n.toLocaleString()
// a volume of a few cubic centimetres is no "0 m³"
export const volumeText = (v: number) => v < 1000 ? `${num(v)} cm³` : cbm(v)

export function sizeWords(q: StoreQuote, lines: ParcelLine[]) {
  const { groups, byVolume } = weightGroups(lines, q.quotes)
  // two weights that differ by grams only show their grams: "5 kg is more than 5 kg" says nothing
  const close = groups.some(g => g.volumeG !== q.weight_g && kg(g.volumeG) === kg(q.weight_g))
  const w3 = (g: number) => close ? `${(g / 1000).toLocaleString(undefined, { maximumFractionDigits: 3 })} kg` : kg(g)
  // "heavier" only where there is another weight to be heavier than
  const heavier = (g: WeightGroup) => g.divisor > 0 && g.volumeG !== q.weight_g
  function says(g: WeightGroup): string {
    const v = w3(g.volumeG), w = w3(q.weight_g)
    if (!g.divisor) return t('jy.h.sz_no_volw', { w })
    if (g.by === 'volume') return q.weight_g ? t('jy.h.sz_by_vol', { v, w }) : t('jy.h.sz_only_vol', { v })
    return t(heavier(g) ? 'jy.h.sz_by_act' : 'jy.h.sz_same', { v, w })
  }
  return { groups, byVolume, w3, heavier, says }
}
