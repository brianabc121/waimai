package app

import "slices"

// Orders are of two kinds (docs/ORDER_KIND_DESIGN.md §4): a goods order is
// what a cart becomes (delivered, picked up or eaten at a table, made in the
// kitchen); a service order is an appointment, made when it is booked
// (served by a person, at the store or at the customer's home). An order's
// kind never changes (rule K1; the database refuses it).
const (
	KindGoods   = "goods"
	KindService = "service"
)

// The ways a store can sell (branches.service_modes), in two groups
// (§9): goods, and services. "hire" is a merchant that only hires.
var (
	goodsModes   = []string{"delivery", "pickup", "dine_in"}
	serviceModes = []string{"visit", "home"}
)

// isService says an order delivered this way is a service order: served at
// the store (visit) or at the customer's home (home).
func isService(serviceType string) bool { return serviceType == "visit" || serviceType == "home" }

// orderKindOf is the kind of an order delivered this way: an order served
// at the store (visit) or at the customer's home is a service order.
func orderKindOf(serviceType string) string {
	if isService(serviceType) {
		return KindService
	}
	return KindGoods
}

// promoScope is the set of promotions an order delivered this way takes
// (rule K2): service orders only service promotions, table bills only
// dine-in ones, delivery and pickup orders the delivery ones.
func promoScope(serviceType string) string {
	switch {
	case orderKindOf(serviceType) == KindService:
		return "service"
	case serviceType == "dine_in":
		return "dine_in"
	}
	return "delivery"
}

// SellsGoods says the store sells goods. A store that never said how it
// sells (made before the sign-up asked) sells goods.
func (b *Branch) SellsGoods() bool {
	if len(b.ServiceModes) == 0 {
		return true
	}
	for _, m := range b.ServiceModes {
		if slices.Contains(goodsModes, m) {
			return true
		}
	}
	return false
}

// SellsServices says the store sells services.
func (b *Branch) SellsServices() bool {
	for _, m := range b.ServiceModes {
		if slices.Contains(serviceModes, m) {
			return true
		}
	}
	return false
}

// SellsHome says the store serves at customers' homes (上门服务,
// docs/SERVICE_DESIGN.md §5.9).
func (b *Branch) SellsHome() bool { return slices.Contains(b.ServiceModes, "home") }

// SellsVisit says the store serves at the store.
func (b *Branch) SellsVisit() bool { return slices.Contains(b.ServiceModes, "visit") }

// cleanModes checks the ways a store sells and puts them in their order:
// the goods ones, then the service ones. At least one is needed.
func cleanModes(modes []string) ([]string, error) {
	want := map[string]bool{}
	for _, m := range modes {
		if !slices.Contains(goodsModes, m) && !slices.Contains(serviceModes, m) {
			return nil, ErrValidation("modes are delivery, pickup, dine_in, visit and home")
		}
		want[m] = true
	}
	out := []string{}
	for _, m := range append(append([]string{}, goodsModes...), serviceModes...) {
		if want[m] {
			out = append(out, m)
		}
	}
	if len(out) == 0 {
		return nil, ErrValidation("choose at least one way of selling")
	}
	return out, nil
}
