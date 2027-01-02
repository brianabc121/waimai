package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

type OrderItem struct {
	ID     int64  `json:"id"`
	ItemID int64  `json:"item_id"`
	Name   string `json:"name"`
	NameEn string `json:"name_en"`
	// Code is the item's code as the store has it now (menu_items.code), shown
	// before the name in the store's order details (brian 2026-12-20); "" when none.
	Code string `json:"code,omitempty"`
	// BaseName is the store's name of a dish the brand sold under its own.
	BaseName string `json:"base_name,omitempty"`
	// Gift marks a line given away with another (gifts.go): free. GiftFor is
	// the line that earned it, GiftValue what one of it sells for.
	Gift      bool   `json:"gift,omitempty"`
	GiftFor   *int64 `json:"gift_for,omitempty"`
	GiftValue int64  `json:"gift_value,omitempty"`
	// NameTr is the name in the language the customer ordered in, when it differs.
	NameTr    string       `json:"name_tr,omitempty"`
	UnitPrice int64        `json:"unit_price"`
	Qty       int          `json:"qty"`
	LineTotal int64        `json:"line_total"`
	Options   []LineOption `json:"options"`
	Note      string       `json:"note"`
	// Who: on a group order, whose line it is: the place of the one who
	// added it among its people, from 1 (the one who ordered); the pages and
	// the ticket say A, B, C so the store can pack each one's apart (HD2).
	Who int `json:"who,omitempty"`
	// NoteTags are the flavour notes chosen, as they were then.
	NoteTags    []LineNoteTag `json:"note_tags"`
	NeedsPrep   bool          `json:"needs_prep"`
	PrepStatus  string        `json:"prep_status"`
	StationID   *int64        `json:"station_id"`
	StationName string        `json:"station_name"`
	// Dine-in: which batch the line came in, who sent it, and when it reached the table.
	BatchSeq    int        `json:"batch_seq"`
	BatchSource string     `json:"batch_source"`
	ServedAt    *time.Time `json:"served_at"`
	VoidReason  string     `json:"void_reason,omitempty"`
	// The round's time, notes (drinks first) and the staff member who sent it,
	// and when someone asked the kitchen to hurry this dish.
	BatchAt   time.Time  `json:"batch_at"`
	RoundTags []string   `json:"round_tags"`
	BatchBy   string     `json:"batch_by,omitempty"`
	RushAt    *time.Time `json:"rush_at"`
	// When the dish reached the kitchen (the order's release or acceptance;
	// for an add-on or a dine-in round, that batch), who started it and who
	// marked it ready, and when (docs/COOKING_PROGRESS_DESIGN.md).
	KitchenAt     *time.Time `json:"kitchen_at"`
	PrepStartedAt *time.Time `json:"prep_started_at"`
	StartedBy     string     `json:"started_by,omitempty"`
	ReadyAt       *time.Time `json:"ready_at"`
	ReadyBy       string     `json:"ready_by,omitempty"`
	// Basket is the customer's basket this line was put in (1 to 4).
	Basket int `json:"basket"`
	// ImageURL is the dish's current picture; only the customer's order page gets it.
	ImageURL string `json:"image_url,omitempty"`
	// The line's share of the order's money (docs/PRICING_REVIEW.md §5.3):
	// store-paid discounts on it, and its part of the service charge and tax.
	DiscountShare int64 `json:"discount_share"`
	ServiceShare  int64 `json:"service_share"`
	TaxShare      int64 `json:"tax_share"`
	// LineKind is goods, service or fee (a room's fee, G5); Svc is a service
	// line's who, where and when (docs/ORDER_KIND_DESIGN.md §12.1).
	LineKind string       `json:"line_kind"`
	Svc      *ServiceLine `json:"svc,omitempty"`
}

// ServiceLine is what a line of a service order has more: who does it, for
// which guest, in which room and when.
type ServiceLine struct {
	StaffID   *int64 `json:"staff_id"`
	StaffName string `json:"staff_name"`
	// Staff2ID and Staff2Name: the second person of a service that takes
	// two (review 5b80f72 B14-11).
	Staff2ID   *int64 `json:"staff2_id,omitempty"`
	Staff2Name string `json:"staff2_name,omitempty"`
	// StaffChosen: the guest asked for this person (点钟 / 指定).
	StaffChosen  bool       `json:"staff_chosen"`
	LevelID      *int64     `json:"level_id"`
	Guest        int        `json:"guest"`
	GuestName    string     `json:"guest_name"`
	ResourceID   *int64     `json:"resource_id"`
	ResourceName string     `json:"resource_name"`
	RoomKindID   *int64     `json:"room_kind_id"`
	StartsAt     *time.Time `json:"starts_at"`
	WaitFrom     *time.Time `json:"wait_from"`
	WaitTo       *time.Time `json:"wait_to"`
	EndsAt       *time.Time `json:"ends_at"`
	// TidyTo is when the person and room are free again (staff only).
	TidyTo *time.Time `json:"tidy_to,omitempty"`
	// Status is waiting, in_service or done (fee lines have none).
	Status     string     `json:"status"`
	StartedAt  *time.Time `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at"`
	// BookedUnit is what one cost when booked (K5); ExtendsID the line an
	// extension (加钟) makes longer; SoldBy who sold a goods line (staff only).
	BookedUnit *int64 `json:"booked_unit"`
	ExtendsID  *int64 `json:"extends_id"`
	SoldBy     string `json:"sold_by,omitempty"`
	// PackName and PackValue: a session card paid this much of the line
	// (BK6), not given back.
	PackName  string `json:"pack_name,omitempty"`
	PackValue int64  `json:"pack_value,omitempty"`
	// TimedID: a table's line of blocks (G6), the stretch it was cut from;
	// Shape is a service line's book shape (timed: a table).
	TimedID *int64 `json:"timed_id,omitempty"`
	Shape   string `json:"shape,omitempty"`
}

// ServiceInfo is what a service order has more than a goods order.
type ServiceInfo struct {
	// Status is pending, booked, arrived, in_service, to_pay, done, cancelled or no_show.
	Status       string     `json:"status"`
	StartsAt     time.Time  `json:"starts_at"`
	EndsAt       time.Time  `json:"ends_at"`
	Guests       int        `json:"guests"`
	CheckedInAt  *time.Time `json:"checked_in_at"`
	NoShowAt     *time.Time `json:"no_show_at"`
	CancelBy     string     `json:"cancel_by"`
	CancelReason string     `json:"cancel_reason"`
	// ChangeOpen says the customer can still move or cancel it online.
	ChangeOpen bool `json:"change_open"`
	// Table is where a table charged by the time stands (G6): "" none,
	// planned (booked), running (timed now), paused (kept), stopped.
	Table string `json:"table,omitempty"`
	// Trips are the people's ways to a home visit (§5.9); HelpOpen the
	// calls for help on it not yet dealt with.
	Trips    []TripInfo `json:"trips,omitempty"`
	HelpOpen int        `json:"help_open,omitempty"`
	// ClassID: the order is a seat of a class session (§5.11). LateFrom is
	// when giving the seat up becomes a late cancel, LateDeduct whether a
	// late cancel or a missed class takes a use of the guest's card.
	ClassID    *int64     `json:"class_id,omitempty"`
	LateFrom   *time.Time `json:"late_from,omitempty"`
	LateDeduct bool       `json:"late_deduct,omitempty"`
}

type DeliveryTask struct {
	ID                int64     `json:"id"`
	RiderID           int64     `json:"rider_id"`
	RiderName         string    `json:"rider_name"`
	RiderPhone        string    `json:"rider_phone"`
	AssignmentVersion int       `json:"assignment_version"`
	Status            string    `json:"status"`
	FailReason        string    `json:"fail_reason"`
	AssignedAt        time.Time `json:"assigned_at"`
	// SeenAt is when the rider first had this assignment on screen.
	SeenAt *time.Time `json:"seen_at"`
	// ProofAt is when the rider took a photo at the door, nil when there is none.
	ProofAt     *time.Time `json:"proof_at"`
	PickedUpAt  *time.Time `json:"picked_up_at"`
	ArrivedAt   *time.Time `json:"arrived_at"`
	DeliveredAt *time.Time `json:"delivered_at"`
	// CheckedAt is when this rider typed the right digits of the ticket
	// (docs/HANDOFF_CHECK_DESIGN.md §5.2); nil when not (yet).
	CheckedAt *time.Time `json:"checked_at"`
	// Change is what this rider holds of the store's for this order to
	// give change with (docs/RIDER_FINISH_DESIGN.md §4.1, PS8); 0 none,
	// also once it came back to the drawer (review 21f1e0c B34+B35-5).
	Change int64 `json:"change"`
	// The wait at the door of a customer the rider cannot reach
	// (docs/DELIVERY_FAIL_DESIGN.md §4.1): WaitStartedAt nil when not
	// waiting, WaitMinutes how long then; WaitFor how long the store has
	// its riders wait (before they start); Calls and Texts how often the
	// rider called and texted meanwhile.
	WaitStartedAt *time.Time `json:"wait_started_at"`
	WaitMinutes   int        `json:"wait_minutes"`
	WaitFor       int        `json:"wait_for"`
	Calls         int        `json:"calls"`
	Texts         int        `json:"texts"`
	// FailCode is why it failed (FailCodes), FailReason the words with it;
	// FailedAt when, FailedBy who said so (the rider, or the store for
	// them); PhotoLater: the door photo waits on the rider's phone for a
	// signal. RemindAt is when the store is reminded of a failed delivery
	// nobody dealt with (§4.3, Q6).
	FailCode   string     `json:"fail_code"`
	FailedAt   *time.Time `json:"failed_at"`
	FailedBy   string     `json:"failed_by,omitempty"`
	PhotoLater bool       `json:"photo_later,omitempty"`
	RemindAt   *time.Time `json:"remind_at,omitempty"`
}

// CourierFailInfo is what the store knows of an outside courier that came
// back with the order: which platform and who came (as typed), why (one of
// CourierFailCodes) and the words with it, when and who of the staff said
// so, the courier's fee (reference only, PS5), and when the store is
// reminded of it (§4.3).
type CourierFailInfo struct {
	Service  string     `json:"service,omitempty"`
	Rider    string     `json:"rider,omitempty"`
	Code     string     `json:"code"`
	Reason   string     `json:"reason,omitempty"`
	FailedAt *time.Time `json:"failed_at"`
	FailedBy string     `json:"failed_by,omitempty"`
	Fee      int64      `json:"fee,omitempty"`
	RemindAt *time.Time `json:"remind_at,omitempty"`
}

