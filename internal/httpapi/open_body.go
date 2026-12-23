package httpapi

import (
	"encoding/json"
	"reflect"
	"strings"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// A write's body for openapi.json, read off the struct its handler binds
// (docs/OPEN_API_DESIGN.md §6.9; 评估 96a6f25 第 3 批): the forms with many
// fields (an item, a promotion, a coupon batch, a manual order, the stock
// documents) said "as the back office's form sends it" and nothing else.
// Read off the struct, the description cannot fall behind the handler.

var (
	timeType = reflect.TypeOf(time.Time{})
	rawType  = reflect.TypeOf(json.RawMessage{})
)

// openBodyOf is the schema of a body bound into v's type. notes say what a
// field is for, by where it is ("items[].qty"); a place in drop is left
// out with everything under it (what the stable API refuses there).
// required are the top fields a body must have.
func openBodyOf(v any, notes map[string]string, drop []string, required ...string) map[string]any {
	out := bodySpec(reflect.TypeOf(v), "", "", notes, drop, 0)
	if len(required) > 0 {
		out["required"] = required
	}
	return out
}

// bodyID says a number under this name is an id: the stable API takes and
// gives ids as strings (openNumberIDs).
func bodyID(name string) bool {
	return name == "id" || name == "to_branch" || strings.HasSuffix(name, "_id")
}

func bodySpec(t reflect.Type, at, name string, notes map[string]string, drop []string, depth int) map[string]any {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	out := map[string]any{}
	if n := notes[at]; n != "" {
		out["description"] = n
	}
	switch {
	case t == timeType:
		out["type"], out["format"] = "string", "date-time"
		return out
	case t == rawType || depth > 8:
		return out
	}
	switch t.Kind() {
	case reflect.String:
		out["type"] = "string"
	case reflect.Bool:
		out["type"] = "boolean"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		out["type"] = "integer"
		if bodyID(name) {
			out["type"] = "string"
		}
	case reflect.Float32, reflect.Float64:
		out["type"] = "number"
	case reflect.Slice, reflect.Array:
		if t.Elem().Kind() == reflect.Uint8 {
			out["type"] = "string"
			break
		}
		// the ids of name_ids are ids too
		out["type"], out["items"] = "array", bodySpec(t.Elem(), at+"[]", strings.TrimSuffix(name, "s"), notes, drop, depth+1)
	case reflect.Map:
		out["type"], out["additionalProperties"] = "object", bodySpec(t.Elem(), at+"{}", "", notes, drop, depth+1)
	case reflect.Struct:
		props := map[string]any{}
		bodyFields(t, at, props, notes, drop, depth)
		out["type"], out["properties"] = "object", props
	}
	return out
}

// bodyFields adds a struct's fields as the JSON decoder names them: the
// json tag, a struct inside without one as its own fields.
func bodyFields(t reflect.Type, at string, props map[string]any, notes map[string]string, drop []string, depth int) {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		tag, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		ft := f.Type
		for ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}
		switch {
		case tag == "-":
			continue
		case f.Anonymous && tag == "" && ft.Kind() == reflect.Struct:
			bodyFields(ft, at, props, notes, drop, depth)
			continue
		case !f.IsExported():
			continue
		case tag == "":
			tag = f.Name
		}
		place := tag
		if at != "" {
			place = at + "." + tag
		}
		dropped := false
		for _, d := range drop {
			dropped = dropped || d == place
		}
		if !dropped {
			props[tag] = bodySpec(f.Type, place, tag, notes, drop, depth+1)
		}
	}
}

// The bodies of the writes that take a whole form. A note says what a
// field is for where its name does not; money is whole cents of the
// store's currency, an id a string, a quantity of stock thousandths of
// its unit. The example is a body the tests send (with ids of its own):
// the developers' page shows it and puts it in the code to copy.

