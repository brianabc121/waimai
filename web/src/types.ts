import type { ParcelInfo, ParcelPoint } from './parcel'
import type { HandoffOrder } from './handoffCheck'
import type { ChainWallet } from './hqWallet'
import type { ChangeRule, ChangeTo, TenderChange } from './changeSplit'
import type { RiderTrouble, SwapLine, TroubleBrief } from './riderSwap'
export type { ChainWallet }
export interface Branch {
  id: number; slug: string; name: string; name_en: string; address: string; phone: string
  // the phone's extension, kept apart ("转 12")
  phone_ext?: string
  timezone: string; currency: string; tax_rate_bp: number; tax_inclusive: boolean; service_charge_bp: number
  packaging_fee: number; min_order_amount: number; accept_timeout_minutes: number; addon_confirm_minutes?: number
  delivery_enabled: boolean; pickup_enabled: boolean; paused: boolean
  // getting ready: customers see "opening soon" until the owner opens the store (docs/MERCHANT_SIGNUP_DESIGN.md §6)
  preparing?: boolean; opened_at?: string | null; business_type?: string; service_modes?: string[]
  // the platform's check of massage at home (Q34)
  home_review?: '' | 'pending' | 'approved' | 'rejected'
  open_time: string; close_time: string; open_now: boolean; notify_sms: boolean
  scheduling_enabled: boolean; prep_minutes: number
  // the language the menu is written in; languages whose customers get the English menu
  menu_lang?: string; menu_langs_off?: string[]
  // the name, notice and introduction in the customer's language (customer pages)
  name_tr?: string; notice_tr?: string; intro_tr?: string
  // order numbers (docs/ORDER_TYPES_DESIGN.md §4)
  store_no?: number
  store_code?: string; day_reset_time?: string
  // a new reset time and the business day it takes effect on (docs/ORDER_SEQ_DESIGN.md §4.3)
  day_reset_next?: string; day_reset_from?: string
  kitchen_slow_minutes: number; cook_target_minutes?: number; detour_percent: number; detour_meters: number
  lat: number | null; lng: number | null; zone_mode: 'list' | 'map'; zone_tolerance_m: number
  notice: string; intro: string; baskets_enabled: boolean
  // the store's own picture and cover (店铺资料), whatever the template
  logo_url: string; cover_url: string
  // which of wechat, telegram, line, whatsapp the address form asks customers for
  contact_fields: string[]
  // where the store is, in words; empty until its location was saved on the map
  country_code: string; country: string; province: string; city: string; district: string; postal_code: string
  // a place for neighbours to meet for second-hand sales (docs/SECONDHAND_JOBS_DESIGN.md §6.5)
  meet_spot?: boolean
  online_off?: boolean // 客户端下单 off: customers look, and order with the staff (docs/MERCHANT_FEATURES_DESIGN.md §22.4)
}
export interface Station { id: number; name: string; name_en: string; active: boolean; sort: number; item_count: number; open_tasks: number }
export type LatLngPair = [number, number]
export interface Zone { id: number; name: string; name_en: string; fee: number; min_order: number; active: boolean; sort: number
  polygon: LatLngPair[]; color: string; eta_minutes: number | null }
// name_tr and the like: the text in the customer's language, when it differs (customer pages only)
export interface Option { id: number; name: string; name_en: string; price_delta: number; sold_out: boolean; name_tr?: string; code?: string
  // from an option template: minutes it adds (services), picked to start
  // with, the item set its own price (T3), the template's choice
  extra_min?: number; preset?: boolean; price_custom?: boolean; template_item_id?: number
  // what its stock allows (docs/INVENTORY_DESIGN.md §8): how many more, sold out by itself
  left?: number; auto_out?: boolean }
export interface OptionGroup { id: number; name: string; name_en: string; min_select: number; max_select: number; options: Option[]; name_tr?: string
  // set when the group comes from a priced option template (选项模板); qty:
  // one choice may be taken more than once (珍珠 ×2); pos orders it among the
  // item's groups and note templates (docs/OPTION_TEMPLATE_DESIGN.md)
  template_id?: number; template_purpose?: TemplatePurpose; qty?: boolean; pos?: number }
// Option templates (docs/OPTION_TEMPLATE_DESIGN.md): a set of choices a store
// names itself; purpose is where it started, item_note the note every item has.
export type TemplatePurpose = 'spec' | 'addon' | 'flavor' | 'order_note' | 'item_note'
export interface OptionTemplateItem { id: number; code: string; name: string; name_en: string; price: number; sold_out: boolean; active: boolean
  extra_min?: number; preset?: boolean
  // the head office's: what the choice takes from stock (docs/CHAIN_DESIGN.md §7.7)
  stock?: import('./stock').OptionStockRow[] }
// Where a note for the whole order is offered.
export type OrderNoteMode = 'delivery' | 'pickup' | 'dine_in' | 'manual' | 'booking'
export interface OptionTemplate { id: number; purpose: TemplatePurpose; name: string; title: string; title_en: string; icon: string
  min_select: number; max_select: number; allow_qty: boolean; priced: boolean; free_text: boolean; max_chars: number; placeholder: string
  // timed: the choices may add minutes (services); modes: where a note for
  // the whole order is offered
  timed?: boolean; modes?: OrderNoteMode[]
  sort: number; items: OptionTemplateItem[]; item_ids: number[]; updated_at: string
  // the store's copy of a head office template (docs/CHAIN_DESIGN.md §7.6):
  // locked at the store but for choices sold out
  hq?: boolean }
export interface StarterTemplate { key: string; icon: string; purpose: TemplatePurpose; name: string; title: string; timed?: boolean
  items: OptionTemplateItem[]; modes?: OrderNoteMode[]; added: boolean }
// An industry's examples: its templates and the item note's title and tags.
export interface StarterSet { key: string; icon: string; name: string; templates: string[]; note_title?: string; note_tags: string[] }
// What one item changes of a priced template's choice (T3): its own price
// (null follows the template), or left off this item.
export interface OptionOverride { template_item_id: number; price: number | null; hidden: boolean }
export interface Item {
  id: number; category_id: number; name: string; name_en: string; description: string; image_url: string
  price: number; published: boolean; sold_out: boolean; needs_prep: boolean
  // a good handed down by the head office (docs/CHAIN_DESIGN.md §7.8): its
  // plan price and what the store may change
  hq?: import('./hqMenu').ItemHQ
  // what its stock allows (docs/INVENTORY_DESIGN.md §8): how many more can be
  // made (customers: only from the store's hint down), sold out by itself and
  // what ran out (the store's pages), how the store takes it from stock
  left?: number; auto_out?: boolean; out_why?: string; stock_mode?: 'count' | 'recipe'
  delivery_available: boolean; pickup_available: boolean; dine_in_available?: boolean; sort: number; station_id: number | null; groups: OptionGroup[]
  // The dish page: more pictures after image_url, and a longer text.
  photos?: string[]; details?: string
  // How many were ordered so far; only the customer's store page gets it.
  sold?: number
  name_tr?: string; description_tr?: string; details_tr?: string
  // a short code staff type to find the dish, such as B1
  code?: string
  // the store's own name of a dish a brand renamed (docs/MULTI_BRAND_DESIGN.md §5)
  base_name?: string
  // Option templates the item uses, in order (the item note is not among
  // them: every item has it). Priced ones are in groups; free ones and the
  // item note (last, free set) are in notes.
  template_ids?: number[]; notes?: NoteGroup[]
  // what the item changes of its templates' choices (back office only)
  template_overrides?: OptionOverride[]
  // delivery platform prices by platform id (minor units): set by hand, and
  // what the store's markup gives (back office only)
  platform_prices?: Record<number, number>; platform_auto?: Record<number, number>
  // goods or a service (docs/BOOKING_DESIGN.md §5.1); a service's length, levels' prices, people and rooms
  kind?: 'goods' | 'service'; service?: ServiceSpec
}
// What a service has more than goods (internal/app/service_items.go).
export interface ServiceSpec {
  dur_do: number; dur_wait: number; dur_do2: number; buffer_min: number
  online_bookable: boolean; price_from: boolean; staff_need: number; chosen_fee: number | null
  level_prices: { level_id: number; price: number }[]; staff_ids: number[]; room_kinds: number[]
  // where it is done (§5.9): at the store, at the customer's home, either
  where?: 'visit' | 'home' | 'both'
  // how it is booked: a time (slot), a table by the time used (timed, §5.10), a seat of a class's session (class, §5.11)
  book_shape?: 'slot' | 'timed' | 'class'
}
export interface NoteTag { id: number; name: string; name_en: string; active: boolean; name_tr?: string }
// A free template as an item offers it (its id is the template's); the item
// note has free set: customers may also type, up to max_chars.
export interface NoteGroup { id: number; name: string; name_en: string; multi: boolean; min_select?: number; max_select?: number
  tags: NoteTag[]; name_tr?: string; template_purpose?: TemplatePurpose; free?: boolean; max_chars?: number; placeholder?: string; placeholder_tr?: string; pos: number }