type CashCollection struct {
	ID              int64      `json:"id"`
	OrderID         int64      `json:"order_id"`
	PublicNo        string     `json:"public_no,omitempty"`
	RiderID         int64      `json:"rider_id"`
	RiderName       string     `json:"rider_name"`
	AmountDue       int64      `json:"amount_due"`
	AmountCollected int64      `json:"amount_collected"`
	ReconcileStatus string     `json:"reconcile_status"`
	AmountReturned  *int64     `json:"amount_returned"`
	ReconciledAt    *time.Time `json:"reconciled_at"`
	Note            string     `json:"note"`
	CreatedAt       time.Time  `json:"created_at"`
	// Short is what the rider did not collect of an order that is still
	// unpaid: the store says whether it got the rest or lets it go.
	Short int64 `json:"short"`
	// LateCash and Waived are how a short order was settled.
	LateCash int64 `json:"late_cash"`
	Waived   int64 `json:"waived"`
	// AmountGiven is what the customer handed over (nil: not written down);
	// ChangeIn of the change went into their balance at the store, ChangeCash
	// back to them in cash, the way ChangeTo. The rider hands in
	// AmountCollected + ChangeIn (docs/CHANGE_TO_BALANCE_DESIGN.md §4.6, LQ16).
	AmountGiven *int64 `json:"amount_given,omitempty"`
	ChangeIn    int64  `json:"change_in"`
	ChangeCash  int64  `json:"change_cash"`
	ChangeTo    string `json:"change_to,omitempty"`
	// ChangeChosen is the way the customer chose when they ordered ("":
	// none said); ChangeAgreed: the door stored more than that on their yes
	// there. ChangeDisputedAt: they said what was stored is not right;
	// done once the store looked into it (the note is what it found).
	// ChangeFixes counts the corrections made before the cash was counted,
	// ChangeLost what they could not take back from the customer: it is
	// part of ChangeIn, the rider's to make good (§4.9, §4.10, W61).
	ChangeChosen        string     `json:"change_chosen,omitempty"`
	ChangeAgreed        bool       `json:"change_agreed,omitempty"`
	ChangeLost          int64      `json:"change_lost,omitempty"`
	ChangeDisputedAt    *time.Time `json:"change_disputed_at,omitempty"`
	ChangeDisputeDoneAt *time.Time `json:"change_dispute_done_at,omitempty"`
	ChangeDisputeNote   string     `json:"change_dispute_note,omitempty"`
	ChangeFixes         int        `json:"change_fixes,omitempty"`
}

