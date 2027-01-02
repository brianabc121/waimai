import type { AdminChain } from './chainAdminStrings'
export interface MerchantRow {
  id: number; name: string; status: 'active' | 'suspended' | 'deleted'; contact_name: string; contact_phone: string; contact_phone_ext?: string; note: string
  suspend_reason: string; suspended_at: string | null; deleted_at: string | null; created_at: string
  branch_count: number; slugs: string[]; orders_today: number; orders_7d: number
  // who opened it, and a store still getting ready or new (docs/MERCHANT_SIGNUP_DESIGN.md §9.2)
  source?: 'platform' | 'self'; preparing?: boolean; new_until?: string | null
  // open warning signs, and archived because it never opened (§8.3, §8.7)
  flags?: number; archived?: boolean
}
export interface AdminBranch {
  id: number; merchant_id: number; merchant_name: string; slug: string; name: string; name_en: string; timezone: string; currency: string; country_code: string
  address: string; phone: string; phone_ext?: string; paused: boolean; open_now: boolean; orders_today: number; items_on_sale: number
  // daily checklists on, and the per cent done of the last 7 days (no photos)
  checklists?: number; checklist_rate?: number | null
  // stock on, and the merchant's stock items (docs/INVENTORY_DESIGN.md §19)
  stock_on?: boolean; stock_items?: number
  // its 进阶功能 as its owner's back office has them, and the ones on (docs/MERCHANT_FEATURES_DESIGN.md §11);
  // on the merchant's page only, none for one that only hires or lists homes
  features?: import('../../types').BranchRole['features']; features_on?: string[]
}
// The platform's block of 进阶功能 (docs/MERCHANT_FEATURES_DESIGN.md §11, §21.8)
export type StoreKind = 'goods' | 'services' | 'parcel'
export interface PlatformFeature {
  key: string; no: number; group: string; money?: boolean
  // kinds: the kinds of store that have it; new_for: those a new store of opens with it
  kinds: StoreKind[]; new_for: StoreKind[]
  // closed: not offered; closed_off: turned off for the stores that have it; gone: the platform's own switch is off
  closed: boolean; closed_off: boolean; gone?: boolean
  stores: number; on: number; opened_30: number; closed_30: number
  // the system's suggestion of it in the last 30 days: made, 看看, 不用了 (§11)
  tips_30: number; looks_30: number; nos_30: number
}
export interface PlatformSkip { key: string; branch_id: number; branch_name: string; merchant_name: string; why: 'in_use' | 'needed' | 'not_ready'
  check?: { needed_by: string[]; blocks: { kind: string; count: number; items: string[] }[] } }
export interface PlatformFeatures { groups: string[]; kinds: StoreKind[]; features: PlatformFeature[]; updated_at: string | null; updated_by: string
  turned_off: number; turned_on: number; skipped: PlatformSkip[] }