// A chosen tag as the order line keeps it, under the template's title then;
// note marks the item note's tags.
export interface LineNoteTag { id: number; group: string; name: string; group_tr?: string; name_tr?: string; note?: boolean }
// A note for the whole order as a store offers it: tags only, the words go
// into the order's note.
export interface OrderNote extends NoteGroup { modes: OrderNoteMode[] }
// the goods by name alone, for pages that only pick one (GET …/good-names)
export interface GoodName { id: number; code: string; name: string; name_en: string; price: number; kind: string; image_url: string; published: boolean }
export interface GoodNames { id: number; name: string; name_en: string; items: GoodName[] }
export interface Category { id: number; name: string; name_en: string; sort: number; required?: boolean; items: Item[]; name_tr?: string }
// How many of an item may be bought: on one order, by one customer in a day.
export interface ItemLimit { item_id: number; per_order?: number; per_day?: number }
// What buying an item comes with for free (买赠): qty of gift_item_id for each one bought.
export interface ItemGift { item_id: number; gift_item_id: number; qty: number; promotion_id: number }
export interface Promotion {
  id: number; name: string; name_en: string; kind: 'amount_off' | 'percent_off' | 'free_delivery' | 'dish_percent' | 'dish_second' | 'dish_limit_order' | 'dish_limit_day' | 'dish_gift'
  item_ids?: number[]
  // a gift promotion: value of this item for each one bought of item_ids
  gift_item_id?: number | null
  threshold: number; value: number; max_discount: number | null; applies_delivery: boolean; applies_pickup: boolean
  starts_at: string | null; ends_at: string | null; daily_start: string; daily_end: string
  total_quota: number | null; per_phone_limit: number | null; used_count: number; status: string; live_now: boolean
  name_tr?: string
  scope?: 'delivery' | 'dine_in' | 'service' | 'parcel'
  // the store's brands it applies to (docs/MULTI_BRAND_DESIGN.md §10)
  brand_ids?: number[]
  // a parcel offer's lines; none = every line (docs/PARCEL_DESIGN.md JY10)
  parcel_lines?: number[]
  // a store's copy of a head office promotion: read only at the store;
  // hq_funded, the head office pays for it (docs/CHAIN_DESIGN.md §10.1, LS4)
  hq_promotion_id?: number | null
  hq_funded?: boolean
}
export type Channel = 'delivery' | 'qr' | 'ipad'
export type Layout = 'list' | 'featured' | 'grid'
// The store page's templates (docs/STORE_THEME_DESIGN.md §11): a block of
// the page as the owner arranged it, how the owner set up a template for a
// channel, and what a guest's page is drawn with.
export interface ThemeSection { id: string; type: string; off?: boolean; settings?: Record<string, unknown> }
// tokens: the owner's changes to the colour scheme (main and accent colours,
// font, corners, spacing), the rest is the scheme's
export interface ThemeLook { theme: string; version: string; preset: string; settings: Record<string, unknown>; sections: ThemeSection[]; tokens?: Record<string, string | number> }
// texts_tr: the owner's words (text and textarea settings) in the guest's
// language, by "<setting>" on the page and "<block>.<setting>" in a block
export interface StoreTheme { key: string; version: string; preset: string; tokens: Record<string, string | number>; settings: Record<string, unknown>; sections: ThemeSection[]
  texts_tr?: Record<string, string> }
// hq: a chain's head office hands the store's look down, locked (only the
// store's picks are its own) or suggested (store_themes_hq.go)
// closed: the platform has closed the published template to the store (blocked, its trial over): guests see classic meanwhile
export interface ChannelTheme { channel: Channel; brand_id: number; own: boolean; published: ThemeLook; draft: ThemeLook | null; published_at: string | null
  hq?: 'lock' | 'suggest'; closed?: boolean }
// a setting of the page or of a block (docs/STORE_THEME_API.md §6.2): max is a
// number's most, the longest words, the most goods
export type ThemeSettingType = 'select' | 'text' | 'textarea' | 'toggle' | 'number' | 'items' | 'category' | 'media'
export interface ThemeSetting { id: string; type: ThemeSettingType; options?: string[]; default: unknown; channel_default?: Partial<Record<Channel, unknown>>
  min?: number; max?: number }
// a kind of block a template has: required ones cannot be turned off, max is how many the page may have
export interface ThemeSectionDef { type: string; required?: boolean; max: number; settings: ThemeSetting[] }
// needs: what the template's first screen is made for (a hint); stores: how many open stores show it
export interface ThemeNeeds { item_photos?: number; items?: number; media?: number; intro?: boolean }
// home: the blocks the page starts with; dev: still being made (offered on a test server only);
// trial: the store is trying it before the platform lists it
// a colour scheme: the template's own, or one the platform added (named
// here; hidden: put away, no longer offered, the stores that use it keep
// it; docs/STORE_THEME_DESIGN.md §17.15)
export interface ThemePreset { key: string; tokens: Record<string, string | number>; name?: Partial<Record<string, string>>; platform?: boolean; hidden?: boolean }
export interface ThemeDef { key: string; version: string; channels: Channel[]; kinds: string[]; fit: string[]; needs: ThemeNeeds; fonts: string[]
  presets: ThemePreset[]; settings: ThemeSetting[]; home: string[]; sections: ThemeSectionDef[]
  dev?: boolean; stores?: number; trial?: boolean
  // the market (§17.14): when listed, listed in the last 30 days, what the platform's checks measured on a phone
  listed_at?: string; new?: boolean; tested?: { perf: number; a11y: number; bp: number; lcp: number; cls: number } }
// the owner's 抢先用新模板 and the templates waiting for the platform's review
export interface ThemeVolunteering { on: boolean; coming: string[] }
// the check before publishing (docs/STORE_THEME_DESIGN.md §7.4): MB11 colours
// too close (block), needs the store has less of (a hint)
export interface ThemeFinding { rule: 'MB11' | 'needs'; block: boolean; token?: string; against?: string; ratio?: number; need?: number; suggest?: string
  what?: 'item_photos' | 'items' | 'media' | 'intro'; have?: number; want?: number }
export interface ThemeFit { items: number; item_photos: number; categories: number; media: number; intro: boolean; longest_name: number
  logo: boolean; cover: boolean; business_type: string; kinds: string[]; slug: string }
export interface ThemeCheck { ok: boolean; findings: ThemeFinding[]; fit: ThemeFit }
export interface ThemeHistoryEntry { id: number; look: ThemeLook; published_at: string; by: string; restored_from: number | null }
export interface ThemePreview { token: string; expires_at: string; slug: string; channel: Channel }
export interface Storefront { branch: Branch; brand?: BrandRef | null; zones: Zone[]; categories: Category[]; promotions: Promotion[]; dine_promotions?: Promotion[]; item_limits?: ItemLimit[]; dine_item_limits?: ItemLimit[]; item_gifts?: ItemGift[]; dine_item_gifts?: ItemGift[]; slots: string[]
  // the page's picture and cover: a brand's own, else the store's
  logo: string; cover: string
  // the template the page is drawn with (the delivery channel's, ?channel= another's)
  theme: StoreTheme
  // drawn with the owner's preview link's look (?preview=): on, or expired (the published look)
  preview?: 'on' | 'expired'
  sales: number; rating: ReviewSummary; media?: PromoMedia[]
  // some of the menu is shown machine translated
  machine_translated?: boolean
  // the store's notes for the whole order (整单备注) and where each is offered
  order_notes?: OrderNote[]
  // opened with the owner's link to try ordering while the store gets ready
  try_mode?: boolean
  // the address search engines should know the page by (docs/SEO_DESIGN.md §5.2)
  canonical?: string
  // the brand's posts: the "动态" tab shows when there are any (docs/FEED_PLAZA_DESIGN.md §6.1)
  feed?: { count: number; latest?: string | null }
  // the head office brand this is an outlet of (docs/CHAIN_DESIGN.md §8.3)
  chain?: { id: number; slug: string; name: string; name_en: string; outlets?: number; more: number; store?: string } | null }
export interface Crop { x: number; y: number; w: number; h: number }
// A promotional picture, GIF or video at the top of the store page.
export interface PromoMedia { id: number; kind: 'image' | 'gif' | 'video'; url: string; poster_url: string; title: string; title_tr?: string
  crop: Crop; trim_start: number; trim_end: number; active: boolean; size: number; created_at: string }
// The store's score under the platform's rules (docs/RATING_DESIGN.md): count
// is every review; average and the parts are of the reviews of the last
// months (recent of them), or the platform's default score while there are
// too few (default). A part with no recent review is 0.
export interface ReviewSummary { count: number; average: number; taste: number; packaging: number; delivery: number
  recent?: number; default?: boolean; months?: number
  // reviews of goods orders: a store that only serves has none, and taste and packaging are hidden
  goods?: number
  // a parcel forwarder's: how fast and how it served (packing is packaging); parcel counts those reviews
  speed?: number; service?: number; parcel?: number }
export interface Review { id: number; display_name: string; rating: number; taste: number; packaging: number; delivery: number | null
  speed?: number | null; service?: number | null
  comment: string; created_at: string; items: { name: string; name_en: string }[]
  // a service order's people and their stars (0 = none given)
  staff?: ReviewStaff[]
  // the viewer wrote it (logged in as the order's customer): token is the order's link, which deletes it (docs/STORE_REVIEW_DESIGN.md §4.3)
  mine?: boolean; token?: string
  // the writer's level on the platform as others see it (docs/USER_LEVEL_DESIGN.md §9.4); none shows nothing
  lv?: number }
export interface ReviewStaff { id: number; name: string; photo: string; stars: number }
export interface ReviewPage { summary: ReviewSummary; reviews: Review[]; more: boolean }
export interface OrderReview { can_review: boolean; review: Review | null; service?: boolean; staff?: ReviewStaff[]; parcel?: boolean
  // while it can be reviewed: the days left to, and the name the review will be shown under
  days_left?: number; alias?: string
  // its review was deleted by its writer: it is not reviewed again (docs/STORE_REVIEW_DESIGN.md PJ3)
  removed_at?: string }
export interface StoreReport { id: number; branch_id: number; branch_name: string; reason: string; detail: string; contact: string; created_at: string }
export interface Totals {
  subtotal: number; packaging_fee: number; delivery_fee: number; service_charge: number
  tax_amount: number; tax_inclusive: boolean; tax_rate_bp: number; discount: number; total: number
  promotion_id: number; promotion_name: string; promotion_name_en: string
  // the promotion's part (quotes only); the store's and the platform's parts of discount
  promotion_discount?: number; merchant_discount: number; platform_subsidy: number
  // the discount at checkout (docs/CHECKOUT_DISCOUNT_DESIGN.md §5): adj_percent_bp is the share
  // of the dishes still charged (9000 = 10% off), staff_discount what it took off, round_off
  // what the round-off or the typed amount took off what is paid
  adj_percent_bp?: number; staff_discount?: number; adj_mode?: '' | 'round' | 'set_total'; round_off?: number
  // what the cash was rounded by when it was taken (docs/CASH_CHANGE_DESIGN.md §5.2): off, less than 0 when rounded up
  cash_round?: number
}
export interface PayChannel { id: number; country: string; name: string; names: Record<string, string>; icon_url: string; sort: number; active: boolean; stores?: number; uses?: number }
export interface PayOptions { cash: boolean; card: boolean; channels: PayChannel[]; all: PayChannel[]; off: number[]; reasons: string[] | null; country: string
  // taking cash to the smallest unit (docs/CASH_CHANGE_DESIGN.md §5.2): the store's switch, the country's rule once checked
  cash_rounding?: boolean; cash_unit?: number; cash_mode?: 'down' | 'nearest'; currency?: string
  // change of a delivery kept as the customer's balance (docs/CHANGE_TO_BALANCE_DESIGN.md §4.11): the store's switch,
  // whether the country has it on (stored value on, the cash table checked) and the most one order stores there
  change_credit?: boolean; change_on?: boolean; change_cap?: number }
