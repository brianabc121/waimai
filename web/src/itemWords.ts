// The words itemRows.ts writes a line's choices in, by who reads them.
import { both, isZh, mn, money, pick, t } from './i18n'
import type { RowWords } from './itemRows'

const sep = () => isZh() ? '、' : ', '

// staffWords: the back office, in its language, the extras with their prices.
export function staffWords(currency?: string): RowWords {
  return {
    option: o => pick(o.name, o.name_en), group: o => pick(o.group, o.group_en),
    tag: x => x.name, tagGroup: x => x.group, sep: sep(), note: t('note'),
    money: currency != null ? v => money(v, currency) : undefined,
  }
}

// kitchenWords: the kitchen's and packers' screens and the ticket for a
// mixed team: both names of a choice ("大杯 / Large"); prices when a
// currency is given (the ticket), none on the screens.
export function kitchenWords(currency?: string): RowWords {
  return { ...staffWords(currency), option: o => both(o.name, o.name_en) }
}

// customerWords: the customer's pages, in their language when the server
// sent it.
export function customerWords(currency?: string): RowWords {
  return {
    option: o => mn(o), group: o => o.group_tr || mn({ name: o.group, name_en: o.group_en }),
    tag: x => x.name_tr || x.name, tagGroup: x => x.group_tr || x.group, sep: sep(), note: t('tp.c.note'),
    money: currency != null ? v => money(v, currency) : undefined,
  }
}