// openItemBody is POST and PUT /stores/{store}/items.
func openItemBody() map[string]any {
	out := openBodyOf(app.ItemInput{}, map[string]string{
		"category_id":                    "the category it is listed in",
		"code":                           "the store's own code for it: at most 12 characters, no spaces",
		"price":                          "in cents; not negative",
		"image_url":                      "an https:// link, or a picture uploaded here",
		"photos":                         "more pictures for the item's page, after the main one: at most 8",
		"details":                        "the longer text on the item's page: at most 2000 characters",
		"published":                      "on sale",
		"delivery_available":             "offered for delivery",
		"pickup_available":               "offered for pickup",
		"dine_in_available":              "offered at the table; left out keeps it as it is (offered, for a new item)",
		"station_id":                     "the kitchen station that makes it",
		"groups":                         "the item's own option groups (sizes, toppings); the groups of its templates follow the templates",
		"groups[].min_select":            "how many of its options an order must pick",
		"groups[].max_select":            "how many of its options an order may pick",
		"groups[].options[].price_delta": "added to the price, in cents",
		"template_ids":                   "the option templates the item uses, in order; left out keeps them",
		"template_overrides":             "what this item changes of its templates' choices: its own price, or a choice left off; left out keeps them",
		"platform_prices":                "prices set by hand on delivery platforms, by the platform's id; a platform left out takes the store price with its markup; left out keeps them",
		"service":                        "makes the item a service: its length, its levels' prices, who does it and the rooms it takes; left out the item is goods",
	}, nil, "name")
	out["description"] = "An item as the back office's form holds it. PUT replaces the item: a field left out is saved empty (false, 0), but for the ones that say left out keeps them."
	out["example"] = map[string]any{"category_id": "12", "name": "Fries", "price": 8000, "published": true,
		"delivery_available": true, "pickup_available": true}
	return out
}

// openPromotionBody is POST and PUT /stores/{store}/promotions.
func openPromotionBody() map[string]any {
	out := openBodyOf(app.PromotionInput{}, map[string]string{
		"scope":            "delivery (delivery and pickup; when left out), dine_in, service or parcel. Set when the promotion is made and never changed",
		"kind":             "amount_off, percent_off, free_delivery (off the whole order); dish_percent, dish_second (the second one for less), dish_limit_order, dish_limit_day (how many an order or a customer a day may buy), dish_gift (off the items in item_ids)",
		"threshold":        "the least an order must come to, in cents",
		"value":            "what it gives: cents off for amount_off; hundredths of a percent (1500 is 15%) for percent_off, dish_percent and dish_second",
		"max_discount":     "percent_off: the most it takes off, in cents",
		"applies_delivery": "scope delivery: for delivery orders",
		"applies_pickup":   "scope delivery: for pickup orders",
		"starts_at":        "from when; left out from now",
		"ends_at":          "until when; left out until it is ended",
		"daily_start":      "the hours of the day it runs, HH:MM in the store's time; the same as daily_end is all day",
		"daily_end":        "see daily_start; before daily_start it runs past midnight",
		"total_quota":      "how many orders may use it in all; left out no limit",
		"per_phone_limit":  "how many orders one customer may use it on; left out no limit",
		"item_ids":         "the items of a promotion on items (the dish_ kinds)",
		"brand_ids":        "the brands it is for; none is the store's main brand",
		"gift_item_id":     "dish_gift: the item given",
		"parcel_lines":     "scope parcel: the lines it is for; none is every line",
	}, nil, "name", "kind")
	out["description"] = "A promotion as the back office's form holds it. It is made as a draft: start it with POST …/promotions/{promotion}/status."
	out["example"] = map[string]any{"name": "满100减15", "kind": "amount_off", "threshold": 10000, "value": 1500,
		"applies_delivery": true, "applies_pickup": true}
	return out
}

// openBatchBody is POST and PUT /stores/{store}/coupon-batches: what a
// store's own batch takes of the form (the rest is the platform's).
func openBatchBody() map[string]any {
	out := openBodyOf(app.CouponBatchInput{}, map[string]string{
		"kind":         "store_free (an amount off), store_threshold (an amount off from a spend up) or store_delivery (off the delivery fee)",
		"value":        "the amount off, in cents",
		"threshold":    "store_threshold: the least an order must come to, in cents",
		"valid_days":   "how many days a coupon lasts from the day it is claimed: 1 to 365",
		"total_quota":  "how many coupons there are in all; left out no limit",
		"per_customer": "how many one customer may claim; left out no limit",
		"brand_id":     "the brand whose coupons these are; left out the store's main brand. Set when the batch is made",
		"order_kinds":  "the orders the coupons are for: goods, service, parcel; none is goods",
	}, []string{"budget", "currency", "source", "scope", "scope_branch_ids", "country_code", "province"}, "name", "kind", "valid_days")
	out["description"] = "A batch of coupons customers claim at the store, as the back office's form holds it."
	out["example"] = map[string]any{"name": "新客 5 元", "kind": "store_free", "value": 500, "valid_days": 7, "per_customer": 1}
	return out
}