export interface Adjust { percent_bp: number; mode: '' | 'round' | 'set_total'; amount: number; reason: string }
export interface PayChoice { type: 'cash' | 'card' | 'online'; channel_id: number }
export interface LineOption { option_id?: number; group: string; group_en: string; name: string; name_en: string; price_delta: number; group_tr?: string; name_tr?: string; qty?: number; topping?: boolean
  // what the store adds to a service line itself: the level asked for, the fee for asking for someone
  system?: '' | 'level' | 'chosen' }
// A service line of a service order: who does it, for which guest, in which room, when.
// A tip given on a service order (G8): on top of the bill, apart from the takings.
export interface OrderTip {
  id: number; staff_id: number | null; staff_name: string; amount: number; pay_type: string; pay_method: string; created_at: string
  refunded_at: string | null; refund_note: string
}
export interface ServiceLine {
  staff_id: number | null; staff_name: string; staff_chosen: boolean; level_id: number | null; guest: number; guest_name: string
  // the second person of a service done by two (review 5b80f72 B14-11)
  staff2_id?: number | null; staff2_name?: string
  resource_id: number | null; resource_name: string; room_kind_id: number | null
  starts_at: string | null; wait_from: string | null; wait_to: string | null; ends_at: string | null; tidy_to?: string | null
  status: '' | 'waiting' | 'in_service' | 'done'; started_at: string | null; finished_at: string | null
  booked_unit: number | null; extends_id: number | null; sold_by?: string
  // a session card paid this much of the line (BK6)
  pack_name?: string; pack_value?: number
  // a table's line of blocks (G6): the stretch it was cut from; a service line's shape (timed: a table)
  timed_id?: number; shape?: '' | 'slot' | 'timed' | 'class'
}
// A service order's booking (docs/ORDER_KIND_DESIGN.md §6).
export interface ServiceInfo {
  status: 'pending' | 'booked' | 'arrived' | 'in_service' | 'to_pay' | 'done' | 'cancelled' | 'no_show'
  starts_at: string; ends_at: string; guests: number; checked_in_at: string | null; no_show_at: string | null
  cancel_by: '' | 'customer' | 'store'; cancel_reason: string; change_open: boolean
  // a table charged by the time (G6): booked, timed now, paused (kept), stopped
  table?: '' | 'planned' | 'running' | 'paused' | 'stopped'
  // a home visit: each person's way there, and calls for help not dealt with yet
  trips?: { staff_id: number; staff_name: string; departed_at: string | null; arrived_at: string | null; arrived_m?: number }[]
  help_open?: number
  // a seat of a class (§5.11): it does not move; giving it up from late_from on is a late cancel,
  // which takes a use of the guest's card when late_deduct
  class_id?: number | null; late_from?: string; late_deduct?: boolean
}
export interface OrderItem {
  id: number; item_id: number; name: string; name_en: string; base_name?: string; name_tr?: string; unit_price: number; qty: number; line_total: number
  // of a group order (docs/USER_GROUP_DESIGN.md §11.2): which of its people added the line (1 is the one who ordered)
  who?: number
  // the item's code as the store has it now, shown before the name in the store's order details
  code?: string
  // a line given free with another (买赠): the line that earned it, and what one of it sells for
  gift?: boolean; gift_for?: number | null; gift_value?: number
  options: LineOption[]; note: string; needs_prep: boolean; prep_status: string
  note_tags?: LineNoteTag[]
  station_id: number | null; station_name: string
  batch_seq: number; batch_source: string; served_at: string | null; void_reason?: string
  // dine-in: when the round was sent, its notes, who sent it, and when the kitchen was asked to hurry
  batch_at?: string; round_tags?: string[]; batch_by?: string; rush_at?: string | null
  // cooking progress: when it reached the kitchen, who started it and who made it
  kitchen_at?: string | null; prep_started_at?: string | null; started_by?: string; ready_at?: string | null; ready_by?: string
  basket: number
  // the dish's picture; only on the customer's order page
  image_url?: string
  // goods, a service or a room's fee (service orders)
  line_kind?: 'goods' | 'service' | 'fee'; svc?: ServiceLine
}
export interface Aftersale { id: number; reason: string; detail: string; status: 'open' | 'resolved' | 'declined'; reply: string; created_at: string; handled_at: string | null }
export interface OrderStore { slug: string; name: string; name_en: string; name_tr?: string; phone: string; address: string; logo_url: string }
export interface OrderCard {
  // the platform-wide order number (docs/ORDER_NO_DESIGN.md)
  token: string; order_no: string; public_no: string; store: OrderStore; service_type: 'delivery' | 'pickup'; display_status: string
  // the order is a group order the customer placed for a group of theirs (docs/USER_GROUP_DESIGN.md §11.2): its number, the group's name
  group_order?: number; group_name?: string
  // it waits for a friend to pay, the store does not have it yet (docs/PAY_FOR_ME_DESIGN.md)
  awaiting_payer?: boolean
  created_at: string; timezone: string; total: number; currency: string; item_count: number
  items: { name: string; name_en: string; name_tr?: string; qty: number; image_url: string }[]
  can_review: boolean; reviewed: boolean; aftersale: '' | 'open' | 'resolved' | 'declined'
  // its review: the stars given; the days left to write one; deleted by its writer, so not reviewed again (docs/STORE_REVIEW_DESIGN.md §4.5)
  review_rating?: number; review_days_left?: number; review_removed?: boolean
  // a service order's booking: when, who serves
  kind?: 'goods' | 'service' | 'parcel'; service?: { status: string; starts_at: string; ends_at: string; guests: number; staff: string[] }
  // a parcel order's line, parcels and boxes, and its pickup code once at the point
  parcel?: { line: string; line_en: string; parcels: number; boxes: number; pickup_code?: string }
}
export interface Reorder { slug: string; service_type: 'delivery' | 'pickup'
  lines: { item_id: number; qty: number; option_ids: number[]; note: string; note_tag_ids?: number[]; basket: number }[]; missing: { name: string; name_en: string }[] }