export interface MerchantUser {
  id: number; username: string; display_name: string; phone: string; active: boolean; last_login_at: string | null
  roles: { branch_id: number; branch_name: string; role: string }[]
  two_step?: boolean
}
export interface MerchantDetail {
  merchant: MerchantRow
  stats: { orders_today: Record<string, number>; orders_7d: number; completed_7d: number; revenue_7d: { currency: string; amount: number }[] }
  branches: AdminBranch[]; users: MerchantUser[]
  reports: { id: number; branch_id: number; branch_name: string; reason: string; detail: string; contact: string; created_at: string }[]
  chain: AdminChain | null
}
export interface AdminItemRow {
  id: number; branch_id: number; branch_name: string; merchant_id: number; merchant_name: string; currency: string
  category_id: number; category_name: string; station_name: string; name: string; name_en: string; image_url: string
  price: number; published: boolean; sold_out: boolean; left: number | null; needs_prep: boolean; group_count: number; updated_at: string
}
export interface AuditEntry {
  id: number; admin_id: number; admin_name: string; action: string; target_type: string; target_id: number | null
  detail: Record<string, unknown>; ip: string; created_at: string
}
export interface WorkerInstance {
  instance: string; hostname: string; embedded: boolean; started_at: string; last_beat_at: string; last_loop_ms: number; online: boolean
}
export interface WorkerTask {
  task: string; interval_seconds: number; last_started_at: string | null; last_ok_at: string | null; last_duration_ms: number
  last_count: number; last_error: string; last_error_at: string | null; runs: number; failures: number; ok: boolean
}
export interface QueueKind { kind: string; pending: number; running: number; failed: number; done_24h: number }
export interface WorkerStatus {
  now: string; instances: WorkerInstance[]; tasks: WorkerTask[]
  queue: { pending: number; running: number; failed: number; done_24h: number; oldest_wait_seconds: number; by_kind: QueueKind[] }
  // what the nightly checks found (docs/RECOMPUTE_DESIGN.md 5.1, CF13): kept amounts that did not
  // match, orders that break a pricing rule, what has grown past its limit
  faults: StoredFault[]
  order_check: { ran_at: string; checked: number; wrong: number } | null
}
export interface StoredFault {
  id: number; kind: string; group: 'amounts' | 'order_money' | 'growth'; scope: string; part: string; currency: string
  stored: string; live: string; found_at: string; seen_at: string
}
export type JobStatus = 'pending' | 'running' | 'done' | 'failed' | 'discarded'
export interface JobRow {
  id: number; kind: string; status: JobStatus; attempts: number; max_attempts: number; subject: string
  run_at: string; created_at: string; finished_at: string | null; last_error: string; message?: string
}
export interface ApiPoint { t: string; ok: number; c4: number; c5: number; p50: number; p95: number }
export interface ApiTotals { requests: number; c4: number; c5: number; limited: number; p50: number; p95: number; max_ms: number }
export interface ApiRoute { method: string; route: string; count: number; c4: number; c5: number; p50: number; p95: number; max_ms: number }
export interface ApiStreams { instances: number; customer: number; table: number; store: number; rider: number }
export interface ApiMetrics { range: string; step_seconds: number; series: ApiPoint[]; totals: ApiTotals; routes: ApiRoute[]; streams: ApiStreams }
export interface ApiError {
  id: number; at: string; request_id: string; method: string; route: string; status: number; code: string
  duration_ms: number; user_id: number | null; message: string
}
export type Health = 'ok' | 'warn' | 'bad'
export interface Overview {
  now: string
  api: { state: Health; requests: number; error_rate: number; p95: number; instances: number }
  worker: { state: Health; online: number; failing_tasks: string[] }
  // stopped: requests of the last day whose query was stopped at its limit; hints: notifications a second
  db: { state: Health; ping_ms: number; in_use: number; max: number; stopped: number; hints: number; hints_most: number }
  queue: { state: Health; pending: number; failed: number; oldest_wait_seconds: number }
  chat: { on: boolean; state: Health; error?: string }
  day: ApiTotals; orders_today: number; stores_open: number; stores_total: number
  hour: ApiPoint[]; errors: ApiError[]
  opening?: OpeningCounts
}

// New stores and the self-service sign-up (docs/MERCHANT_SIGNUP_DESIGN.md §8, §9)
export interface OpeningCounts { signups: number; opened: number; new: number; to_review: number; requests: number }
export interface MerchantFlag { id: number; kind: string; detail: string; created_at: string; cleared_at?: string | null; cleared_by?: string }
export interface NewStoreRow {
  merchant_id: number; name: string; status: 'active' | 'suspended' | 'deleted'; archived: boolean
  branch_id: number; branch_name: string; slug: string; currency: string; country: string; country_code: string; phone: string
  created_at: string; new_until: string | null; reviewed_at?: string | null; opened_at: string | null; open_requested_at: string | null
  mall_listed: boolean; mall_hidden: boolean; business_type: string; signup_from: string; logo_url: string; cover_url: string
  // a merchant who only hires (docs/OPEN_HIRING_DESIGN.md §4.3)
  hire_only?: boolean
  done: number; total: number; next: string; items: number; orders: number; reports: number; flags: MerchantFlag[]
}
export interface NewStoreList { items: NewStoreRow[]; total: number; counts: Record<string, number>; today: OpeningCounts }
export interface NewStoreLimits {
  until: string; sms_day: number; sms_today: number; vision_day: number; staff_max: number; staff: number
  upload_mb: number; upload_used: number; stored_value: boolean
}
export interface NewStoreDetail extends NewStoreRow {
  all_flags: MerchantFlag[]; goods: { id: number; name: string; price: number; image_url: string; published: boolean }[]
  report_list: MerchantDetail['reports']; history: AuditEntry[]; limits: NewStoreLimits | null
}
export interface SignupSettings {
  enabled: boolean; approval: 'auto' | 'platform'; countries: string[]; per_ip_day: number; new_days: number
  new_sms_day: number; new_vision_day: number; new_staff_max: number; new_upload_mb: number; new_stored_value: boolean
  report_hide: number; archive_days: number; brands: string[]; otp_alert_day: number; contact: string
  updated_at?: string; updated_by?: string
}
export interface SignupFunnel {
  days: number; steps: { key: string; count: number }[]; worst: string; tried: number; tried_opened: number
  codes: number; created: number; limited: number; robots: number; refused: number; otp_all: number; otp_alert: number; captcha_on: boolean
}