// Order is the full staff-facing view. Customer and rider views are trimmed
// from it in views.go.
type Order struct {
	// ID is our database's running number: never on a customer's page
	// (customerView leaves it out, docs/ORDER_NO_DESIGN.md §5.2)
	ID         int64 `json:"id,omitempty"`
	MerchantID int64 `json:"-"`
	BranchID   int64 `json:"branch_id"`
	// OrderNo is the platform-wide order number (docs/ORDER_NO_DESIGN.md):
	// 20 digits, given by the database when the order is made, never changed.
	OrderNo  string `json:"order_no"`
	PublicNo string `json:"public_no"`
	// DaySeq is the store's number of the day, one count for every brand
	// and type (#23), taken when the store takes the order on; SeqDay is the
	// business day it is of, SeqToday whether that is the store's today
	// (docs/ORDER_SEQ_DESIGN.md). None for service and parcel orders.
	DaySeq   *int   `json:"day_seq,omitempty"`
	SeqDay   string `json:"seq_day,omitempty"`
	SeqToday bool   `json:"seq_today,omitempty"`
	Channel  string `json:"channel"`
	// Kind is goods or service (docs/ORDER_KIND_DESIGN.md): fixed when the order is made.
	Kind string `json:"kind"`
	// OrderType is dine_in, staff, platform, mall or web (docs/ORDER_TYPES_DESIGN.md);
	// DineSource says who opened a table: staff or self.
	OrderType  string `json:"order_type"`
	DineSource string `json:"dine_source"`
	// The work shift the order was placed in (docs/SHIFT_DESIGN.md §5): empty
	// when the store had no shifts then; a day without a name is outside them.
	ShiftDay   string `json:"shift_day,omitempty"`
	ShiftID    int64  `json:"shift_id,omitempty"`
	ShiftName  string `json:"shift_name,omitempty"`
	ShiftColor string `json:"shift_color,omitempty"`
	// GroupCartID: the order is a group order of a group customers made
	// (docs/USER_GROUP_DESIGN.md §11.2), placed by the one who started it;
	// GroupPeople is how many people have goods on it. The store sees that
	// much and whose line is whose (OrderItem.Who), never the group.
	GroupCartID int64 `json:"group_cart_id,omitempty"`
	GroupPeople int   `json:"group_people,omitempty"`
	// GroupRunID: the order is one of this 商家拼单, RunNo its number in it,
	// the 取餐号 its pages, receipt and bag show
	// (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ21); no amount reads them (SJ39)
	GroupRunID int64 `json:"group_run_id,omitempty"`
	RunNo      int   `json:"run_no,omitempty"`
	// AwaitingPayer: a friend of the customer pays it first, and none did yet
	// (docs/PAY_FOR_ME_DESIGN.md DF3): the store does not work on it.
	// PayerCustomerID is the friend who paid it, 0 for nobody (DF12).
	AwaitingPayer   bool  `json:"awaiting_payer,omitempty"`
	PayerCustomerID int64 `json:"-"`
	// PayAsk is how a friend pays or paid it, for the store (deskPayAsks).
	PayAsk *DeskPayAsk `json:"pay_ask,omitempty"`
	// FriendPay is the same for the order's own page (FriendPayView).
	FriendPay *FriendPay `json:"friend_pay,omitempty"`
	// RunMode: how its run is brought (drop, pickup, own): a run to one
	// place goes out as one on the dispatch desk (SJ27)
	RunMode string `json:"run_mode,omitempty"`
	// RunTrip: to the rider carrying it, where its run goes, where a bag
	// nobody came for is left and after how long (SJ29, SJ30)
	RunTrip *RunTrip `json:"run_trip,omitempty"`
	// RunPay: of a 商家拼单 paid first, what is left to pay and how, to its
	// customer (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ45)
	RunPay *RunPay `json:"run_pay,omitempty"`
	// Run: the 商家拼单 it is of, as its customer reads it on the order's
	// page (where, when, its deadline and how far it is, SJ22, SJ24)
	Run *GroupRunBrief `json:"run,omitempty"`
	// The brand the order was placed under (docs/MULTI_BRAND_DESIGN.md §6):
	// its name then, and the tag colour back-office pages show.
	BrandID       int64  `json:"brand_id"`
	BrandName     string `json:"brand_name"`
	BrandColor    string `json:"brand_color"`
	ServiceType   string `json:"service_type"`
	CustomerName  string `json:"customer_name"`
	CustomerPhone string `json:"customer_phone"`
	// ContactPin is what to type after the number of an order a platform
	// pushed for the store to deliver, when the platform gave a relay
	// number (delivery.recipient.phone_pin).
	ContactPin string `json:"contact_pin,omitempty"`
	// CustomerPhoneRaw is the number a delivery platform pushed, as it came
	// (often hidden in part, a relay number or with an extension;
	// docs/PHONE_CHECK_DESIGN.md §10): the order is never refused for it,
	// and it is not put in customer_phone, so a customer who signs in with
	// that number does not take the platform's order as theirs.
	CustomerPhoneRaw string `json:"customer_phone_raw,omitempty"`
	ZoneName         string `json:"zone_name"`
	// DestLat/DestLng is the customer's pin (map-mode stores only);
	// ZoneDistanceM is how far outside the zone it was, nil when inside.
	DestLat       *float64 `json:"dest_lat"`
	DestLng       *float64 `json:"dest_lng"`
	ZoneDistanceM *int     `json:"zone_distance_m"`
	// ZoneColor is the area's colour as the delivery map page sets it now
	// (docs/MAP_ZONES_DESIGN.md §11); '' once the area is deleted.
	ZoneColor string `json:"zone_color"`
	// Who the rider calls and how else to reach them; from the saved address.
	// ContactPhone may differ from CustomerPhone, the account that ordered.
	ContactPhone    string `json:"contact_phone"`
	ContactTitle    string `json:"contact_title"`
	ContactWechat   string `json:"contact_wechat"`
	ContactTelegram string `json:"contact_telegram"`
	ContactLine     string `json:"contact_line"`
	ContactWhatsapp string `json:"contact_whatsapp"`
	// AddressPhoto says the customer added a photo of the door.
	AddressPhoto bool   `json:"address_photo"`
	AddressLine  string `json:"address_line"`
	// PlaceName is the leading part of AddressLine that names the place (a
	// tower, a mall); PlaceID is Google's id of it. Both '' for a plain address.
	PlaceName   string `json:"place_name"`
	PlaceID     string `json:"place_id"`
	AddressUnit string `json:"address_unit"`
	AddressNote string `json:"address_note"`
	Note        string `json:"note"`
	// NoteTags are the tags of the store's notes for the whole order
	// (整单备注) picked, under the titles they had then; never money (T2).
	NoteTags          []LineNoteTag `json:"note_tags"`
	Currency          string        `json:"currency"`
	Totals            Totals        `json:"totals"`
	PaymentMethod     string        `json:"payment_method"`
	AcceptanceStatus  string        `json:"acceptance_status"`
	PackingStatus     string        `json:"packing_status"`
	FulfillmentStatus string        `json:"fulfillment_status"`
	PaymentStatus     string        `json:"payment_status"`
	DisplayStatus     string        `json:"display_status"`
	CloseReason       string        `json:"close_reason"`
	// FailFault is whose fault a failed delivery was ("customer", "store",
	// "" not said; docs/DELIVERY_FAIL_DESIGN.md §4.4, §4.6); RedeliverAskedAt
	// when the customer said "I am here, bring it again" (§4.2, Q5).
	FailFault        string     `json:"fail_fault,omitempty"`
	RedeliverAskedAt *time.Time `json:"redeliver_asked_at,omitempty"`
	// FailKept is what the store kept of what was paid when it closed the
	// failed delivery for the customer's fault (§4.4, SB3): the order's
	// takings.
	FailKept int64 `json:"fail_kept,omitempty"`
	// CreditWanted is what the customer's store balance is to pay once
	// they read out the code (余额待确认, docs/BALANCE_FIRST_DESIGN.md
	// §4.6), CreditVerifyID the code sent for it; the store's business.
	CreditWanted   int64 `json:"credit_wanted,omitempty"`
	CreditVerifyID int64 `json:"credit_verify_id,omitempty"`
	// FailRecord is, for the store, how many of this customer's deliveries
	// failed through their fault in the last 30 days, this one left out
	// (§4.6, Q9); nil when none or not worked out.
	FailRecord      *FailRecord `json:"fail_record,omitempty"`
	Bags            *int        `json:"bags"`
	Version         int         `json:"version"`
	ManifestVersion int         `json:"manifest_version"`
	AcceptDeadline  time.Time   `json:"accept_deadline"`
	// ScheduledFor is the time the customer asked for (nil = as soon as
	// possible); ReleaseAt is when the kitchen should start on it.
	ScheduledFor *time.Time `json:"scheduled_for"`
	ReleaseAt    *time.Time `json:"release_at"`
	// Timezone is the store's, so every screen shows times on the store's clock.
	Timezone string `json:"timezone"`
	// Dine-in only.
	SessionID *int64 `json:"session_id"`
	TableName string `json:"table_name"`
	// TableID is the table a dine-in bill is open at, on the 全部订单 page only
	TableID        int64  `json:"table_id,omitempty"`
	AmountReceived *int64 `json:"amount_received"`
	// CashTender is what the customer said they will pay the rider with
	// (docs/CASH_CHANGE_DESIGN.md §5.3): their word only, in no amount.
	CashTender *int64 `json:"cash_tender,omitempty"`
	// ChangeTo is how the customer wants the change of that note: cash,
	// credit (into their balance at the store) or notes (the notes back, the
	// rest stored); TenderChange what that comes to, and what was done at
	// the door (docs/CHANGE_TO_BALANCE_DESIGN.md §4.2; change_balance.go).
	ChangeTo     string        `json:"change_to,omitempty"`
	TenderChange *TenderChange `json:"tender_change,omitempty"`
	// DoorRule, for the order's rider while it is still to be paid for at
	// the door: the rule for change stored on the customer's yes there,
	// when they chose less (or nothing) and it can be done (doorRules).
	DoorRule *ChangeRule `json:"door_rule,omitempty"`
	// ChangeOpen, on the customer's own page: they may still choose another
	// way for the change of the note they said (the order is not with a
	// rider yet), under this rule.
	ChangeOpen  *ChangeRule `json:"change_open,omitempty"`
	PaymentNote string      `json:"payment_note"`
	PayMethod   string      `json:"pay_method"`
	// PayType is how the order was paid: cash, card or online (PayChannelID
	// says which method, PayMethod its name then); "" when not recorded.
	PayType      string `json:"pay_type"`
	PayChannelID int64  `json:"pay_channel_id"`
	// CreditPaid is what the order paid from the customer's store balance;
	// Due is the rest, collected in cash or otherwise
	// (docs/REFUND_BALANCE_DESIGN.md §5.1).
	CreditPaid int64 `json:"credit_paid"`
	// StoredPrincipalPaid and StoredBonusPaid are the part of CreditPaid
	// that came from stored value (docs/STORED_VALUE_DESIGN.md §5).
	StoredPrincipalPaid int64 `json:"stored_principal_paid"`
	StoredBonusPaid     int64 `json:"stored_bonus_paid"`
	// PackPaid is what session cards paid (BK6), apart from CreditPaid: of
	// it PackPrincipalPaid the cards' principal, PackDiscountPaid their
	// discount (次卡优惠). Tips are given on top of the bill (G8).
	PackPaid          int64      `json:"pack_paid"`
	PackPrincipalPaid int64      `json:"pack_principal_paid"`
	PackDiscountPaid  int64      `json:"pack_discount_paid"`
	Tips              []OrderTip `json:"tips,omitempty"`
	Due               int64      `json:"due"`
	// CashDue is what is left to take in cash once rounded to the smallest
	// unit of the country's money (docs/CASH_CHANGE_DESIGN.md §5.2, LQ4),
	// when that is not Due; CashOff is by how much (less than 0 when rounded
	// up). Paid online or by card, Due is taken as it is.
	CashDue *int64 `json:"cash_due,omitempty"`
	CashOff int64  `json:"cash_off,omitempty"`
	// PayCheck is the owner's check of an online payment on the
	// reconciliation page: "", ok or problem (with PayCheckNote).
	PayCheck     string `json:"pay_check"`
	PayCheckNote string `json:"pay_check_note"`
	// Who gave the discount at checkout (Totals.StaffDiscount, RoundOff), why
	// and the manager who approved it; staff only.
	AdjReason     string     `json:"adj_reason"`
	AdjBy         string     `json:"adj_by"`
	AdjApprovedBy string     `json:"adj_approved_by"`
	AdjAt         *time.Time `json:"adj_at"`
	// TableTags are the sitting's notes (children, birthday) for the kitchen.
	TableTags   []string      `json:"table_tags"`
	CreatedAt   time.Time     `json:"created_at"`
	AcceptedAt  *time.Time    `json:"accepted_at"`
	PackedAt    *time.Time    `json:"packed_at"`
	HandedOffAt *time.Time    `json:"handed_off_at"`
	CompletedAt *time.Time    `json:"completed_at"`
	ClosedAt    *time.Time    `json:"closed_at"`
	Items       []OrderItem   `json:"items"`
	Delivery    *DeliveryTask `json:"delivery"`
	// CourierFail is the outside courier that brought a failed delivery
	// back ("送失败带回", docs/DELIVERY_FAIL_DESIGN.md §4.5): set while the
	// order is a failed delivery and the failure is the courier's (no rider
	// task failed: the rider's is in Delivery).
	CourierFail *CourierFailInfo `json:"courier_fail,omitempty"`
	// Courier is the outside courier booked for the order or on the way
	// with it (docs/COURIER_PICKUP_DESIGN.md §5, §10): who comes for the bag,
	// for the packer to know. The store's pages only.
	Courier *CourierJob `json:"courier,omitempty"`
	// Swap is the order's latest change of rider on the road; Trouble the
	// breakdown of the rider carrying it, not dealt with yet
	// (docs/RIDER_SWAP_DESIGN.md §4.2, §4.7).
	Swap    *SwapLine       `json:"swap,omitempty"`
	Trouble *TroubleBrief   `json:"trouble,omitempty"`
	Cash    *CashCollection `json:"cash"`
	// Aftersale is the customer's after-sales request, nil when there is none.
	Aftersale *Aftersale `json:"aftersale"`
	// Discounts lists the promotion and each coupon taken off.
	Discounts []OrderDiscount `json:"discounts"`
	// Gift is the coupon this order earned; only the customer's order page gets it.
	Gift *CustomerCoupon `json:"gift,omitempty"`
	// Store is who sold it; only the customer's order page gets it.
	Store *OrderStore `json:"store,omitempty"`
	// An order the store placed for a customer (channel "staff"): the
	// store's member number, where the customer asked (wechat, line,
	// whatsapp, phone, other), who placed it and the note only staff see.
	MemberNo    *int   `json:"member_no"`
	OrderSource string `json:"order_source"`
	PlacedBy    string `json:"placed_by"`
	StaffNote   string `json:"staff_note"`
	// Batches are the order's batches: the order itself, each add-on (or
	// dine-in round), and the customer's add-ons waiting for the store.
	Batches []OrderBatch `json:"batches"`
	// RiderChat is the order's conversation between customer and rider, for
	// those two only.
	RiderChat *RiderChatBrief `json:"rider_chat,omitempty"`
	// Addon says whether dishes can still be added (delivery and pickup).
	Addon *AddonState `json:"addon,omitempty"`
	// AdjustOpen says staff can still change its discount at checkout: before
	// it leaves the store, a delivery also on its way until it is delivered;
	// AdjustDeparted that the rider has set off with it, so a reason is
	// needed, the amount only goes down and the rider is told
	// (docs/CASH_CHANGE_DESIGN.md §4, LQ1).
	AdjustOpen     bool `json:"adjust_open"`
	AdjustDeparted bool `json:"adjust_departed"`
	// Voids are the dishes taken off the order, Refunds the money given back
	// by dish once paid (docs/VOID_ITEM_DESIGN.md). VoidOpen says dishes can
	// still be voided, RefundOpen that they can be refunded; Refunded is the
	// sum of the refunds.
	Voids      []OrderVoid   `json:"voids"`
	Refunds    []OrderRefund `json:"refunds"`
	VoidOpen   bool          `json:"void_open"`
	RefundOpen bool          `json:"refund_open"`
	Refunded   int64         `json:"refunded"`
	// Overpaid is what an order paid in advance took in beyond what it came
	// to (dishes taken off before the customer had it), OverpaidBack what of
	// it the staff gave back, OverpaidOwed the rest; OverpaidOpen says it can
	// be given back now (overpaid.go, docs/PRICING_CHECK.md P6).
	Overpaid        int64            `json:"overpaid"`
	OverpaidBack    int64            `json:"overpaid_back"`
	OverpaidOwed    int64            `json:"overpaid_owed"`
	OverpaidOpen    bool             `json:"overpaid_open"`
	OverpaidRefunds []OverpaidRefund `json:"overpaid_refunds"`
	// CourierOver is what the outside courier with the order handed the
	// store beyond what the order needs of it now (it came to less after the
	// courier left with it), CourierOverBack what of it the staff gave back
	// to the courier, CourierOverOwed the rest; CourierOverOpen says it can
	// be given back now: the courier delivered (overpaid.go,
	// docs/PRICING_CHECK.md PS12). It is no part of Overpaid.
	CourierOver        int64            `json:"courier_over"`
	CourierOverBack    int64            `json:"courier_over_back"`
	CourierOverOwed    int64            `json:"courier_over_owed"`
	CourierOverOpen    bool             `json:"courier_over_open"`
	CourierOverRefunds []OverpaidRefund `json:"courier_over_refunds"`
	// CourierOverCash is the cash that courier handed over, CourierOverBy
	// its platform as typed: set while CourierOver is more than 0.
	CourierOverCash int64  `json:"courier_over_cash,omitempty"`
	CourierOverBy   string `json:"courier_over_by,omitempty"`
	// Platform is a platform order's platform, its number there and what the
	// store pays the platform for it (docs/ORDER_TYPES_DESIGN.md §7, §9).
	Platform *PlatformInfo `json:"platform,omitempty"`
	// Service is a service order's booking (docs/ORDER_KIND_DESIGN.md §5).
	Service *ServiceInfo `json:"service,omitempty"`
	// Parcel is a parcel order's shipment (docs/PARCEL_DESIGN.md §4.7).
	Parcel *ParcelInfo `json:"parcel,omitempty"`
	// DetailsChangedAt is when its details were last changed after it was
	// placed, Changed that change (docs/ORDER_EDIT_DESIGN.md §5.3).
	DetailsChangedAt *time.Time    `json:"details_changed_at"`
	Changed          *OrderChanged `json:"changed,omitempty"`
	// TicketPrintedAt is when a ticket of the order was last printed
	// (docs/HANDOFF_CHECK_DESIGN.md Q12): the check before it leaves reads
	// the ticket on the bag.
	TicketPrintedAt *time.Time `json:"ticket_printed_at"`
	// Check is what the rider's phone gets to check the ticket with while
	// the order waits at the counter (§5.1, §5.5); for riders only.
	Check *RiderCheck `json:"check,omitempty"`
	// OldAddress is where the order went before its address last changed:
	// every order whose address changed shows it (brian 2026-12-16).
	OldAddress *OrderOldAddress `json:"old_address,omitempty"`
	// NoteChange is the latest change of the order's note after it was
	// placed: the kitchen marks the order out (备注已改, docs/ORDER_EDIT_DESIGN.md §16.6).
	NoteChange *OrderNoteChange `json:"note_change,omitempty"`
	// SentBack: the kitchen's screen only, an order sent back to it or to
	// packing and not packed again yet.
	SentBack *SentBack `json:"sent_back,omitempty"`
	// CustomerEdits is how many of their own changes the customer made
	// (docs/ORDER_EDIT_DESIGN.md §7, Q11); ChangeRequest their latest
	// request to change it, waiting for the store or answered.
	CustomerEdits int                 `json:"customer_edits"`
	ChangeRequest *OrderChangeRequest `json:"change_request,omitempty"`
	tokenNonce    []byte
	// DeletedAt: staff took it off the store's lists, DeletedBy who
	// (docs/ORDER_ACTIONS_DESIGN.md §5); for the store only.
	DeletedAt *time.Time `json:"deleted_at,omitempty"`
	DeletedBy string     `json:"deleted_by,omitempty"`
}