// what the rider's phone checks a ticket with (docs/HANDOFF_CHECK_DESIGN.md §5.1, §5.5): the order number
// without its last 3 digits, a salt and hash of them for a phone without signal, printed. An order that has it is
// locked: the customer's details come once the digits are typed (docs/RIDER_VERIFY_DESIGN.md §3); until then about
// how far it goes, to the half kilometre, and by when it was promised
export interface RiderCheck { no_head: string; print: string; printed: boolean; distance_m?: number; promise?: string }
// a customer's deliveries that failed through their fault in the last 30 days (docs/DELIVERY_FAIL_DESIGN.md §4.6)
export interface FailRecord {
  n: number
  // closed ones: why (fail_<code> or the staff's words) and what the store kept (SB3)
  orders?: { public_no: string; created_at: string; code: string; reason: string; closed: boolean; close_reason?: string; kept?: number; currency: string }[]
}
export interface DeliveryTask {
  id: number; rider_id: number; rider_name: string; rider_phone: string; assignment_version: number
  status: string; fail_reason: string; assigned_at: string; seen_at: string | null; proof_at: string | null
  picked_up_at?: string | null; arrived_at?: string | null
  // when this rider typed the right digits of the ticket (docs/HANDOFF_CHECK_DESIGN.md §5.2)
  checked_at?: string | null
  // the change the store gave this rider for it (docs/RIDER_FINISH_DESIGN.md §4.1, PS8): 0 when none
  change?: number
  // the wait at the door of a customer the rider cannot reach (docs/DELIVERY_FAIL_DESIGN.md §4.1): when it
  // started and how long, how long the store has its riders wait, the calls and texts meanwhile
  wait_started_at?: string | null; wait_minutes?: number; wait_for?: number; calls?: number; texts?: number
  // why it failed (unreachable, refused, address, vehicle, other) with fail_reason the words, when, by whom;
  // the door photo still on the rider's phone; when the store is reminded (§4.3)
  fail_code?: string; failed_at?: string | null; failed_by?: string; photo_later?: boolean; remind_at?: string | null
}
// an outside courier that came back with the order (docs/DELIVERY_FAIL_DESIGN.md §4.5): the platform and who came,
// why (unreachable, refused, address, other) with the words, when and who of the staff said so, its fee (reference
// only, PS5), when the store is reminded
export interface CourierFail {
  service?: string; rider?: string; code: string; reason?: string; failed_at: string | null; failed_by?: string; fee?: number
  remind_at?: string | null
}
// an order found by its order number or the tail of it (docs/ORDER_NO_DESIGN.md §4.6)
export interface OrderHit {
  id: number; order_no: string; public_no: string; kind: string; order_type: string; service_type: string
  display_status: string; total: number; currency: string; created_at: string; timezone: string
}
export interface Cash {
  id: number; order_id: number; public_no: string; rider_name: string; amount_due: number; amount_collected: number
  reconcile_status: string; amount_returned: number | null; note: string; created_at: string
  // what the rider did not collect of an order still unpaid; how it was settled
  short?: number; late_cash?: number; waived?: number
  // what the customer handed over, and of the change what went into their balance and what came back in cash
  // (docs/CHANGE_TO_BALANCE_DESIGN.md §4.6); the rider owes amount_collected + change_in (LQ16)
  amount_given?: number; change_in?: number; change_cash?: number; change_to?: string
  // change_chosen: the way the customer chose when they ordered; change_agreed: the door stored more on their yes
  // there; change_disputed_at: they said it is not what they agreed to, change_dispute_done_at (and _note) what the
  // store found; change_fixes: how many times the store corrected it before counting the cash; change_lost: what a
  // correction could not take back from the customer, the rider's to make good (§4.9, §4.10)
  change_chosen?: string; change_agreed?: boolean; change_lost?: number; change_fixes?: number
  change_disputed_at?: string; change_dispute_done_at?: string; change_dispute_note?: string
}
// What a correction of the change comes to (app.ChangeFix): the collection after it, what moves in the customer's
// balance (moved: + added, − taken back), what cannot be taken back (lost), and their stored cash after it.
export interface ChangeFix { cash: Cash; given: number; back: number; store: number; moved: number; lost: number; balance: number }
// A rider's change stored on a customer's yes at the door, over a period (app.ChangeRider)
export interface ChangeRider {
  rider_id: number; rider: string; branch_id: number; store: string; currency: string
  orders: number; stored: number; agreed: number; disputed: number; fixed: number
}
export interface Order {
  // order_no: the platform-wide order number, 20 digits (docs/ORDER_NO_DESIGN.md); public_no: the store's own
  id: number; branch_id: number; order_no: string; public_no: string
  // the store's number of the day, #23 (docs/ORDER_SEQ_DESIGN.md): seq.ts writes it
  day_seq?: number; seq_day?: string; seq_today?: boolean
  service_type: 'delivery' | 'pickup' | 'dine_in' | 'visit' | 'home'
  // goods or a service order, and the booking of a service order
  kind?: 'goods' | 'service' | 'parcel'; service?: ServiceInfo
  // a parcel order's shipment (docs/PARCEL_DESIGN.md §4.7)
  parcel?: ParcelInfo
  // dine_in, staff, platform, mall or web; who opened a table: staff or self
  order_type?: string; dine_source?: string
  // the work shift it was placed in (docs/SHIFT_DESIGN.md §5); a day without a name is outside the shifts
  shift_day?: string; shift_id?: number; shift_name?: string; shift_color?: string
  // the brand it was placed under (docs/MULTI_BRAND_DESIGN.md §6)
  brand_id?: number; brand_name?: string; brand_color?: string
  customer_name: string; customer_phone: string; customer_phone_raw?: string; contact_pin?: string; zone_name: string; zone_color?: string; address_line: string; address_unit: string
  // the leading part of address_line that names the place (a tower, a mall), and Google's id of it
  place_name?: string; place_id?: string
  // from the saved address: who to call (may differ from the account that ordered), other ways to reach them, a photo of the door
  contact_phone: string; contact_title: '' | 'mr' | 'ms'; contact_wechat: string; contact_telegram: string; contact_line: string; contact_whatsapp: string; address_photo: boolean
  address_note: string; note: string; currency: string; totals: Totals; payment_method: string
  // tags of the store's notes for the whole order picked (整单备注), never money
  note_tags?: LineNoteTag[]
  acceptance_status: string; packing_status: string; fulfillment_status: string; payment_status: string
  // a friend pays it (docs/PAY_FOR_ME_DESIGN.md): waiting for one, not to be accepted yet; how far it is (the store's views)
  awaiting_payer?: boolean; pay_ask?: import('./payAsk').DeskPayAsk
  // and as the one who placed it sees it, on their page of the order (pay_asks_page.go)
  friend_pay?: import('./payFor').FriendPay
  display_status: string; close_reason: string; bags: number | null; version: number; manifest_version: number
  // a failed delivery (docs/DELIVERY_FAIL_DESIGN.md §4.2–§4.6): whose fault the store takes it to be, when the
  // customer asked for it again, the customer's failed deliveries of the last 30 days (the store's views)
  fail_fault?: '' | 'customer' | 'store'; redeliver_asked_at?: string | null; fail_record?: FailRecord
  // what the store kept of what was paid when it closed a failed delivery (SB3)
  fail_kept?: number
  // the outside courier that brought a failed delivery back (docs/DELIVERY_FAIL_DESIGN.md §4.5): set while it is a
  // failed delivery the courier's; the customer gets only why and when
  courier_fail?: CourierFail
  // the outside courier booked for it or on the way with it (docs/COURIER_PICKUP_DESIGN.md §5.2); the staff's only
  courier?: CourierJob
  // a change of rider on the way (docs/RIDER_SWAP_DESIGN.md): the latest one, and the breakdown of the rider who
  // carries it now (not for the customer)
  swap?: SwapLine
  trouble?: TroubleBrief
  dest_lat: number | null; dest_lng: number | null; zone_distance_m: number | null
  accept_deadline: string; scheduled_for: string | null; release_at: string | null; timezone: string; created_at: string; items: OrderItem[]; delivery: DeliveryTask | null; cash: Cash | null
  // a group order of a group customers made (docs/USER_GROUP_DESIGN.md §11.2): its number, and how many people have goods on it
  group_cart_id?: number; group_people?: number
  // a store's 拼单 (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ21–SJ24): its number in it (the 取餐号), the run, and, paid
  // first, what is left to transfer and how (customer page only)
  group_run_id?: number; run_no?: number; run?: import('./runs').RunBrief; run_pay?: import('./runs').RunPay
  // how the run is brought: one sent to one place goes out as one (SJ27)
  run_mode?: 'drop' | 'pickup' | 'own'
  // to the rider carrying it: the place, the shelf a paid bag nobody came for is left at, the minutes to wait first (SJ29, SJ30)
  run_trip?: { place: string; shelf?: string; wait: number }
  session_id: number | null; table_name: string; table_id?: number; amount_received: number | null; payment_note: string
  // what the customer said they will pay the rider with (docs/CASH_CHANGE_DESIGN.md §5.3)
  cash_tender?: number
  // how they want the change of that note: back in cash, into their balance at the store, or the notes back and the
  // rest stored; tender_change what that comes to and what was done at the door; change_open, on the customer's own
  // page: they may still choose another way, under this rule (docs/CHANGE_TO_BALANCE_DESIGN.md §4.2, §4.3)
  change_to?: ChangeTo; tender_change?: TenderChange | null; change_open?: ChangeRule | null
  // for the order's rider, while it is still to be paid for at the door: the rule for change stored on the
  // customer's yes there, when they chose less or nothing and it can be done (§4.4)
  door_rule?: ChangeRule | null
  // what is left to take in cash once rounded to the country's smallest unit, when not due; by how much (docs/CASH_CHANGE_DESIGN.md §5.2)
  cash_due?: number; cash_off?: number
  pay_method?: string; table_tags?: string[]
  // how it was paid and who gave the discount at checkout (staff only)
  pay_type?: '' | 'cash' | 'card' | 'online' | 'platform' | 'credit'; pay_channel_id?: number; adj_reason?: string; adj_by?: string; adj_approved_by?: string; adj_at?: string | null
  pay_check?: '' | 'ok' | 'problem'; pay_check_note?: string
  aftersale: Aftersale | null; store?: OrderStore; completed_at?: string | null; accepted_at?: string | null; closed_at?: string | null
  packed_at?: string | null; handed_off_at?: string | null
  // the promotion and each coupon taken off; the coupon this order earned (customer page only)
  discounts?: OrderDiscount[]; gift?: CustomerCoupon | null
  // orders placed by staff for a customer: the store member, where the customer asked, who placed it, a note for staff
  member_no?: number | null; order_source?: string; placed_by?: string; staff_note?: string
  // the order, each add-on and the customer's add-ons waiting for the store (docs/ADD_ON_ORDER_DESIGN.md)
  batches?: OrderBatch[]; addon?: AddonState
  // the discount at checkout can still change: before it leaves, a delivery also on its way
  // (adjust_departed: a reason is needed, only lower, the rider is told; docs/CASH_CHANGE_DESIGN.md §4)
  adjust_open?: boolean; adjust_departed?: boolean
  // staff took it off the store's lists (docs/ORDER_ACTIONS_DESIGN.md §5)
  deleted_at?: string; deleted_by?: string
  // the conversation between the customer and the rider (docs/RIDER_CHAT_DESIGN.md)
  rider_chat?: { open: boolean; unread: number }
  // dishes taken off and money given back by dish (docs/VOID_ITEM_DESIGN.md)
  voids?: OrderVoid[]; refunds?: OrderRefund[]; void_open?: boolean; refund_open?: boolean; refunded?: number
  // paid from the customer's store balance, and what is left to collect (docs/REFUND_BALANCE_DESIGN.md §5)
  credit_paid?: number; due?: number
  // 余额待确认: the delivery desk placed it to be paid from the customer's
  // balance once they read out the code sent before (docs/BALANCE_FIRST_DESIGN.md §4.6); staff pages only
  credit_wanted?: number; credit_verify_id?: number
  // what session cards paid, of it their principal and their discount (BK6), and the tips on top (G8)
  pack_paid?: number; pack_principal_paid?: number; pack_discount_paid?: number; tips?: OrderTip[]
  // paid in advance beyond what it came to, what of it went back and what is still owed (docs/PRICING_CHECK.md P6);
  // open: the order cannot change any more, so the staff can say it went back
  overpaid?: number; overpaid_back?: number; overpaid_owed?: number; overpaid_open?: boolean; overpaid_refunds?: OverpaidRefund[]
  // what the outside courier handed over as it left beyond what the order comes to now, what of it went back to the
  // courier and what is still owed (PS12); open: the courier delivered, so the staff can say it went back; cash and by:
  // what that courier handed over and its platform as typed. Staff pages only.
  courier_over?: number; courier_over_back?: number; courier_over_owed?: number; courier_over_open?: boolean
  courier_over_refunds?: OverpaidRefund[] | null; courier_over_cash?: number; courier_over_by?: string
  // an order from a delivery platform (docs/ORDER_TYPES_DESIGN.md §7, §9): staff pages only
  platform?: PlatformInfo
  // its details changed after it was placed (docs/ORDER_EDIT_DESIGN.md §5.3): when last, that change (not on the customer's
  // page), and the address before its latest change of address (every page that shows the address)
  details_changed_at?: string | null; changed?: OrderChanged; old_address?: OldAddress
  // 出发前核对订单号 (docs/HANDOFF_CHECK_DESIGN.md): when a ticket was last printed (Q12); on the rider's
  // phone, while the order waits at the counter, what the ticket is checked with (§5.1, §5.5)
  ticket_printed_at?: string | null; check?: RiderCheck
  // the note before and after its latest change: the kitchen's 备注已改
  // the kitchen's screen: sent back there or to be packed again, and which dishes were made once already
  sent_back?: { to: 'kitchen' | 'pack'; at: string; by: string; dishes?: number[] }
  note_change?: { from: string; to: string; at: string }
  // the customer's own changes (docs/ORDER_EDIT_DESIGN.md §7, at most 2) and their latest request
  customer_edits?: number; change_request?: ChangeRequest
}
// a field of an order's details, before and after; masked: an API key without the customer's contacts
export interface FieldChange { field: string; from: string; to: string; masked?: boolean }
// The latest change of an order's details: how many there were, which fields, before and after (the kitchen gets the
// note's only, a rider no more once the delivery is over), the rider who had the order then and when they saw it.
export interface OrderChanged {
  id: number; at: string; count: number; fields: string[]; diff?: FieldChange[]; rider_id?: number; rider_seen_at: string | null
  // the delivery fee and the amount to pay before and after, when the change moved them (GZ6)
  money?: { fee_from: number; fee_to: number; fee_typed: boolean; total_from: number; total_to: number }
  // a discount after the rider set off: left to take at the door and to pay, before and after, and why
  amount?: ChangeAmount
  // how many of all the changes touched each card of the order's details (docs/ORDER_EDIT_POPUP_DESIGN.md Q5)
  parts?: { place: number; contact: number; order: number }
}
export interface ChangeAmount { collect_from: number; collect_to: number; total_from: number; total_to: number; why: string }
// the order priced with a discount at checkout and what it does to what is left to take (docs/CASH_CHANGE_DESIGN.md §4.3)
export interface AdjustDoor {
  departed: boolean; set_off_at?: string; rider?: string; total_from: number
  collect_from: number; collect_to: number; credit_back: number; overpaid_from: number; overpaid_to: number
  // what the outside courier handed over beyond the amount, to give back to it once it delivered (PS12)
  courier_over_from?: number; courier_over_to?: number
  // what the rider holds of the store's cash (LQ10): taken and not handed in, and the change out (rider_float, PS8)
  rider_cash: number; rider_float: number
}
export type AdjustPreview = Totals & { door?: AdjustDoor }
// rider_id: a rider had the order when its address changed, so it is marked out until they say they saw it
export interface OldAddress { line: string; unit: string; at: string; rider_id?: number; rider_seen_at: string | null }
// what of an order's details staff can change now; each field "" or why not (docs/ORDER_EDIT_DESIGN.md §4)
export interface OrderEdit {
  why?: string; fields: Record<string, string>; map_zone: boolean; zone_id: number | null; zone_name: string
  // the order's delivery fee; fee_typed: the rider set off, a new address takes a fee staff type (GZ9)
  delivery_fee: number; fee_typed: boolean; zones: Zone[]
  contact_fields: string[]; slots: string[]; reasons: string[]
  // a parcel's pickup point now, and the store's points it can move to (GZ11)
  point_id?: number | null; points?: ParcelPoint[]
}
// What a new address does to the money (docs/ORDER_EDIT_DESIGN.md §6), worked out by the server:
// the area, the fee and what discounts take off it, the amount to pay, the area's minimum (short:
// what the goods miss), what the rider collects, what goes back to the store balance, what was paid too much.
export interface EditMoney {
  zone_from: string; zone_to: string; fee_from: number; fee_to: number; fee_typed: boolean; fee_off_from: number; fee_off_to: number
  total_from: number; total_to: number; min_order: number; short: number; collect_from: number; collect_to: number
  credit_back: number; overpaid_from: number; overpaid_to: number; currency: string
  // what the outside courier handed over beyond the amount, to give back to it once it delivered (PS12)
  courier_over_from?: number; courier_over_to?: number
}
export interface EditQuote { changes: FieldChange[]; money?: EditMoney }
// The customer's request to change their order once the store has it (§7): what it asks, the area
// (store only) and the money as quoted, and how it ended.
export interface ChangeRequest {
  id: number; status: 'pending' | 'accepted' | 'rejected' | 'expired' | 'withdrawn'; fields: FieldChange[]
  zone_from?: string; zone_to?: string; money?: { fee_from: number; fee_to: number; total_from: number; total_to: number }
  reject_reason?: '' | 'far' | 'on_way' | 'other'; reject_note?: string; end_reason?: '' | 'timeout' | 'picked_up' | 'closed'
  expires_at: string; at: string; decided_at: string | null; decided_by?: string
}
// What the customer can change of their order now (§7): direct before the store accepts it,
// request after; why when nothing can; left of their 2 own changes.
export interface CustomerEdit {
  mode: '' | 'direct' | 'request'; why?: string; fields: Record<string, string>; left: number; confirm_minutes: number
  contact_fields: string[]; slots: string[]; address_id: number | null
  point_id?: number | null; points?: ParcelPoint[]
  // the store's country: a number typed without its code is one of there
  country?: string
}
// one line of an order's change log (§5.4): a change of its details, or a step from the audit log
export interface OrderLogEntry {
  at: string; action: string; by_type: string; by: string; role?: string; rider?: string; detail?: Record<string, unknown>
  change?: {
    id: number; by_type: string; reason: string; reason_note: string; fields: FieldChange[]; rider: string; rider_seen_at: string | null; told_customer: boolean
    // the area and the money before and after, when the address moved them
    zone_from?: string; zone_to?: string; money?: { fee_from: number; fee_to: number; fee_typed: boolean; total_from: number; total_to: number }
    amount?: ChangeAmount
  }
}
// What the store pays the platform for an order: the commission (worked out, or typed with a reason) and other charges.
export interface PlatformFee { id: number; kind: 'commission' | 'other'; rate_bp: number; base_kind: string; base: number; amount: number; manual: boolean; reason: string }
// receivable = what the platform owes the store (the total and the platform's own discount, less what it took back);
// payout = receivable less commission and other charges
export interface PlatformCredit { ref: string; amount: number; reason: string; at: string }
export interface PlatformInfo {
  platform_id: number; name: string; names: Record<string, string>; prefix: string; color: string; logo_url: string
  order_no: string; pickup: 'rider' | 'customer' | 'store'; markup_bp: number; fees: PlatformFee[]
  receivable: number; commission: number; other_fees: number; deducted: number; payout: number
  // what the platform added to what it owes the store since (平台补款, already in receivable), and each one
  credited: number; credits?: PlatformCredit[]
  // pushed by a platform through the open API (docs/OPEN_API_DESIGN.md §5.4, mockup 06)
  push?: PlatformPush
}
// What a platform said when it pushed the order, and what we make of it: the amount check
// (KF3), the lines on 未对应商品, the platform's rider and why it called the order off.
export interface PlatformChangedLine { name: string; qty: number; unit_price: number; from?: number; made?: boolean }
export interface PlatformRevision {
  revision: number; reason: string; added: PlatformChangedLine[]; removed: PlatformChangedLine[]; repriced: PlatformChangedLine[]
  total_from: number; total_to: number; fee_from: number; fee_to: number; at: string
}
export interface PlatformPush {
  partner_id: number; partner_name: string; amount_check: 'ok' | 'mismatch'; platform_paid: number; our_total: number; difference: number
  unmatched_lines: number; commission_given: boolean; rider_status: string; rider_name: string; rider_at: string | null; cancel_reason: string
  // staff typed the order in before it was pushed: the push hangs on it
  typed_first: boolean
  // of an order the store delivers itself: when the platform promised it, when who received it was hidden
  deliver_by?: string | null; contact_masked_at?: string | null
  // the platform's rider in full (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §8): its own number of them, their number and
  // plate, when they are due; the rider before; when the rider changed with the bag packed and when the desk saw it
  rider_ref?: string; rider_phone?: string; rider_plate?: string; rider_eta?: string | null
  rider_was?: { ref: string; name: string; plate: string } | null
  rider_swapped_at?: string | null; rider_swap_seen_at?: string | null
  rider_log?: { status: string; rider_ref?: string; rider_name?: string; eta?: string | null; swapped?: boolean; on_the_way?: boolean; at: string }[]
  // the version the order stands at (1: as pushed), the one the desk has seen, and what each change of the platform's did
  revision?: number; revision_seen?: number
  revisions?: PlatformRevision[]
  unmatched: { order_item_ids: number[]; ref: string; name: string }[]
}
export interface PlatformQuote {
  currency: string; lines: QuoteLine[]; totals: Totals; receivable: number
  commission_rate_bp: number; commission_base: 'after_merchant' | 'original'; commission: number; commission_auto: number; payout: number
  duplicate?: { order_id: number; public_no: string; created_at: string }
}
// One void; who did it and how far the dish had got are only on the store's pages.
export interface OrderVoid {
  id: number; item_id: number; batch_seq: number; name: string; qty: number; amount: number; reason: string; reason_kind: 'store' | 'customer'
  was_status: string; wasted: boolean; station_id: number | null; total_before: number; total_after: number
  by?: string; approved_by?: string; needs_ack: boolean; ack_at: string | null; ack_by?: string; at: string
}
// Money paid in advance given back by the staff, the way the customer paid (docs/PRICING_CHECK.md P6).
export interface OverpaidRefund { id: number; amount: number; pay_type: string; method: string; note: string; by?: string; at: string }
// An order on the cash page that still owes its customer money paid in advance, or (to "courier", PS12) its outside
// courier what it handed over too much: received is then the courier's cash, total what of it the order needs, courier
// its platform as typed.
export interface OverpaidOrder {
  order_id: number; public_no: string; service_type: string; pay_type: string; method: string
  received: number; total: number; overpaid: number; back: number; owed: number; open: boolean; cancelled: boolean; paid_at: string
  to?: 'customer' | 'courier'; courier?: string; payer?: string
}
export interface RefundLine { item_id: number; name: string; qty: number; amount: number }
export interface OrderRefund { id: number; lines: RefundLine[]; amount: number; method: string; reason: string; reason_kind: string; by?: string; approved_by?: string; at: string
  // how much went into the customer's store balance
  to_credit?: number; pay_type?: string
  // what went back to session cards as uses (BK6)
  pack_part?: number }