// openManualBody is POST /stores/{store}/manual-orders and its quote.
func openManualBody() map[string]any {
	out := openBodyOf(app.StaffOrderInput{}, map[string]string{
		"brand_id":             "the brand it is placed under; left out the store's main brand",
		"member":               "the customer: by their member number (no), or by phone, which finds the member or makes one",
		"member.no":            "the member's number at the store",
		"member.source":        "where the customer wrote from: wechat, whatsapp, phone and so on",
		"member.address_line":  "a delivery: the street address",
		"member.address_unit":  "the unit, floor or room",
		"member.address_note":  "how to find it",
		"member.lat":           "the pin, when the caller has one",
		"member.lng":           "the pin, when the caller has one",
		"service_type":         "delivery or pickup",
		"zone_id":              "the delivery area, for a store that picks areas from a list",
		"items":                "what is ordered",
		"items[].item_id":      "the item, as the catalog names it",
		"items[].option_ids":   "the options picked, by their ids in the catalog",
		"items[].note_tag_ids": "notes picked from the item's list",
		"scheduled_for":        "when it is wanted; left out as soon as it can be",
		"delivery_fee":         "replaces the area's delivery fee, in cents",
		"note":                 "the customer's note, at most 300 characters",
		"note_tag_ids":         "notes for the whole order picked from the store's list",
		"staff_note":           "a note for the store's own eyes, at most 300 characters",
		"accept":               "accept the order at once, as taken by the store itself",
		"force_stock":          "sell what its stock says is sold out all the same; needs the permission to",
		"adjust":               "a discount at checkout. It moves money: needs checkout.discount and 动钱 on the key, and counts against the key's daily cap",
		"adjust.percent_bp":    "a percentage off, in hundredths of a percent",
		"adjust.mode":          "round (round the total down) or set_total (the total becomes amount)",
		"adjust.amount":        "set_total: the total to charge, in cents",
		"adjust.reason":        "why, kept with the order",
		"pay":                  "the customer has paid online already; left out they pay at the door or the counter",
		"pay.type":             "online",
		"pay.channel_id":       "which of the store's online ways",
		"expected_total":       "the total you saw on the quote, in cents: another total answers 409 and nothing is placed",
		"cash_tender":          "a delivery paid at the door: the cash the customer says they will hand over, in cents",
		"change_to":            "how they want the change of it: cash, credit (into their balance at the store) or notes (the notes back, the coins into the balance)",
		"credit":               "pay it from the customer's balance at the store, as much as it holds, the rest at the door or counter. It moves money: needs 动钱 on the key. By a code texted to the customer (id and code), their pay code (pay_code) or their standing yes (auto)",
		"credit_expected":      "what you saw the balance would pay, in cents",
		"credit_later":         "place it with the balance to pay once the customer says yes themselves; moves no money now",
		"credit_plan":          "a quote only: how the balance is meant to pay, so the quote says what is left to collect",
	}, nil, "items")
	out["description"] = "An order the store takes for a customer, as the order desk sends it. The quote takes the same body and places nothing."
	out["example"] = map[string]any{"service_type": "pickup", "accept": true,
		"member": map[string]any{"name": "Ben", "phone": "+639171234567", "source": "wechat"},
		"items":  []map[string]any{{"item_id": "1024", "qty": 1}}}
	return out
}