// DisplayStatus derives the single customer-facing status from the four
// independent dimensions (docs/DESIGN.md §5.3). First match wins.
func DisplayStatus(acceptance, fulfillment string) string {
	switch acceptance {
	case "rejected":
		return "rejected"
	case "cancelled":
		return "cancelled"
	case "pending":
		return "pending_acceptance"
	}
	switch fulfillment {
	case "delivered":
		return "delivered"
	case "picked_up":
		return "picked_up"
	case "dined":
		return "completed"
	case "delivery_failed":
		return "delivery_failed"
	case "arrived":
		return "rider_arrived"
	case "out_for_delivery":
		return "out_for_delivery"
	case "awaiting_pickup":
		return "ready_for_pickup"
	case "awaiting_handoff":
		return "awaiting_rider"
	}
	return "preparing"
}

const orderCols = `o.id, o.merchant_id, o.branch_id, o.order_no, o.public_no, o.day_seq, COALESCE(to_char(o.seq_day, 'YYYY-MM-DD'), ''),
	COALESCE(o.seq_day = branch_biz_day(o.branch_id, now()), false), o.channel, o.service_type,
	o.customer_name, o.customer_phone, o.zone_name, COALESCE((SELECT z.color FROM delivery_zones z WHERE z.id = o.zone_id), ''), o.address_line, o.address_unit, o.address_note, o.note,
	o.currency, o.subtotal, o.packaging_fee, o.delivery_fee, o.service_charge, o.tax_amount, o.tax_inclusive,
	o.tax_rate_bp, o.discount, o.total, o.payment_method, o.acceptance_status, o.packing_status,
	o.fulfillment_status, o.payment_status, o.close_reason, o.bags, o.version, o.manifest_version,
	o.accept_deadline, o.created_at, o.accepted_at, o.packed_at, o.handed_off_at, o.completed_at, o.closed_at,
	o.token_nonce, COALESCE(o.promotion_id, 0), o.promotion_name, o.promotion_name_en, o.scheduled_for, o.release_at,
	(SELECT b.timezone FROM branches b WHERE b.id = o.branch_id), o.session_id, o.table_name, o.amount_received,
	o.payment_note, o.dest_lat, o.dest_lng, o.zone_distance_m, o.contact_phone, o.contact_title, o.contact_wechat,
	o.contact_telegram, o.contact_line, o.contact_whatsapp, EXISTS (SELECT 1 FROM customer_address_photos p WHERE p.address_id = o.address_id),
	o.merchant_discount, o.platform_subsidy, (SELECT m.member_no FROM store_members m WHERE m.id = o.member_id),
	o.order_source, COALESCE((SELECT u.display_name FROM users u WHERE u.id = o.placed_by), ''), o.staff_note,
	o.pay_method, COALESCE((SELECT s.tags FROM dining_sessions s WHERE s.id = o.session_id), '{}'),
	o.adj_percent_bp, o.staff_discount, o.adj_mode, o.round_off, o.cash_round, o.adj_reason,
	COALESCE((SELECT u.display_name FROM users u WHERE u.id = o.adj_by), ''),
	COALESCE((SELECT u.display_name FROM users u WHERE u.id = o.adj_approved_by), ''), o.adj_at, o.pay_type,
	COALESCE(o.pay_channel_id, 0), COALESCE((SELECT pc.status FROM payment_checks pc WHERE pc.order_id = o.id), ''),
	COALESCE((SELECT pc.note FROM payment_checks pc WHERE pc.order_id = o.id), ''), o.order_type, o.dine_source,
	o.brand_id, o.brand_name, COALESCE((SELECT br.color FROM brands br WHERE br.id = o.brand_id), ''), o.credit_paid,
	o.stored_principal_paid, o.stored_bonus_paid, o.place_name, o.place_id,
	COALESCE(to_char(o.shift_day, 'YYYY-MM-DD'), ''), COALESCE(o.shift_def_id, 0),
	COALESCE((SELECT d.name FROM work_shift_defs d WHERE d.id = o.shift_def_id), ''),
	COALESCE((SELECT d.color FROM work_shift_defs d WHERE d.id = o.shift_def_id), ''),
	o.kind, o.note_tags,
	o.service_status, o.starts_at, o.ends_at, o.guests, o.checked_in_at, o.no_show_at, o.cancel_by, o.cancel_reason,
	o.pack_paid, o.pack_principal_paid, o.pack_discount_paid,
	COALESCE((SELECT CASE WHEN t.state = 'ended' AND t.end_reason = 'pause' THEN 'paused' WHEN t.state = 'ended' THEN 'stopped'
		ELSE t.state END FROM timed_sessions t WHERE t.order_id = o.id AND t.state <> 'cancelled' ORDER BY t.id DESC LIMIT 1), ''),
	o.class_session_id, o.details_changed_at, o.cash_tender, o.ticket_printed_at, o.customer_phone_raw, o.contact_pin,
	o.fail_fault, o.redeliver_asked_at, o.fail_kept, o.credit_wanted, COALESCE(o.credit_verify_id, 0),
	COALESCE(o.group_cart_id, 0), CASE WHEN o.group_cart_id IS NULL THEN 0 ELSE GREATEST(1, (SELECT count(DISTINCT COALESCE(gi.added_by, gc.customer_id))
		FROM order_items gi JOIN group_carts gc ON gc.id = o.group_cart_id WHERE gi.order_id = o.id AND gi.prep_status <> 'cancelled')) END,
	COALESCE(o.group_run_id, 0), COALESCE(o.run_no, 0), COALESCE((SELECT gr.mode FROM group_runs gr WHERE gr.id = o.group_run_id), ''),
	o.deleted_at, COALESCE((SELECT u.display_name FROM users u WHERE u.id = o.deleted_by), ''), o.awaiting_payer, COALESCE(o.payer_customer_id, 0)`