export interface VoidQuote {
  name: string; qty: number; max_qty: number; amount: number; was_status: string; started_at: string | null; wasted: boolean
  needs_approval: boolean; before: Totals; after: Totals; less: number; promo_before: string; promo_after: string; promo_down: boolean
  rider: string; packed: boolean; version: number
}
export interface RefundQuote { lines: RefundLine[]; dishes: number; suggested: number; left: number; received?: number
  // the order's split (docs/REFUND_BALANCE_DESIGN.md §6): paid from the store balance, whether the customer is known,
  // and how the suggested (or given) amount splits between the money paid and the balance
  credit_paid?: number; can_credit?: boolean; cash_part?: number; credit_part?: number; stored_part?: number; refund_id?: number
  // what session cards paid for the lines: it goes back to the cards as uses (BK6)
  pack_part?: number
  // what the refund takes back, out of the merchant's balance, of what the platform's coupons paid for the order (BT1)
  subsidy_back?: number }
export interface QuoteLine { item_id: number; name: string; name_en: string; name_tr?: string; unit_price: number; qty: number; line_total: number
  options: LineOption[]; note: string; note_tags?: LineNoteTag[]; needs_prep?: boolean; basket?: number
  // a line given free with another (买赠); gift_value is what one of it sells for
  gift?: boolean; gift_value?: number }