// openReceiptBody is POST /stores/{store}/stock/receipts: paying on the
// spot and a staff member's purchase move money and are refused here.
func openReceiptBody() map[string]any {
	out := openBodyOf(app.ReceiptInput{}, map[string]string{
		"supplier_id":           "the supplier; or supplier_name for one not on the list",
		"order_id":              "the purchase order these goods are of, if any",
		"fee":                   "delivery or other fees on the note, in cents",
		"photo_ids":             "photos of the delivery note, uploaded before",
		"lines":                 "what came",
		"lines[].unit_id":       "the unit the quantity is in; left out the stock item's own",
		"lines[].unit_qty":      "how much came, in thousandths of the unit",
		"lines[].price":         "the price of one unit, in cents",
		"lines[].amount":        "the line's amount in cents, when the note says it; left out it is price × quantity",
		"lines[].order_line":    "the line of the purchase order it answers",
		"lines[].rejected":      "how much was refused at the door, in thousandths of the unit",
		"lines[].reject_reason": "why it was refused",
		"lines[].short":         "against an order: how much less came than was still to come, in thousandths of the unit",
		"lines[].expires_on":    "a stock item kept by its expiry: the date on the goods (YYYY-MM-DD)",
		"lines[].made_on":       "or the day they were made; neither: today plus its shelf days",
		"lines[].gift":          "given for nothing: the line is at 0",
		"lines[].invoice_name":  "the line's name on the supplier's note, remembered for the next one",
		"close_order":           "what is still to come of the order will not come: the order is closed",
		"template_id":           "the template it was made from",
		"note_no":               "the number on the supplier's note",
		"adjust":                "a discount (negative) or tax (positive) on the whole note, in cents, shared into the lines",
		"dup_ok":                "take in another note of a number taken in already: an owner or manager says so",
		"skipped":               "lines of the note not taken in, there being no stock item for them yet",
	}, []string{"pay", "staff_request_id"}, "lines")
	out["description"] = "Goods received into stock, as the stock page sends it. Paying the supplier on the spot (pay) and a staff member's purchase (staff_request_id) move money: they answer 403 KEY_NOT_ALLOWED here."
	out["example"] = map[string]any{"supplier_name": "Fresh Milk Co.",
		"lines": []map[string]any{{"stock_item_id": "88", "unit_qty": 10000, "price": 9500}}}
	return out
}

// openWasteBody is POST /stores/{store}/stock/wastes.
func openWasteBody() map[string]any {
	out := openBodyOf(app.WasteInput{}, map[string]string{
		"reason_id":        "why, from the store's list of reasons",
		"lines":            "the stock written off; or item_id with portions, for a made item",
		"lines[].unit_id":  "the unit the quantity is in; left out the stock item's own",
		"lines[].unit_qty": "how much, in thousandths of the unit",
		"lines[].batch_id": "a stock item kept by its expiry: the batch it goes out of first",
		"item_id":          "a made item thrown away: its recipe's stock is written off",
		"choice_ids":       "the choices it was made with",
		"portions":         "how many of the item",
		"photo_ids":        "photos, uploaded before",
		"template_id":      "the template it was made from",
	}, nil, "reason_id")
	out["description"] = "Stock written off, as the stock page sends it. Over the store's line it waits for a manager (status waiting)."
	out["example"] = map[string]any{"reason_id": "3", "lines": []map[string]any{{"stock_item_id": "88", "unit_qty": 500}}}
	return out
}

// openTransferBody is POST /stores/{store}/stock/transfers.
func openTransferBody() map[string]any {
	out := openBodyOf(app.TransferInput{}, map[string]string{
		"to_branch":        "the store it goes to: another store of the merchant",
		"lines":            "what is sent",
		"lines[].unit_id":  "the unit the quantity is in; left out the stock item's own",
		"lines[].unit_qty": "how much, in thousandths of the unit",
		"template_id":      "the template it was made from",
	}, nil, "to_branch", "lines")
	out["description"] = "Stock sent to another store of the merchant, as the stock page sends it."
	out["example"] = map[string]any{"to_branch": "1002", "lines": []map[string]any{{"stock_item_id": "88", "unit_qty": 2000}}}
	return out
}

// openTransferReceiveBody is POST …/stock/transfers/{transfer}/receive.
func openTransferReceiveBody() map[string]any {
	out := openBodyOf(app.TransferReceiveInput{}, map[string]string{
		"lines":           "what came of each line; a line not named came as it was sent",
		"lines[].line_id": "the transfer's line",
		"lines[].got":     "how much came, in thousandths of the line's unit",
		"loss_by":         "who bears what did not come: from (the store that sent it; when left out) or to",
		"photo_ids":       "photos of what came, uploaded before: one at least when anything came short",
	}, nil)
	out["description"] = "A transfer taken in at the store it was sent to."
	out["example"] = map[string]any{"lines": []map[string]any{{"line_id": "5", "got": 2000}}}
	return out
}