func scanOrder(row interface{ Scan(...any) error }) (*Order, error) {
	o := &Order{Items: []OrderItem{}, Discounts: []OrderDiscount{}, Voids: []OrderVoid{}, Refunds: []OrderRefund{}}
	t := &o.Totals
	var noteTags []byte
	var svcStatus *string
	var svcFrom, svcTo *time.Time
	svc := ServiceInfo{}
	err := row.Scan(&o.ID, &o.MerchantID, &o.BranchID, &o.OrderNo, &o.PublicNo, &o.DaySeq, &o.SeqDay, &o.SeqToday, &o.Channel, &o.ServiceType,
		&o.CustomerName, &o.CustomerPhone, &o.ZoneName, &o.ZoneColor, &o.AddressLine, &o.AddressUnit, &o.AddressNote, &o.Note,
		&o.Currency, &t.Subtotal, &t.PackagingFee, &t.DeliveryFee, &t.ServiceCharge, &t.TaxAmount, &t.TaxInclusive,
		&t.TaxRateBP, &t.Discount, &t.Total, &o.PaymentMethod, &o.AcceptanceStatus, &o.PackingStatus,
		&o.FulfillmentStatus, &o.PaymentStatus, &o.CloseReason, &o.Bags, &o.Version, &o.ManifestVersion,
		&o.AcceptDeadline, &o.CreatedAt, &o.AcceptedAt, &o.PackedAt, &o.HandedOffAt, &o.CompletedAt, &o.ClosedAt,
		&o.tokenNonce, &t.PromotionID, &t.PromotionName, &t.PromotionNameEn, &o.ScheduledFor, &o.ReleaseAt,
		&o.Timezone, &o.SessionID, &o.TableName, &o.AmountReceived, &o.PaymentNote, &o.DestLat, &o.DestLng,
		&o.ZoneDistanceM, &o.ContactPhone, &o.ContactTitle, &o.ContactWechat, &o.ContactTelegram, &o.ContactLine,
		&o.ContactWhatsapp, &o.AddressPhoto, &t.MerchantDiscount, &t.PlatformSubsidy, &o.MemberNo, &o.OrderSource,
		&o.PlacedBy, &o.StaffNote, &o.PayMethod, &o.TableTags,
		&t.AdjPercentBP, &t.StaffDiscount, &t.AdjMode, &t.RoundOff, &t.CashRound, &o.AdjReason, &o.AdjBy, &o.AdjApprovedBy, &o.AdjAt,
		&o.PayType, &o.PayChannelID, &o.PayCheck, &o.PayCheckNote, &o.OrderType, &o.DineSource,
		&o.BrandID, &o.BrandName, &o.BrandColor, &o.CreditPaid,
		&o.StoredPrincipalPaid, &o.StoredBonusPaid, &o.PlaceName, &o.PlaceID,
		&o.ShiftDay, &o.ShiftID, &o.ShiftName, &o.ShiftColor, &o.Kind, &noteTags,
		&svcStatus, &svcFrom, &svcTo, &svc.Guests, &svc.CheckedInAt, &svc.NoShowAt, &svc.CancelBy, &svc.CancelReason,
		&o.PackPaid, &o.PackPrincipalPaid, &o.PackDiscountPaid, &svc.Table, &svc.ClassID, &o.DetailsChangedAt, &o.CashTender, &o.TicketPrintedAt, &o.CustomerPhoneRaw, &o.ContactPin,
		&o.FailFault, &o.RedeliverAskedAt, &o.FailKept, &o.CreditWanted, &o.CreditVerifyID,
		&o.GroupCartID, &o.GroupPeople, &o.GroupRunID, &o.RunNo, &o.RunMode,
		&o.DeletedAt, &o.DeletedBy, &o.AwaitingPayer, &o.PayerCustomerID)
	if err != nil {
		return nil, err
	}
	if svcStatus != nil && svcFrom != nil && svcTo != nil {
		svc.Status, svc.StartsAt, svc.EndsAt = *svcStatus, *svcFrom, *svcTo
		o.Service = &svc
	}
	o.NoteTags = []LineNoteTag{}
	_ = json.Unmarshal(noteTags, &o.NoteTags)
	o.Due = max(0, t.Total-o.CreditPaid-o.PackPaid)
	// paid in advance, then dishes were added: only the difference is owed
	if o.PaymentStatus == "unpaid" && o.AmountReceived != nil {
		o.Due = max(0, o.Due-*o.AmountReceived)
	}
	o.DisplayStatus = DisplayStatus(o.AcceptanceStatus, o.FulfillmentStatus)
	// An accepted scheduled order that the kitchen has not started on yet.
	if o.DisplayStatus == "preparing" && o.ReleaseAt != nil && o.ReleaseAt.After(time.Now()) {
		o.DisplayStatus = "scheduled"
	}
	if o.Service != nil {
		// a service order's own status (docs/ORDER_KIND_DESIGN.md §5.1)
		o.DisplayStatus = "svc_" + o.Service.Status
	}
	return o, nil
}