export interface OrderBatch {
  seq: number; source: string; status: 'pending' | 'accepted' | 'rejected' | 'expired' | 'cancelled'; at: string; by?: string
  round_tags: string[]; total_before: number | null; total_after: number | null; reject_reason?: string; expires_at: string | null
  lines?: QuoteLine[]
}
export interface AddonState { open: boolean; why?: '' | 'handed_off' | 'closed' | 'dine_in'; repack: boolean; customer_left: number; pending: boolean; confirm_minutes: number }
export interface AddonQuote { currency: string; lines: QuoteLine[]; subtotal: number; before: Totals; after: Totals; extra: number; promo_up: boolean; state: AddonState
  // the signed-in customer who placed the order: their store balance (bonus of it), what of extra it would pay (docs/BALANCE_FIRST_DESIGN.md §4.3)
  store_credit?: number; store_credit_bonus?: number; credit?: number; credit_chain?: ChainWallet }
// a customer of one store, kept by the store (orders placed for a customer)
export interface StoreMember {
  id: number; brand_id?: number; no: number; status: 'temp' | 'active'; phone: string; name: string; source: string; contact: string
  address_line: string; address_unit: string; address_note: string; lat: number | null; lng: number | null; note: string
  place_name?: string; place_id?: string
  // who put the pin where it is (docs/MANUAL_ADDRESS_DESIGN.md 14.1)
  pin_source?: string
  // looked up alone: the level on the platform of the account with this number (docs/USER_LEVEL_DESIGN.md §10); none shows nothing
  lv?: number
  expires_at: string | null; created_at: string
  stats?: { week: number; month: number; quarter: number; orders: number; spent: number; last_at: string | null; favorites: string[]
    // the deliveries that failed through the customer's fault, 30 days (docs/DELIVERY_FAIL_DESIGN.md §4.6)
    failed?: FailRecord }
}
export interface AddressHint { line: string; unit: string; note: string; lat: number | null; lng: number | null; place_name?: string; place_id?: string; mine: boolean; kind?: 'mine' | 'book' | 'store'; zone_name: string; zone_color?: string; fee: number | null
  book_id?: number; popular?: boolean; distance_m?: number
  // a pasted message's places (docs/ADDRESS_PASTE_DESIGN.md): the most likely one, and the customer's own saved address it is
  best?: boolean; address_id?: number
  // staff only (docs/MANUAL_ADDRESS_DESIGN.md §12): metres from the store, orders that went there, who put the pin there
  store_m?: number; uses?: number; pin?: string
  // where a rider last handed this number's order over, when that was off the pin (§11.2)
  drop_lat?: number; drop_lng?: number; drop_m?: number }
export interface TableDevice { id: number; name: string; paired: boolean; paired_at: string | null }
export interface TableSummary { id: number; order_id: number; public_no: string; day_seq?: number; guests: number; opened_at: string; total: number; item_count: number; unserved: number
  unserved_qty: number; rounds: number; tags: string[] }
export interface DiningTable { id: number; name: string; qr_token: string; active: boolean; sort: number; area: string; seats: number; session: TableSummary | null; devices: TableDevice[] }
export interface Bill { session_id: number; table_id: number; table_name: string; status: 'open' | 'closed'; guests: number; opened_at: string; closed_at: string | null; order: Order
  tags: string[]; moved_from: string; area: string; seats: number }
// The dine-in desk's tap-to-choose lists (docs/DINE_IN_ORDER_DESIGN.md); null lists mean the built-in ones.
export interface DinePresets { table_tags: string[] | null; round_tags: string[] | null; void_reasons: string[] | null; pay_methods: string[] | null
  long_minutes: number; stay_after_send: boolean; show_photos: boolean | null }
// 常写的: what staff wrote by hand most on each item, by item id (GET …/dine-desk)
export type UsualNotes = Record<number, { text: string; n: number }[]>
export interface TableAccess { slug: string; store_name: string; table_name: string; mode: 'qr' | 'ipad' }
// the store balance of the guest signed in on a phone at a table (docs/BALANCE_FIRST_DESIGN.md §4.4): what they hold
// (bonus of it), what the bill paid from a balance, whether it was theirs (other: whose, masked), what is still to pay
export interface TableCredit { signed_in: boolean; balance: number; bonus: number; chain?: ChainWallet; paid: number; mine: boolean; other?: string; due: number }
export interface BatchLine { item_id: number; qty: number; option_ids: number[]; note: string; note_tag_ids?: number[] }
export interface Quote { id: string; currency: string; service_type: string; zone_name: string; zone_color?: string; zone_distance_m: number | null; scheduled_for: string | null; totals: Totals; expires_at: string
  delivery_discount?: number
  // of a group order (docs/USER_GROUP_DESIGN.md §11.2, §12): what each of its people would owe the one ordering, were it
  // placed as quoted, and on each line (who) which of them added it, 1 the one ordering (goods: their lines after the discounts on them; share: their part of what is on nobody's lines)
  group?: { whole: number; treat?: boolean; people: { name: string; starter?: boolean; goods: number; share: number; due: number; spent?: number }[] }
  // on staff quotes (app.DeskMoney): what the customer's balance pays as the order is placed (credit_pays) or once
  // their code comes (credit_wanted), what is left to collect and that in cash (rounded, what a rider takes), the
  // delivery fee less the promotion's part of it, and the rest of the discount. The desk shows these as they are.
  desk?: { credit_pays: number; credit_wanted: number; collect: number; cash_collect: number; fee_due: number; other_discount: number }
  // the logged-in customer's balance at this store, and how much of it would pay this order
  store_credit?: number; credit?: number
  // a friend may be asked to pay it: till when one placed now would wait, or why there is no time (docs/PAY_FOR_ME_DESIGN.md §4.1)
  friend_pay?: { until?: string; why?: string }
  // the part of store_credit that is stored-value bonus; the rest is cash (docs/BALANCE_FIRST_DESIGN.md §4.1)
  store_credit_bonus?: number
  // the balance is a chain's shared wallet, good at all its stores (docs/CHAIN_DESIGN.md §9.2)
  credit_chain?: ChainWallet
  // on a delivery quote: whether the change of a note may go into the customer's balance here, and how much
  change?: ChangeRule | null
  coupons: AppliedCoupon[]; coupon_choices: CouponChoice[]
  dish_discounts?: { promotion_id: number; name: string; name_en: string; kind: string; amount: number }[]
  lines: { item_id: number; name: string; name_en: string; unit_price: number; qty: number; line_total: number; options: LineOption[]; note: string; note_tags?: LineNoteTag[]; basket?: number; gift?: boolean; gift_value?: number; who?: number }[] }
export interface ImportSpecGroup { name: string; min_select: number; max_select: number; options: { name: string; price_delta: number }[] }
export interface ImportRow {
  line: number; category: string; name: string; name_en: string; description: string; price: number; station: string
  published: boolean | null; dine_in: boolean | null; delivery: boolean | null; pickup: boolean | null
  image_url: string; image_set: boolean; photos: string[]; photos_set: boolean; details: string; details_set: boolean
  specs: ImportSpecGroup[]; specs_set: boolean; new_category?: boolean
  templates?: string[]; templates_set?: boolean
  // the head office's sheet (docs/CHAIN_DESIGN.md §7.1): blank keeps, on a new good the default
  code?: string; scope?: string[]; scope_all?: boolean; scope_set?: boolean
  price_rule?: '' | 'locked' | 'range' | 'free'; range_bp?: number; must_sell?: boolean | null; no_plan?: boolean | null
  action: string; old_price?: number; errors: string[]
}
export interface MenuImport {
  id: number; filename: string; status: 'pending' | 'parsed' | 'failed' | 'applied'; error: string
  total_rows: number; valid_rows: number; error_rows: number; created_count: number; updated_count: number
  created_at: string; rows: ImportRow[]
}
// A post is one job in a branch: a kitchen station, the packing counter, or rider.
export interface Post { kind: 'station' | 'packing' | 'rider' | 'warehouse' | 'pickup_point' | 'custom'; station_id: number | null; station_name?: string; station_name_en?: string; station_active?: boolean
  // an other post the store named (docs/CHECKLIST_DESIGN.md §5.3, Q6): no tasks of its own, only checklists
  custom_post_id?: number; custom_name?: string
  // a parcel store's post kept to one warehouse or pickup point, and someone from a partner (sees marks, not customers)
  warehouse_id?: number; warehouse_name?: string; point_id?: number; point_name?: string; partner?: boolean }
// role is back-office access (owner, manager, cashier, staff); posts say what the person works on.
export interface BranchRole { branch_id: number; branch_name: string; slug: string; currency: string
  // where the store is (ISO, "PH"): a number its staff type without the code is of this country
  country?: string
  role: string; posts: Post[]; perms?: string[]; platforms?: boolean; brand_ids?: number[] | null; brands?: BrandRef[]
  // the store's merchant; via: the role comes from its head office (docs/CHAIN_DESIGN.md §5)
  merchant_id?: number; via?: '' | 'boss' | 'admin' | 'area'
  // preparing: the store is getting ready, not open yet (docs/MERCHANT_SIGNUP_DESIGN.md §6)
  preparing?: boolean
  // hire_only: a business that only hires, with a slim back office (docs/OPEN_HIRING_DESIGN.md §4.3)
  hire_only?: boolean
  // homes_only: a real estate agent, who only lists homes (docs/HOMES_DESIGN.md FY55)
  homes_only?: boolean
  // goods, services: what the store sells (docs/ORDER_KIND_DESIGN.md §8.1); the back office shows those pages
  goods?: boolean; services?: boolean; tables?: boolean; home?: boolean; visit?: boolean
  // the store sells classes: the timetable (§5.11)
  classes?: boolean
  // parcel: the store sends parcels (docs/PARCEL_DESIGN.md §5.8)
  parcel?: boolean
  // stock_daily: the workbench shows 库存 (docs/INVENTORY_DESIGN.md §15); stock_acts: what may be done there
  // (docs/INVENTORY_FORM_DESIGN.md §12, Q15); paying cash suppliers from the drawer up to so much
  stock_daily?: boolean; stock_acts?: string[]; stock_pay_limit?: number
  // fee_lock: the store's merchant can only look for what it owes the platform (docs/PLATFORM_FEE_DESIGN.md §4.9)
  fee_lock?: import('./feeBar').FeeLock
  // the store's 进阶功能 (docs/MERCHANT_FEATURES_DESIGN.md §14, features.ts): off, the ones it has that are off;
  // none, the ones this kind of store does not have; fresh, turned on in the last 7 days; none at all for one
  // that only hires or lists homes (GJ20)
  features?: { off: string[]; none: string[]; fresh: string[]; kept?: string[]; on: number; total: number
    // today's suggestion to tell the owner once on its page, or none worked out yet (§8.1, GJ9)
    tip?: FeatureTip | null; tip_due?: boolean } }
