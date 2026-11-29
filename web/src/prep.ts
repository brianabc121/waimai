// A store getting ready (docs/MERCHANT_SIGNUP_DESIGN.md §6): customers cannot
// order until its owner opens it. The back office keeps what the server says
// here, for the bar on top of every page and for the opening guide.
import { reactive } from 'vue'
import { get, post } from './api'

export interface StorePrep {
  preparing: boolean; opened_at: string | null; slug: string; store_no: number
  // only for the owner: the link to try ordering, and how many new ones today
  try_token?: string; try_left: number
  // whether the store sells for delivery or pickup, which the mall lists
  sells: boolean
}

export const prep = reactive<{ branch: number; info: StorePrep | null }>({ branch: 0, info: null })

export async function loadPrep(branch: number): Promise<StorePrep | null> {
  const info = await get<StorePrep>(`/merchant/branches/${branch}/prep`).catch(() => null)
  prep.branch = branch; prep.info = info
  return info
}

export async function newTryLink(branch: number) {
  prep.info = await post<StorePrep>(`/merchant/branches/${branch}/prep/try-link`)
}

export async function openStore(branch: number, mall: boolean) {
  prep.info = await post<StorePrep>(`/merchant/branches/${branch}/open`, { mall })
}