// queryOrders loads orders matching a WHERE clause (on alias o), in the order
// it asks for, together with their items, delivery task and cash collection
// in three batched queries.
//
// Which orders is asked of the orders alone; orderCols, some 150 columns with
// 25 lookups in other tables, are read for the ids that came out. In one
// step PostgreSQL's estimate is every order the condition might meet times
// all those lookups: at a busy store past the cost where it compiles a query
// to machine code first, seconds of it for a list of 40
// (docs/PERFORMANCE_DESIGN.md P18).
func queryOrders(ctx context.Context, q Querier, where string, args ...any) ([]*Order, error) {
	rows, err := q.Query(ctx, `SELECT `+orderCols+` FROM unnest(ARRAY(SELECT o.id FROM orders o WHERE `+where+`))
		WITH ORDINALITY AS want(id, n) JOIN orders o ON o.id = want.id ORDER BY want.n`, args...)
	if err != nil {
		return nil, err
	}
	orders := []*Order{}
	byID := map[int64]*Order{}
	ids := []int64{}
	for rows.Next() {
		o, err := scanOrder(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		orders = append(orders, o)
		byID[o.ID] = o
		ids = append(ids, o.ID)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return orders, nil
	}

	rows, err = q.Query(ctx, `SELECT i.id, i.order_id, i.item_id, i.name, i.name_en, i.unit_price, i.qty, i.line_total,
		i.options, i.note, i.needs_prep, i.prep_status, i.station_id, i.station_name, b.seq, b.source, i.served_at,
		i.void_reason, i.basket_no, i.name_customer, i.note_tags, b.created_at, b.round_tags,
		COALESCE((SELECT u.display_name FROM users u WHERE u.id = b.placed_by), ''), i.rush_at,
		-- when the kitchen got it: an add-on of an order not in the kitchen
		-- yet (booked for later) from when the order is (review 5b80f72 B02-6)
		CASE WHEN o.service_type = 'dine_in' THEN COALESCE(b.decided_at, b.created_at)
			WHEN b.seq > 1 THEN GREATEST(COALESCE(b.decided_at, b.created_at), o.accepted_at, o.release_at)
			ELSE GREATEST(o.accepted_at, o.release_at) END,
		i.prep_started_at, COALESCE((SELECT u.display_name FROM users u WHERE u.id = i.prep_started_by), ''),
		i.ready_at, COALESCE((SELECT u.display_name FROM users u WHERE u.id = i.ready_by), ''),
		i.discount_share, i.service_share, i.tax_share, i.base_name, i.is_gift, i.gift_for, i.gift_value,
		i.line_kind, i.staff_id, COALESCE((SELECT st.name FROM service_staff st WHERE st.id = i.staff_id), ''),
		i.staff_chosen, i.guest_no, i.guest_name, i.resource_id,
		COALESCE((SELECT r.name FROM resources r WHERE r.id = i.resource_id), ''), i.resource_kind_id, i.starts_at,
		i.wait_from, i.wait_to, i.ends_at, COALESCE(i.svc_status, ''), i.started_at, i.finished_at, i.booked_unit, i.extends_id,
		i.level_id, i.tidy_to, COALESCE((SELECT u.display_name FROM users u WHERE u.id = i.sold_by), ''),
		COALESCE((SELECT c.name FROM pack_uses pu JOIN customer_packs c ON c.id = pu.pack_id
			WHERE pu.order_item_id = i.id AND pu.returned_at IS NULL), ''),
		COALESCE((SELECT pu.value FROM pack_uses pu WHERE pu.order_item_id = i.id AND pu.returned_at IS NULL), 0),
		i.timed_id, CASE WHEN i.line_kind = 'service' THEN COALESCE((SELECT m.book_shape FROM menu_items m WHERE m.id = i.item_id), '')
			ELSE '' END,
		i.staff2_id, COALESCE((SELECT st.name FROM service_staff st WHERE st.id = i.staff2_id), ''),
		COALESCE((SELECT m.code FROM menu_items m WHERE m.id = i.item_id), ''),
		CASE WHEN o.group_cart_id IS NULL THEN 0 ELSE 1 + (SELECT count(*) FROM group_cart_payers me JOIN group_cart_payers p
			ON p.cart_id = me.cart_id AND p.pos < me.pos WHERE me.cart_id = o.group_cart_id AND me.customer_id = i.added_by) END
		FROM order_items i JOIN order_batches b ON b.id = i.batch_id JOIN orders o ON o.id = i.order_id
		WHERE i.order_id = ANY($1) ORDER BY i.id`, ids)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var it OrderItem
		var orderID int64
		var opts, tags []byte
		var sv ServiceLine
		if err := rows.Scan(&it.ID, &orderID, &it.ItemID, &it.Name, &it.NameEn, &it.UnitPrice, &it.Qty,
			&it.LineTotal, &opts, &it.Note, &it.NeedsPrep, &it.PrepStatus, &it.StationID, &it.StationName,
			&it.BatchSeq, &it.BatchSource, &it.ServedAt, &it.VoidReason, &it.Basket, &it.NameTr, &tags,
			&it.BatchAt, &it.RoundTags, &it.BatchBy, &it.RushAt,
			&it.KitchenAt, &it.PrepStartedAt, &it.StartedBy, &it.ReadyAt, &it.ReadyBy,
			&it.DiscountShare, &it.ServiceShare, &it.TaxShare, &it.BaseName, &it.Gift, &it.GiftFor, &it.GiftValue,
			&it.LineKind, &sv.StaffID, &sv.StaffName, &sv.StaffChosen, &sv.Guest, &sv.GuestName, &sv.ResourceID,
			&sv.ResourceName, &sv.RoomKindID, &sv.StartsAt, &sv.WaitFrom, &sv.WaitTo, &sv.EndsAt, &sv.Status,
			&sv.StartedAt, &sv.FinishedAt, &sv.BookedUnit, &sv.ExtendsID, &sv.LevelID, &sv.TidyTo, &sv.SoldBy,
			&sv.PackName, &sv.PackValue, &sv.TimedID, &sv.Shape, &sv.Staff2ID, &sv.Staff2Name, &it.Code, &it.Who); err != nil {
			rows.Close()
			return nil, err
		}
		if it.LineKind != ItemGoods || sv.SoldBy != "" {
			it.Svc = &sv
		}
		it.Options, it.NoteTags = []LineOption{}, []LineNoteTag{}
		_ = json.Unmarshal(opts, &it.Options)
		_ = json.Unmarshal(tags, &it.NoteTags)
		byID[orderID].Items = append(byID[orderID].Items, it)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = q.Query(ctx, `SELECT t.id, t.order_id, t.rider_id, u.display_name, u.phone, t.assignment_version,
		t.status, t.fail_reason, t.assigned_at, t.picked_up_at, t.arrived_at, t.delivered_at, t.seen_at,
		(SELECT p.created_at FROM delivery_proofs p WHERE p.task_id = t.id), t.checked_at,
		COALESCE((SELECT f.amount FROM rider_floats f WHERE f.order_id = t.order_id AND f.rider_id = t.rider_id
			AND f.status = 'out' ORDER BY f.id DESC LIMIT 1), 0),
		t.wait_started_at, t.wait_minutes, b.fail_wait_minutes, t.calls, t.texts, t.fail_code, t.failed_at,
		COALESCE((SELECT x.display_name FROM users x WHERE x.id = t.failed_by), ''), t.photo_later,
		t.failed_at + make_interval(mins => b.fail_remind_minutes)
		FROM delivery_tasks t JOIN users u ON u.id = t.rider_id JOIN branches b ON b.id = t.branch_id
		WHERE t.order_id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var t DeliveryTask
		var orderID int64
		if err := rows.Scan(&t.ID, &orderID, &t.RiderID, &t.RiderName, &t.RiderPhone, &t.AssignmentVersion,
			&t.Status, &t.FailReason, &t.AssignedAt, &t.PickedUpAt, &t.ArrivedAt, &t.DeliveredAt, &t.SeenAt, &t.ProofAt,
			&t.CheckedAt, &t.Change, &t.WaitStartedAt, &t.WaitMinutes, &t.WaitFor, &t.Calls, &t.Texts, &t.FailCode,
			&t.FailedAt, &t.FailedBy, &t.PhotoLater, &t.RemindAt); err != nil {
			rows.Close()
			return nil, err
		}
		if staffContactsOff(ctx) {
			t.RiderPhone = ""
		}
		byID[orderID].Delivery = &t
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if err := loadCourierFails(ctx, q, orders); err != nil {
		return nil, err
	}
	if err := loadCouriers(ctx, q, byID, ids); err != nil {
		return nil, err
	}
	if err := loadSwaps(ctx, q, byID, ids); err != nil {
		return nil, err
	}
	if err := attachTrips(ctx, q, byID, ids); err != nil {
		return nil, err
	}
	if err := loadBatches(ctx, q, byID, ids); err != nil {
		return nil, err
	}
	if err := loadDiscounts(ctx, q, byID, ids); err != nil {
		return nil, err
	}
	if err := loadVoids(ctx, q, byID, ids); err != nil {
		return nil, err
	}
	for _, o := range orders {
		o.voidState()
	}
	if err := loadOverpaid(ctx, q, byID, ids); err != nil {
		return nil, err
	}
	if err := loadTips(ctx, q, byID, ids); err != nil {
		return nil, err
	}
	if err := loadParcelInfo(ctx, q, byID, ids); err != nil {
		return nil, err
	}
	if err := loadChanged(ctx, q, byID); err != nil {
		return nil, err
	}
	if err := loadCashDue(ctx, q, byID, ids); err != nil {
		return nil, err
	}
	if err := loadTenderChange(ctx, q, byID, ids); err != nil {
		return nil, err
	}
	if err := loadChangeRequests(ctx, q, byID, ids); err != nil {
		return nil, err
	}
	for _, o := range orders {
		if o.Parcel != nil {
			o.DisplayStatus = parcelDisplay(o)
		}
	}
	var platformIDs []int64
	for _, o := range orders {
		if o.OrderType == TypePlatform {
			platformIDs = append(platformIDs, o.ID)
		}
	}
	plat, err := platformInfo(ctx, q, platformIDs)
	if err != nil {
		return nil, err
	}
	for id, x := range plat {
		byID[id].Platform = x
		// the platform refunds the customer itself: nothing is refunded here by dish
		byID[id].RefundOpen = false
	}
	cash, err := queryCash(ctx, q, `c.order_id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	for _, c := range cash {
		byID[c.OrderID].Cash = c
	}
	for _, o := range orders {
		setAdjustOpen(o)
	}
	rows, err = q.Query(ctx, `SELECT order_id, `+aftersaleCols+` FROM order_aftersales WHERE order_id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var as Aftersale
		var orderID int64
		if err := rows.Scan(&orderID, &as.ID, &as.Reason, &as.Detail, &as.Status, &as.Reply, &as.CreatedAt, &as.HandledAt); err != nil {
			return nil, err
		}
		byID[orderID].Aftersale = &as
	}
	return orders, rows.Err()
}

func loadOrder(ctx context.Context, q Querier, id int64) (*Order, error) {
	orders, err := queryOrders(ctx, q, `o.id=$1`, id)
	if err != nil {
		return nil, err
	}
	if len(orders) == 0 {
		return nil, ErrNotFound
	}
	return orders[0], nil
}

// lockedOrder is the minimal row state read under FOR UPDATE by commands.
type lockedOrder struct {
	ID, BranchID                              int64
	ServiceType, Kind                         string
	Acceptance, Packing, Fulfillment, Payment string
	Version, ManifestVersion                  int
	Total                                     int64
}

// lockOrder takes the order row lock. Every command that touches an order,
// its items or its delivery task takes this lock first (fixed lock order).
func lockOrder(ctx context.Context, tx pgx.Tx, id int64) (*lockedOrder, error) {
	var o lockedOrder
	err := tx.QueryRow(ctx, `SELECT id, branch_id, service_type, acceptance_status, packing_status,
		fulfillment_status, payment_status, version, manifest_version, total, kind FROM orders WHERE id=$1 FOR UPDATE`, id).
		Scan(&o.ID, &o.BranchID, &o.ServiceType, &o.Acceptance, &o.Packing, &o.Fulfillment, &o.Payment,
			&o.Version, &o.ManifestVersion, &o.Total, &o.Kind)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return &o, err
}

func bump(ctx context.Context, tx pgx.Tx, id int64) error {
	_, err := tx.Exec(ctx, `UPDATE orders SET version = version + 1, updated_at = now() WHERE id=$1`, id)
	return err
}

// ---- placing an order ----

type PlaceOrderInput struct {
	QuoteID      string `json:"quote_id"`
	CustomerName string `json:"customer_name"`
	AddressLine  string `json:"address_line"`
	AddressUnit  string `json:"address_unit"`
	AddressNote  string `json:"address_note"`
	Note         string `json:"note"`
	// NoteTagIDs are the tags picked from the store's notes for the whole
	// order offered at checkout for this way of ordering (整单备注).
	NoteTagIDs []int64 `json:"note_tag_ids"`
	// UseCredit pays what it can from the customer's balance at the store
	// (docs/REFUND_BALANCE_DESIGN.md §5.2); CreditExpected is the amount the
	// checkout page showed: another amount means the balance changed.
	UseCredit      bool   `json:"use_credit"`
	CreditExpected *int64 `json:"credit_expected"`
	// CashTender is what the customer says they will pay the rider with
	// (docs/CASH_CHANGE_DESIGN.md §5.3, Q12): only their word, in no amount.
	CashTender *int64 `json:"cash_tender"`
	// ChangeTo is how they want the change of that note: cash (the rider
	// gives it back), credit (into their balance at the store) or notes (the
	// notes back, the rest into the balance); "" says nothing
	// (docs/CHANGE_TO_BALANCE_DESIGN.md §4.3).
	ChangeTo string `json:"change_to"`
	// PayAsk: a friend pays the order first (docs/PAY_FOR_ME_DESIGN.md DF3):
	// the store sees it once one did, and it is cancelled when none does in time
	PayAsk *PayAskIn `json:"pay_ask,omitempty"`
	// OwnSite: ordered on the store's own page, set by the server.
	OwnSite bool `json:"-"`
	// CameFrom is where the customer came from this visit (search, gbp,
	// social, direct), as the page saw it (docs/SEO_DESIGN.md §14); not money.
	CameFrom string `json:"came_from"`
	// CameAI is the AI assistant when CameFrom is ai (docs/GEO_DESIGN.md §5.1)
	CameAI string `json:"came_ai"`
}

// PlacedOrder is what a customer gets back for their order: its order
// number, never our running number (docs/ORDER_NO_DESIGN.md §5.2).
type PlacedOrder struct {
	OrderID     int64  `json:"-"`
	OrderNo     string `json:"order_no"`
	PublicNo    string `json:"public_no"`
	AccessToken string `json:"access_token"`
	// PayCode is the link a friend pays it by (PayAsk), /pay/<code>
	PayCode string `json:"pay_code,omitempty"`
}

type placedRecord struct {
	OrderID int64 `json:"order_id"`
}

// PlacedOrder finds the order that a request with this key made, if it got
// that far: a page whose order request was never answered asks here before
// it lets the customer order again.
func (a *App) PlacedOrder(ctx context.Context, slug, phone, idemKey string) (*PlacedOrder, error) {
	b, err := branchBySlug(ctx, a.DB, slug)
	if err != nil {
		return nil, err
	}
	var out PlacedOrder
	var nonce []byte
	err = a.DB.QueryRow(ctx, `SELECT o.id, o.order_no, o.public_no, o.token_nonce FROM idempotency_records r
		JOIN orders o ON o.id = (r.response->>'order_id')::bigint
		WHERE r.scope=$1 AND r.key=$2 AND r.response IS NOT NULL`,
		fmt.Sprintf("place-order:%d:%s", b.ID, phone), idemKey).Scan(&out.OrderID, &out.OrderNo, &out.PublicNo, &nonce)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	out.AccessToken = a.orderToken(nonce)
	out.PayCode, err = placedPayCode(ctx, a.DB, out.OrderID)
	return &out, err
}

// PlaceOrder turns a confirmed quote into an order. phone comes from the
// verified customer session. The idempotency key is mandatory: a retry with
// the same key returns the original order.
func (a *App) PlaceOrder(ctx context.Context, slug, phone, idemKey string, in PlaceOrderInput) (*PlacedOrder, error) {
	in.CustomerName = strings.TrimSpace(in.CustomerName)
	in.AddressLine = strings.TrimSpace(in.AddressLine)
	if idemKey == "" || len(idemKey) > 100 {
		return nil, ErrValidation("Idempotency-Key header is required")
	}
	if utf8.RuneCountInString(in.CustomerName) > 80 {
		return nil, ErrValidation("customer_name is too long")
	}
	// in characters, as the address book and the member's addresses count them: a Thai or Khmer
	// unit of 40 characters is 120 bytes
	if n := utf8.RuneCountInString; n(in.AddressLine) > 300 || n(in.AddressUnit) > 100 || n(in.AddressNote) > 300 || n(in.Note) > 300 {
		return nil, ErrValidation("text too long")
	}
	if in.PayAsk != nil {
		if err := in.PayAsk.clean(); err != nil {
			return nil, err
		}
		if err := a.payAskNoteOK(ctx, in.PayAsk.Note); err != nil {
			return nil, err
		}
	}

	var out PlacedOrder
	var remember []NoteEntry // what the customer wrote, once this call placed it
	var rememberAt int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		remember, rememberAt = nil, 0
		b, err := branchBySlug(ctx, tx, slug)
		if err != nil {
			return err
		}
		scope := fmt.Sprintf("place-order:%d:%s", b.ID, phone)
		var rec placedRecord
		// The key stands for what the customer meant to order (the page keeps
		// it for as long as the basket and the choices stay the same). The
		// price is asked again after a lost answer, and a balance the first
		// try spent is no longer offered: neither makes it another order.
		same := in
		same.QuoteID, same.UseCredit, same.CreditExpected = "", false, nil
		replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(same), &rec)
		if err != nil {
			return err
		}
		if replayed {
			var nonce []byte
			if err := tx.QueryRow(ctx, `SELECT order_no, public_no, token_nonce FROM orders WHERE id=$1`, rec.OrderID).
				Scan(&out.OrderNo, &out.PublicNo, &nonce); err != nil {
				return err
			}
			out.OrderID, out.AccessToken = rec.OrderID, a.orderToken(nonce)
			out.PayCode, err = placedPayCode(ctx, tx, rec.OrderID)
			return err
		}

		var payload []byte
		var expires time.Time
		var used *int64
		err = tx.QueryRow(ctx, `SELECT payload, expires_at, used_order_id FROM quotes
			WHERE id::text=$1 AND branch_id=$2 FOR UPDATE`, in.QuoteID, b.ID).Scan(&payload, &expires, &used)
		if isNoRows(err) {
			return Err(http.StatusNotFound, "QUOTE_NOT_FOUND", "quote not found")
		} else if err != nil {
			return err
		}
		if used != nil {
			return Err(http.StatusConflict, "QUOTE_USED", "this quote was already used for an order")
		}
		if time.Now().After(expires) {
			return Err(http.StatusConflict, "QUOTE_EXPIRED", "the quote expired, please review the amount again")
		}
		var quoted Quote
		if err := json.Unmarshal(payload, &quoted); err != nil {
			return err
		}
		// a quote from the mall is not used on the store's own page, nor the
		// other way round; an order of a 商家拼单 is one of the store's own
		// link wherever it was opened (SJ41)
		if quoted.Input.OwnSite != in.OwnSite && quoted.Input.GroupRun == 0 {
			return Err(http.StatusConflict, "QUOTE_EXPIRED", "the quote expired, please review the amount again")
		}
		// an order to a run's place goes to the place (SJ19)
		var run *runRow
		if id := quoted.Input.GroupRun; id != 0 {
			// the run stays as it is from here until the order is written
			// (holdRun): the order is of the run as it says it is
			if err := runLock(ctx, tx, id); err != nil {
				return err
			}
			if run, err = loadRun(ctx, tx, id, false); err != nil {
				return err
			}
			if err := runPlaceInput(run, &in); err != nil {
				return err
			}
		}
		// A saved address brings the name and the address with it.
		if quoted.Input.AddressID == nil || quoted.ServiceType != "delivery" {
			if in.CustomerName == "" {
				return ErrValidation("customer_name is required")
			}
			if quoted.ServiceType == "delivery" && in.AddressLine == "" {
				return ErrValidation("address_line is required for delivery")
			}
		}

		// The quote was for the brand whose page this is.
		br, err := brandBySlug(ctx, tx, b.ID, slug)
		if err != nil {
			return err
		}
		if quoted.Input.BrandID != br.ID {
			return Err(http.StatusConflict, "QUOTE_EXPIRED", "the quote expired, please review the amount again")
		}
		if b.OnlineOff { // turned off since the quote
			return errOnlineOff
		}
		// A store getting ready takes only the orders its owner tries.
		if err := a.forCustomers(b, quoted.Input.Try); err != nil {
			return err
		}
		// a group order's cart stays as it is from here until its order is written
		if id := quoted.Input.GroupCart; id != 0 {
			if _, err := loadGroupCart(ctx, tx, id, true); err == ErrNotFound {
				return errGOrderOver
			} else if err != nil {
				return err
			}
		}
		// Re-price against the live menu; anything that moved needs a new confirmation.
		a.forCustomer(b.forBrand(br))
		cur, err := computeQuote(ctx, tx, b, quoted.Input, phone)
		if err != nil {
			return err
		}
		if !sameQuote(&quoted, cur) {
			return ErrD(http.StatusConflict, "QUOTE_CHANGED", "prices or fees changed, please confirm the new amount",
				map[string]any{"totals": cur.Totals})
		}
		orderTags, err := pickOrderNotes(ctx, tx, b, cur.ServiceType, cur.Input.Lang, in.NoteTagIDs)
		if err != nil {
			return err
		}

		// a friend pays it first: may they, and until when it waits (DF3)
		var asker int64
		var payUntil *time.Time
		if in.PayAsk != nil {
			var until time.Time
			if asker, until, err = placePayAsk(ctx, tx, b, phone, &in, cur); err != nil {
				return err
			}
			payUntil = &until
		}

		typ := TypeMall
		if in.OwnSite || run != nil {
			typ = TypeWeb
		}
		no, err := nextOrderNo(ctx, tx, b, br, typ)
		if err != nil {
			return err
		}
		publicNo := no.Public
		nonce := randomBytes(16)
		token := a.orderToken(nonce)
		payMethod := "cod"
		if cur.ServiceType == "pickup" {
			payMethod = "pay_at_pickup"
		}
		t := cur.Totals
		// The pin is only meaningful where the server matched the zone from
		// it, or put it there itself: a run to one place goes to the run's
		// own (review d70f746 B01…-4: a store with a list of areas had
		// neither a route nor the place on the rider's map).
		var destLat, destLng *float64
		if cur.ServiceType == "delivery" && (b.ZoneMode == "map" || run != nil && run.mode == "drop") {
			destLat, destLng = cur.Input.Lat, cur.Input.Lng
		}
		// A saved address fills in who and where; the order keeps its own copy.
		var addressID *int64
		var contact Address
		var placeName, placeID string
		if ad := cur.address; ad != nil {
			addressID, contact = &ad.ID, *ad
			placeName, placeID = ad.placeOfLine(), ad.PlaceID
			contact.onlyAsked(b)
			in.CustomerName, in.AddressLine, in.AddressUnit, in.AddressNote = ad.ContactName, ad.line(), ad.Unit, ad.Note
			destLat, destLng = ad.Lat, ad.Lng
		}
		if run != nil && run.mode == "drop" {
			placeName = run.placeName
		}
		if err := moneyEvent(ctx, tx, "placed", 0, Actor{Type: "customer"}); err != nil {
			return err
		}
		var orderID int64
		var orderNo string
		err = tx.QueryRow(ctx, `INSERT INTO orders (merchant_id, branch_id, public_no, access_token_hash, token_nonce, service_type, customer_name, customer_phone, zone_id, zone_name,
			address_line, address_unit, address_note, note, currency, subtotal, packaging_fee, delivery_fee,
			service_charge, tax_amount, tax_inclusive, tax_rate_bp, discount, total, payment_method, accept_deadline,
			promotion_id, promotion_name, promotion_name_en, scheduled_for, release_at, dest_lat, dest_lng,
			zone_distance_m, address_id, contact_phone, contact_title, contact_wechat, contact_telegram,
			contact_line, contact_whatsapp, customer_lang, brand_id, place_name, place_id, awaiting_payer)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,
				now() + make_interval(mins => $26), NULLIF($27, 0), $28, $29,
				$30::timestamptz, $30::timestamptz - make_interval(mins => $31), $32, $33, $34, $35, $36, $37, $38, $39,
				$40, $41, $42, NULLIF($43, 0), $44, $45, $46)
			RETURNING id, order_no`,
			b.MerchantID, b.ID, publicNo, hashToken(token), nonce, cur.ServiceType, in.CustomerName,
			phone, cur.ZoneID, cur.ZoneName, in.AddressLine, in.AddressUnit, in.AddressNote, in.Note, b.Currency,
			t.Subtotal, t.PackagingFee, t.DeliveryFee, t.ServiceCharge, t.TaxAmount, t.TaxInclusive, t.TaxRateBP,
			t.Discount, t.Total, payMethod, b.AcceptTimeoutMinutes, t.PromotionID, t.PromotionName,
			t.PromotionNameEn, cur.ScheduledFor, b.PrepMinutes, destLat, destLng, cur.ZoneDistanceM,
			addressID, contact.Phone, contact.Title, contact.Wechat, contact.Telegram,
			contact.Line, contact.Whatsapp, langOrEmpty(cur.Input.Lang), cur.Input.BrandID, placeName, placeID,
			payUntil != nil).Scan(&orderID, &orderNo)
		if err != nil {
			return wrap("insert order", err)
		}
		if err := stampOrder(ctx, tx, orderID, no, ""); err != nil {
			return err
		}
		// its number in the run, and it waits for the deadline (SJ21, SJ23)
		if run != nil {
			if err := placeRun(ctx, tx, b, run, orderID); err != nil {
				return err
			}
		}
		if err := addOrderNoteTags(ctx, tx, orderID, orderTags); err != nil {
			return err
		}
		if from := cameFrom(in.CameFrom); from != "" {
			ai := ""
			if from == "ai" {
				ai = cameAI(in.CameAI)
			}
			if _, err := tx.Exec(ctx, `UPDATE orders SET came_from=$2, came_ai=$3 WHERE id=$1`, orderID, from, ai); err != nil {
				return wrap("came from", err)
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE orders o SET customer_id = c.id FROM customers c WHERE o.id=$1 AND c.phone=$2`,
			orderID, phone); err != nil {
			return wrap("link customer", err)
		}
		if err := touchCustomerSessions(ctx, tx, phone); err != nil {
			return wrap("extend session", err)
		}
		// a run paid first: a balance that covers the order pays it now,
		// without asking; nothing is paid at the door (SJ44)
		autoCredit := false
		if run != nil && run.pay == "first" {
			in.CashTender, in.ChangeTo = nil, ""
			if !in.UseCredit {
				have, _, err := storeCreditParts(ctx, tx, b.ID, phone, b.Currency)
				if err != nil {
					return err
				}
				if have >= t.Total {
					in.UseCredit, in.CreditExpected, autoCredit = true, nil, true
				}
			}
		}
		if in.UseCredit {
			var used int64
			var cust int64
			err := tx.QueryRow(ctx, `SELECT id FROM customers WHERE phone=$1`, phone).Scan(&cust)
			if err == nil {
				used, err = useCredit(ctx, tx, orderID, cust, t.Total, Actor{Type: "customer", ID: cust})
				// a balance frozen in part pays nothing by itself: the
				// order is paid by transfer instead
				var e *Error
				if autoCredit && errors.As(err, &e) && e.Code == "CREDIT_FROZEN" {
					err = nil
				}
			} else if isNoRows(err) {
				err = nil
			}
			if err != nil {
				return err
			}
			if in.CreditExpected != nil && *in.CreditExpected != used {
				return ErrD(http.StatusConflict, "CREDIT_CHANGED", "your store balance changed, please confirm again",
					map[string]any{"credit": used})
			}
		}
		if err := setCashTender(ctx, tx, orderID, in.CashTender); err != nil {
			return err
		}
		if err := setChangeTo(ctx, tx, orderID, in.ChangeTo); err != nil {
			return err
		}
		if addressID != nil {
			if _, err := tx.Exec(ctx, `UPDATE customer_addresses SET last_used_at=now() WHERE id=$1`, *addressID); err != nil {
				return wrap("address used", err)
			}
		}
		if t.PromotionID != 0 {
			if err := claimPromotion(ctx, tx, b.ID, t.PromotionID, orderID, phone, t.PromotionDiscount); err != nil {
				return err
			}
		}
		var batchID int64
		if err := tx.QueryRow(ctx, `INSERT INTO order_batches (order_id, seq) VALUES ($1, 1) RETURNING id`,
			orderID).Scan(&batchID); err != nil {
			return err
		}
		lineIDs := []int64{}
		for _, l := range cur.Lines {
			opts, _ := json.Marshal(l.Options)
			var lineID int64
			// added_by: in a group order, who added the line (HD2); no amount reads it
			if err := tx.QueryRow(ctx, `INSERT INTO order_items (order_id, branch_id, batch_id, item_id, name,
				name_en, unit_price, qty, line_total, options, note, needs_prep, basket_no, name_customer, note_tags, base_name, added_by)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,NULLIF($17::bigint, 0)) RETURNING id`, orderID, b.ID, batchID, l.ItemID, l.Name,
				l.NameEn, l.UnitPrice, l.Qty, l.LineTotal, opts, l.Note, l.NeedsPrep, max(1, l.Basket), l.NameTr,
				noteTagsJSON(l.NoteTags), l.BaseName, l.AddedBy).Scan(&lineID); err != nil {
				return wrap("insert order item", err)
			}
			lineIDs = append(lineIDs, lineID)
		}
		if err := markGifts(ctx, tx, cur.Lines, lineIDs); err != nil {
			return err
		}
		// what it takes from stock (docs/INVENTORY_DESIGN.md §7)
		if err := stockSell(ctx, tx, batchID, Actor{Type: "customer"}, false); err != nil {
			return err
		}
		if err := claimCoupons(ctx, tx, b, orderID, phone, cur, lineIDs); err != nil {
			return err
		}
		// a group order: its cart is this order's, and what each one owes is
		// read from the lines and shares just written (HD3–HD5)
		if id := cur.Input.GroupCart; id != 0 {
			if err := gorderPlaced(ctx, tx, id, orderID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE quotes SET used_order_id=$2 WHERE id::text=$1`, in.QuoteID, orderID); err != nil {
			return err
		}
		if err := audit(ctx, tx, b.ID, orderID, Actor{Type: "customer"}, "order.placed",
			map[string]any{"total": t.Total, "service_type": cur.ServiceType}); err != nil {
			return err
		}
		if err := idemSave(ctx, tx, scope, idemKey, placedRecord{OrderID: orderID}); err != nil {
			return err
		}
		payCode := ""
		if payUntil != nil {
			if payCode, err = writePayAsk(ctx, tx, orderID, b.ID, asker, *in.PayAsk, payUntil); err != nil {
				return err
			}
		}
		out = PlacedOrder{OrderID: orderID, OrderNo: orderNo, PublicNo: publicNo, AccessToken: token, PayCode: payCode}
		remember, rememberAt = append(lineNotes(cur.Input.Items), NoteEntry{Field: MemOrder, Text: in.Note}), b.ID
		return notify(ctx, tx, Event{BranchID: b.ID, OrderID: orderID})
	})
	if err != nil {
		return nil, wrap("place order", err)
	}
	// what the customer wrote, for them to tap next time (常用备注,
	// docs/NOTE_MEMORY_DESIGN.md): the account the order went to
	if rememberAt != 0 {
		var cust *int64
		if err := a.DB.QueryRow(ctx, `SELECT customer_id FROM orders WHERE id=$1`, out.OrderID).Scan(&cust); err == nil && cust != nil {
			a.RememberNotes(ctx, NoteOwnerCustomer, *cust, rememberAt, remember)
		}
	}
	return &out, nil
}

// OrderByToken resolves a customer's access token to the order.
func (a *App) OrderByToken(ctx context.Context, token string) (*Order, error) {
	orders, err := queryOrders(ctx, a.DB, `o.access_token_hash=$1`, hashToken(token))
	if err != nil {
		return nil, err
	}
	if len(orders) == 0 {
		return nil, ErrNotFound
	}
	o := orders[0]
	if o.Gift, err = orderGift(ctx, a.DB, o.ID); err != nil {
		return nil, err
	}
	return o, nil
}

// closeOrder is shared by reject, cancel and timeout: it releases stock, marks
// items and the delivery task cancelled and records the reason.
func (a *App) closeOrder(ctx context.Context, tx pgx.Tx, o *lockedOrder, status, reason string, actor Actor) error {
	// no friend is asked to pay it any more (docs/PAY_FOR_ME_DESIGN.md)
	if err := payAskClosed(ctx, tx, o.ID, reason); err != nil {
		return err
	}
	// an outside courier on the way with it that handed over the money as
	// it left has it back (docs/DISPATCH_DESIGN.md §26): closed as an order
	// not paid
	var paidBack bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM courier_jobs WHERE order_id=$1 AND status='active' AND paid_in)`,
		o.ID).Scan(&paidBack); err != nil {
		return err
	}
	if paidBack {
		if err := courierPaysBack(ctx, tx, o.ID, actor); err != nil {
			return err
		}
		o.Payment = "unpaid"
		if err := tx.QueryRow(ctx, `SELECT total FROM orders WHERE id=$1`, o.ID).Scan(&o.Total); err != nil {
			return err
		}
	}
	if err := stockGiveBackOrder(ctx, tx, o.ID, actor); err != nil {
		return err
	}
	if err := releasePromotion(ctx, tx, o.ID); err != nil {
		return err
	}
	if err := releaseCoupons(ctx, tx, o.ID); err != nil {
		return err
	}
	// a store balance it was paid from gets everything back
	if err := giveCreditBack(ctx, tx, o.ID, o.Total, actor, "order "+status); err != nil {
		return err
	}
	if err := a.endPendingAddons(ctx, tx, o.ID, "cancelled"); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE order_items SET prep_status='cancelled' WHERE order_id=$1`, o.ID); err != nil {
		return err
	}
	// a rider given it, still at the store with it, hands its change back
	// (PS9); one on the road hands it in with what they hold
	var waiting int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT rider_id FROM delivery_tasks WHERE order_id=$1 AND status='assigned'), 0)`,
		o.ID).Scan(&waiting); err != nil {
		return err
	}
	if waiting != 0 {
		if err := changeBackTx(ctx, tx, o.ID, waiting, "cancelled", actor); err != nil {
			return err
		}
	}
	riders := []int64{}
	var riderID int64
	err := tx.QueryRow(ctx, `UPDATE delivery_tasks SET status='cancelled' WHERE order_id=$1
		AND status IN ('assigned','picked_up','arrived') RETURNING rider_id`, o.ID).Scan(&riderID)
	if err == nil {
		riders = append(riders, riderID)
		if err := tripDrop(ctx, tx, o.ID, "removed", ""); err != nil {
			return err
		}
		if err := a.pushRider(ctx, tx, riderID, o.ID, "cancelled"); err != nil {
			return err
		}
		// closed on the road: a change of rider going for it is called off
		if err := a.swapLeftTx(ctx, tx, o.ID, riderID, actor); err != nil {
			return err
		}
	} else if !isNoRows(err) {
		return err
	}
	// an outside courier booked for it or on the way with it is called off
	// with it: its fee stays as typed (PS5, review 4985cb9 C-5)
	var by *int64
	if actor.Type == "staff" && actor.ID != 0 {
		by = &actor.ID
	}
	if _, err := tx.Exec(ctx, `UPDATE orders SET acceptance_status=$2, close_reason=$3, closed_at=now(), awaiting_payer=false,
		version=version+1, manifest_version=manifest_version+1, updated_at=now() WHERE id=$1`,
		o.ID, status, reason); err != nil {
		return err
	}
	courier, err := courierOffTx(ctx, tx, o.ID, by)
	if err != nil {
		return err
	}
	detail := map[string]any{"reason": reason, "from": o.Acceptance}
	if courier {
		detail["courier_cancelled"] = true
	}
	if paidBack {
		detail["courier_paid_back"] = true
	}
	if err := audit(ctx, tx, o.BranchID, o.ID, actor, "order."+status, detail); err != nil {
		return err
	}
	if actor.Type != "customer" {
		event := status
		if reason == payAskExpiredWhy {
			event = "pay_ask_expired"
		}
		if err := a.notifyCustomer(ctx, tx, o.ID, event); err != nil {
			return err
		}
	}
	// a friend who paid it has their money back (DF12)
	if err := a.payerTold(ctx, tx, o.ID, "pay_ask_closed"); err != nil {
		return err
	}
	return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID, RiderIDs: riders})
}

// CustomerCancel lets the customer cancel while the order is still pending.
func (a *App) CustomerCancel(ctx context.Context, token string) (*Order, error) {
	var id int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT id FROM orders WHERE access_token_hash=$1`, hashToken(token)).Scan(&id); err != nil {
			if isNoRows(err) {
				return ErrNotFound
			}
			return err
		}
		o, err := lockOrder(ctx, tx, id)
		if err != nil {
			return err
		}
		if o.Acceptance == "cancelled" {
			return nil // already cancelled: idempotent
		}
		if o.Acceptance != "pending" {
			return ErrInvalidState("the store already accepted this order, please contact the store")
		}
		// not while a friend is paying it: they may have sent the money
		if err := payAskMayCancel(ctx, tx, id); err != nil {
			return err
		}
		return a.closeOrder(ctx, tx, o, "cancelled", "customer_cancelled", Actor{Type: "customer"})
	})
	if err != nil {
		return nil, wrap("customer cancel", err)
	}
	return loadOrder(ctx, a.DB, id)
}