// FeatureTip is the system's one suggestion of the day (docs/MERCHANT_FEATURES_DESIGN.md §8.1)
// (why: which reason, gjt.w.<why>; nums: its numbers)
export interface FeatureTip { feature: string; why: string; nums: number[]; page: string; page_seen?: boolean }
// A brand of a store (docs/MULTI_BRAND_DESIGN.md).
export interface BrandRef { id: number; name: string; code: string; color: string; is_main: boolean; dine_in: boolean; delivery: boolean; active: boolean }
export interface Brand { id: number; branch_id: number; name: string; name_en: string; code: string; store_no: number; slug: string; dine_in: boolean; delivery: boolean; is_main: boolean; color: string; open_time: string; close_time: string; paused: boolean; mall_visible: boolean; status: 'active' | 'disabled'; sort: number; own_menu?: boolean; logo_url?: string; cover_url?: string; intro?: string; today?: { orders: number; total: number }
  // an outlet of the head office's brand (docs/CHAIN_DESIGN.md §8.1): its name, code, colour and pictures are the head office's
  chain_brand_id?: number | null }
export interface StaffMember { id: number; username: string; display_name: string; phone: string; role: string; active: boolean; posts: Post[]; open_tasks: number; active_deliveries: number; on_duty: boolean; brand_ids?: number[] | null
  // the day they started, for annual leave (docs/STAFF_REQUEST_DESIGN.md §6.3); "" not given
  hired_on?: string
  // what a workbench person is ticked to do with the stock (docs/INVENTORY_FORM_DESIGN.md §12, Q15)
  stock_acts?: string[]
  // and may pay a cash supplier from the drawer, up to so much a time (cents; docs/INVENTORY_FORM_DESIGN.md §6)
  stock_pay_limit?: number | null
  // the role comes from the head office (docs/CHAIN_DESIGN.md §11): changed there
  via?: '' | 'boss' | 'admin' | 'area' }
// A rider as the dispatch desk lines them up (docs/DISPATCH_DESIGN.md §7.2): in (at the store, free), away (far from
// the store), out (on a trip), lost (no position for a while), off (off duty); since: at the store since; left_at and
// back_at: on a trip; carrying: on the trip, not dropped yet; waiting: given and not collected; next: first in turn.
// elsewhere: on a trip for another store they ride for, named in elsewhere (docs/ORDERS_RIDER_BAR_DESIGN.md Q9).
export interface QueuedRider extends RiderInfo {
  state: 'in' | 'away' | 'out' | 'elsewhere' | 'lost' | 'off' | 'trouble'; since: string | null; left_at: string | null; back_at: string | null
  elsewhere?: string
  // a breakdown not cleared yet: out of the queue till fixed or back (docs/RIDER_SWAP_DESIGN.md §4.5)
  trouble?: TroubleBrief
  carrying: number; waiting: number; next: boolean
  queue_adjustment?: { from: number; to: number; reason: string }
  // the store's cash the rider holds (LQ10): taken at the door and not handed back yet (cash_taken, PS1) and the
  // change of the orders out (float, LQ8, PS8), of it float_back that of the orders they no longer carry, to hand in
  // now; float_short: the gap of change that came back short, still in their name
  cash_held: number; cash_taken: number; float: number; float_back: number; float_short: number
  // the rider bar on the orders page (docs/ORDERS_RIDER_BAR_DESIGN.md §3, §11), with ?bar=1 only: the lane, the
  // store's orders on their hands, where their trip is, today's shift on the store's rota and a leave on now
  lane?: RiderLane; orders?: RiderBarOrder[]; trip?: '' | 'loading' | 'out' | 'returning'
  shift?: { starts_at: string; ends_at: string; label: string; went_off_at?: string | null } | null
  leave?: { ends_at: string; last_day: string; unit: 'day' | 'half' | 'hour' } | null
}
export type RiderLane = 'out' | 'wait' | 'free' | 'off'
// One of the store's orders on a rider's hands (assigned, picked_up, arrived) or out with an outside courier
// (courier, named in courier); repacking: given, then back in the kitchen for an add-on; promise: when it was
// promised to the customer, as the dispatch desk has it. No money (§12).
export interface RiderBarOrder {
  id: number; public_no: string; day_seq?: number | null; seq_day?: string; seq_today?: boolean; brand_color: string
  zone_name: string; zone_color?: string; address_line: string; customer_name: string
  // courier: out with an outside courier; courier_booked: one written down and not here yet, called at assigned_at
  // (docs/COURIER_PICKUP_DESIGN.md §5.1); courier_rider: the rider as typed
  status: 'assigned' | 'picked_up' | 'arrived' | 'courier' | 'courier_booked'; courier?: string; courier_rider?: string; repacking: boolean
  // theirs, waiting for the ticket's last 3 digits (docs/RIDER_VERIFY_DESIGN.md §6)
  verify?: boolean
  assigned_at: string | null; seen_at: string | null; picked_up_at: string | null; arrived_at: string | null; promise: string | null
}
// GET /merchant/branches/:bid/riders?bar=1: the riders in turn and what the bar needs besides
export interface RiderBarData {
  riders: QueuedRider[]; couriers: RiderBarOrder[]; rota_kept: boolean; delivers: boolean
  // the store's time zone, for the times on the bar
  timezone?: string
  // the store checks each ticket before an order leaves
  handoff_check?: boolean
  // the courier platforms the store typed before, the last first (叫跑腿)
  courier_names?: string[]
}
// The store's cash a rider holds at one store, on their own page (我的零钱 · 手里现金, LQ10): taken and not handed in
// (in pending collections), the change float out, the two (held), and a float's gap still in their name (short).
export interface MyCash {
  branch_id: number; branch: string; currency: string; taken: number; pending: number; float: number; held: number; short: number
}
// The change given to a rider for an order (docs/RIDER_FINISH_DESIGN.md §4.1, PS8): out, back in full, or short (its
// gap in the rider's name until handed in or let go); the order it was given for, by its number and the day's number.
export interface RiderFloat { id: number; rider_id: number; rider_name: string; order_id: number; public_no: string; day_seq?: number | null
  currency: string; amount: number; given_by: string
  given_at: string; status: 'out' | 'returned' | 'short'; returned: number; returned_by: string; returned_at: string | null
  settle: '' | 'paid' | 'waived'; settle_note: string; settled_at: string | null; gap: number
  // carried: out with an order the rider still carries, not to hand in yet
  carried: boolean }
// The dispatch desk (§6, §14): the delivery orders, when each was promised, the riders in turn, the orders handed
// over whose rider is still at the store, the most a trip holds before it warns, and the counts on top.
export interface DispatchBoard {
  orders: Order[]; promise: Record<string, string>; riders: QueuedRider[]; store: [number, number] | null; at_store: number[] | null
  trip_max: number; pending: number; delivered_today: number; now: string; timezone?: string
  // the wait at the door and the reminder of a failed delivery, in minutes (docs/DELIVERY_FAIL_DESIGN.md §6)
  fail_wait?: number; fail_remind?: number
  // the ticket is checked before a delivery leaves (docs/HANDOFF_CHECK_DESIGN.md Q2); orders whose rider typed
  // wrong digits 5 times and waits (§6.2); today's tries that named another order's bag, the last 20 (Q10)
  handoff_check?: boolean
  check_stuck?: number[] | null; stopped?: StoppedTry[] | null; stopped_today?: number
  // to collect at the door under the middle and right columns, added up by the server (PS1)
  due_mid: number; due_right: number
  // outside couriers on the way by order (PS5); packed orders on the same way as another (Q7); how busy (Q14)
  couriers: Record<string, CourierJob> | null; near: Record<string, NearOrder> | null; busy: DispatchBusy
  // the courier platforms the store typed before, the last first (§23)
  courier_names?: string[] | null
  // the change of the orders with cash to take at the door, by order (PS8): given (what the rider was given) or worked
  // out (guess: to a note customers hold, the customer said nothing; the desk may type another, at most max); back:
  // what the rider brings back for it, the cash at the door and the change (PS10)
  change?: Record<string, BoardChange> | null
  // by rider on the road: what they hand in when every order they carry is delivered and paid in cash as due (PS10)
  finish?: Record<string, RiderFinish> | null
  // riders whose vehicle broke down, and after how many minutes an unarranged one chimes again (docs/RIDER_SWAP_DESIGN.md §4.2)
  troubles?: RiderTrouble[] | null; swap_remind?: number
}
// back: before + each order's due and change; before: what they held to hand in before this trip
export interface RiderFinish { back: number; before: number; count: number }
// store: what of the change the customer chose to have put into their balance, not carried (LQ15); it comes back
// with the cash at the door (back = due + change + store)
export interface BoardChange { change: number; given: boolean; guess: boolean; max: number; back: number; store?: number }
// A try at the counter that named the bag of another order (docs/HANDOFF_CHECK_DESIGN.md §6.2): bag is
// whose bag it was, for the order it was typed for (none from the rider's list).
export interface StoppedTry { at: string; by_type: 'rider' | 'staff' | 'key'; by: string; typed: string; bag: HandoffOrder; for?: HandoffOrder }
// An order sent with an outside courier (§20, §23): the platform's name and who came for it as the staff typed
// them; the fee (0 when not typed) is for reference only (PS5). paid_in: the courier handed the store what was to
// collect at the door as it left, cash of it in cash (§26); called off, the courier has it back.
// An outside courier on an order (docs/COURIER_PICKUP_DESIGN.md): booked, written down and coming for the bag (nothing
// paid, the order still at the counter); active, handed the bag (handed_at, PS5). fee_by: who pays the courier's fee
// (§14.1). booked_by: who wrote it down. fee_cash: what the store paid it in cash at the counter as it left (its fee,
// or what it kept of the money for the door, §14.2 PS13); fee_back: what of that came back (§14.3).
export type CourierFeeBy = 'store_cash' | 'store_app' | 'customer'
export interface CourierJob { id: number; order_id: number; service: string; rider: string; track_url: string; fee: number
  fee_by: CourierFeeBy; paid_in: boolean; cash: number; fee_cash?: number; fee_back?: number; fee_more?: number
  currency: string; status: 'booked' | 'active' | 'done' | 'cancelled' | 'failed'; fail_code?: string; note: string; created_at: string
  booked_by: string; handed_at: string | null; ended_at: string | null }
