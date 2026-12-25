// Suspend, resume, delete and restore are offered both in the list and on the
// detail page. Each returns true when something changed.
import { ApiError, del, post } from '../../api'
import { has, money, t } from '../../i18n'
import type { MerchantRow } from './types'

export async function suspendMerchant(m: MerchantRow): Promise<boolean> {
  const reason = prompt(`${t('ad.suspend_merchant')}: ${m.name}\n${t('ad.suspend_hint')}\n\n${t('ad.suspend_reason')}`, '')
  if (reason === null) return false
  await post(`/admin/merchants/${m.id}/suspend`, { reason })
  return true
}

export async function resumeMerchant(m: MerchantRow): Promise<boolean> {
  await post(`/admin/merchants/${m.id}/resume`)
  return true
}

export async function deleteMerchant(m: MerchantRow): Promise<boolean> {
  const name = prompt(`${t('ad.delete_merchant')}: ${m.name}\n${t('ad.delete_hint')}`, '')
  if (name === null) return false
  try { await del(`/admin/merchants/${m.id}`, { confirm_name: name }) } catch (e) {
    // money still between it and the platform or its customers: said in words, with how much
    if (!(e instanceof ApiError) || !has('ad.del.e.' + e.code)) throw e
    const d = e.details ?? {}, v = Number(d.due ?? d.balance ?? 0)
    throw new Error(t('ad.del.e.' + (e.code === 'MB_OPEN' && v < 0 ? 'MB_OWES' : e.code), { v: money(Math.abs(v), d.currency) }))
  }
  return true
}

export async function restoreMerchant(m: MerchantRow): Promise<boolean> {
  await post(`/admin/merchants/${m.id}/restore`)
  return true
}
