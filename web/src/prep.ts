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
  // opening waits for the platform (and when the owner asked); archived
  // because it never opened; its limits while new (docs/MERCHANT_SIGNUP_DESIGN.md §8)
  needs_approval?: boolean; open_requested_at?: string | null; archived?: boolean
  new_store?: NewStoreLimits | null
}

export interface NewStoreLimits {
  until: string; sms_day: number; sms_today: number; vision_day: number; staff_max: number; staff: number
  upload_mb: number; upload_used: number; stored_value: boolean
}

export const prep = reactive<{ branch: number; info: StorePrep | null }>({ branch: 0, info: null })

// only the store asked for last sets the bar: a late answer for the store
// before is dropped (review 5b80f72 F02-35)
let prepSeq = 0
export async function loadPrep(branch: number): Promise<StorePrep | null> {
  const n = ++prepSeq
  const info = await get<StorePrep>(`/merchant/branches/${branch}/prep`).catch(() => null)
  if (n === prepSeq) { prep.branch = branch; prep.info = info }
  return info
}

export async function newTryLink(branch: number) {
  prep.info = await post<StorePrep>(`/merchant/branches/${branch}/prep/try-link`)
}

export async function openStore(branch: number, mall: boolean) {
  prep.info = await post<StorePrep>(`/merchant/branches/${branch}/open`, { mall })
}

// restoreStore brings back a store archived because it never opened.
export async function restoreStore(branch: number) {
  prep.info = await post<StorePrep>(`/merchant/branches/${branch}/restore`)
}