// Another packed order nobody has, on the same way: the same area, or m metres apart (0 = no pin).
export interface NearOrder { with: number; no: string; zone: boolean; m: number }
// How busy the store says it is: 0 quiet … 3 very busy, and the minutes each adds.
export interface DispatchBusy { level: number; minutes: number[]; since: string | null }
// A rider back at the store (§19): the orders confirmed, the cash they hold after; a hand-in done.
// What a rider holds (PS1, LQ10): owed is the cash taken at the door, float the change float, held the two together,
// short the gap of floats come back short.
// float_back: the change of the orders the rider no longer carries, handed in with the takings
export interface RiderCash { owed: number; pending: number; float: number; float_back: number; held: number; short: number }
// skipped: orders whose amounts do not check, not recorded with the rest (MONEY_CHECK)
export interface RiderBackResult extends RiderCash { orders: Order[]; skipped?: { order_id: number; public_no: string; code: string }[] }
export interface HandInResult { owed: number; returned: number; count: number; float: number }
// a rider back at the store done in one sheet (PS11): the hand-in, or by how much what was counted is out
export interface FinishResult extends RiderBackResult { hand_in: HandInResult | null
  diff: { owed: number; returned: number; diff: number; taken: number; float: number } | null }
export interface RiderInfo extends StaffMember { lat: number | null; lng: number | null; accuracy: number | null; battery: number | null; located_at: string | null; contact: '' | 'ok' | 'none' | 'lost'; distance_m: number | null }
export interface Tracking { active: boolean; rider_name?: string; rider_phone?: string; lat: number | null; lng: number | null; located_at: string | null; dest_lat: number | null; dest_lng: number | null; distance_m: number | null }
export interface User { id: number; username: string; display_name: string; is_platform_admin: boolean; roles: BranchRole[]; entry?: Entry; has_approve_pin?: boolean
  // the mobile number the account signs in and resets its password with, when verified (docs/MERCHANT_SIGNUP_DESIGN.md §10.1)
  phone?: string; phone_verified?: boolean
  // two-step sign-in is on (docs/SECURITY_DESIGN.md SEC-6)
  two_step?: boolean
  // works on the news (docs/NEWS_DESIGN.md §6.10)
  news_editor?: { name: string; slug: string; can_review: boolean }
  // head office roles, of merchants with two or more stores (docs/CHAIN_DESIGN.md §5)
  hq?: HQRole[] }
export type HQRoleName = 'boss' | 'admin' | 'area' | 'finance'
export interface HQRole { merchant_id: number; merchant_name: string; role: HQRoleName; perms: string[]; group_ids: number[]; branches: number[]; stores: number; groups: string[]
  // fee_lock: the merchant can only look for what it owes the platform (docs/PLATFORM_FEE_DESIGN.md §4.9)
  fee_lock?: import('./feeBar').FeeLock }
// Where a sign-in leads (docs/STAFF_ACCESS_DESIGN.md §5).
export type Entry = 'office' | 'work' | 'admin'

// ---- coupons (docs/COUPON_DESIGN.md) ----
export type CouponKind = 'store_threshold' | 'store_free' | 'store_delivery' | 'platform_free'
// where a head office coupon works (docs/CHAIN_DESIGN.md §10.2): every store of the chain, or
// the stores of some groups (as when claimed), maybe only the outlets of some head office brands
export interface CouponChain { name: string; all: boolean; groups: string[]; stores: number; brands: string[] }
export interface CustomerCoupon {
  id: number; kind: CouponKind; issuer: 'store' | 'platform' | 'hq'; branch_id: number | null; chain?: CouponChain
  store_slug: string; store_name: string; store_name_en: string; currency: string
  name: string; name_en: string; name_tr?: string; value: number; threshold: number; source: string
  issued_at: string; expires_at: string; status: 'available' | 'used' | 'expired'; used_at: string | null
  country: string; country_code: string; province: string
}
export interface CouponChoice extends CustomerCoupon {
  usable: boolean; reason: '' | 'not_here' | 'below_threshold' | 'delivery_only' | 'no_saving'; short: number; saves: number; selected: boolean
}
export interface AppliedCoupon { id: number; kind: CouponKind; name: string; name_en: string; amount: number; funded_by: 'store' | 'platform'; hq_funded?: boolean }
export interface OrderDiscount { kind: 'promotion' | 'dish_promotion' | 'platform_merchant_promo' | 'platform_promo' | CouponKind; funded_by: 'store' | 'platform'; name: string; name_en: string; amount: number; coupon_id: number | null }
export interface RepurchaseRule {
  enabled: boolean; kind: CouponKind; value: number; threshold: number; valid_days: number; min_order: number
  monthly_cap: number | null; currency: string
  stats: { issued: number; used: number; open: number; expired: number; cost: number; sales: number }
}
export interface CouponBatch {
  id: number; issuer: 'store' | 'platform' | 'hq'; branch_id: number | null; kind: CouponKind
  // level_up, level_month: the level coupons' two batches of a country, set under 用户等级 (docs/USER_LEVEL_DESIGN.md §8.2)
  source: 'repurchase' | 'claim' | 'new_customer' | 'manual' | 'topup' | 'group' | 'follow' | 'level_up' | 'level_month'
  name: string; name_en: string; currency: string; value: number; threshold: number; valid_days: number
  total_quota: number | null; per_customer: number | null; budget: number | null
  country_code: string; country: string; province: string; issued_count: number; status: 'active' | 'paused' | 'ended'
  brand_id?: number | null
  // which orders its coupons are for (docs/ORDER_KIND_DESIGN.md K3)
  order_kinds?: ('goods' | 'service' | 'parcel')[]
  // a head office batch (docs/CHAIN_DESIGN.md §10.2)
  merchant_id?: number | null; scope?: string; scope_branch_ids?: number[]; hq_group_ids?: number[]; main_brand?: boolean
  chain_brand_ids?: number[]; hq_funded?: boolean
  stats: { issued: number; used: number; open: number; spent: number }
}
export interface ClaimableCoupon { id: number; kind: CouponKind; name: string; name_en: string; name_tr?: string; value: number; threshold: number; valid_days: number; claimed: boolean; gone: boolean; chain?: CouponChain }
export interface CouponCountry { country_code: string; country: string; currency: string; stores: number; provinces: string[] }
export interface PlatformCouponSummary { currency: string; month_spent: number; month_orders: number; open_count: number; open_value: number }
export interface BillDiscount extends OrderDiscount { source: string }
export interface BillOrder {
  id: number; brand_id?: number; public_no: string; created_at: string; service_type: string; state: 'completed' | 'cancelled' | 'failed' | 'open'
  at?: string; kind?: 'goods' | 'service' | 'parcel' // at: when it counts (a service order: the time booked for)
  food: number; delivery_fee: number; promotion: number; dish_promotion?: number; store_free: number; store_threshold: number; store_delivery: number
  platform_free: number; delivery_platform?: number; paid: number; takings: number; discounts: BillDiscount[]
  platform_fee?: number // what the order owes the platform now (docs/PLATFORM_FEE_DESIGN.md §4.6)
}
export interface BillList { timezone: string; from: string; to: string; currency: string; orders: BillOrder[]; sum: BillOrder; count: number; done: number; shown: number; page: number; size: number }
export interface Settlement {
  id: number; branch_id: number; store_name: string; store_slug: string; month: string; currency: string; orders: number; amount: number
  // a statement is the month's summary: its orders' amounts went into the
  // merchant's balance as each was completed (docs/PLATFORM_FEE_DESIGN.md
  // §13.7). booked_at is set only on the statements from before that, which
  // went into the balance whole
  booked_at: string | null
  // part: orders and amount are the picked brands' part of the store's statement
  part?: boolean
}
// What the platform owes a merchant for its coupons, per currency: the
// statements go in, the platform's transfers and what an administrator moved
// to the merchant's platform fees go out. fee_due (to the platform only) is
// the other book: what the merchant owes in fees now, below 0 paid ahead.
export interface MerchantBalance {
  merchant_id: number; merchant_name?: string; currency: string; balance: number; coupon_in: number; taken_back?: number; paid_out: number; to_fee: number; to_tg?: number; fee_due?: number
}
export interface MerchantWithdrawal {
  id: number; merchant_id: number; merchant_name?: string; currency: string; kind: 'payout' | 'fee' | 'tg'; amount: number
  paid_on?: string; transfer_ref?: string; note: string; fee_note?: string; tg_note?: string
  status: 'done' | 'revoked'; revoked_at?: string; revoke_note?: string
  carried?: boolean // written for a statement settled before the balance was kept
  by?: string; created_at: string
}
export interface BillSummary {
  from: string; to: string; currency: string; timezone?: string; orders: number; cancelled: number; food: number; merchant_discount: number
  platform_discount: number; delivery_platform?: number; paid: number; takings: number; refunded: number; refunded_to_credit?: number; paid_by_credit?: number
  stored_principal?: number; stored_bonus?: number; refunded_to_stored?: number; stored_topups?: number; stored_given?: number
  kinds: { kind: 'promotion' | CouponKind; funded_by: 'store' | 'platform'; orders: number; amount: number }[]
  repurchase: { issued: number; used: number; sales: number }
  days: { day: string; orders: number; food: number; discount: number; paid: number; takings: number }[]
  settlements: Settlement[]
  // the merchant's balance with the platform and what was taken out of it; not there in a view by brand
  balances?: MerchantBalance[] | null
  withdrawals?: MerchantWithdrawal[] | null
  withdrawals_more?: boolean // there are earlier ones (…/bills/withdrawals?before=)
  by_kind?: { kind: 'goods' | 'service' | 'parcel'; orders: number; food: number; discount: number; paid: number; takings: number }[]
}
