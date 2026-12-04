package app

import "slices"

// Orders are of three kinds (docs/ORDER_KIND_DESIGN.md §4): a goods order is
// what a cart becomes (delivered, picked up or eaten at a table, made in the
// kitchen); a service order is an appointment, made when it is booked
// (served by a person, at the store or at the customer's home); a parcel
// order is a consolidated shipment from the store's warehouse in China
// (docs/PARCEL_DESIGN.md), made when the customer asks for packing. An
// order's kind never changes (rule K1; the database refuses it).
const (
	KindGoods   = "goods"
	KindService = "service"
	KindParcel  = "parcel"
)

// The ways a store can sell (branches.service_modes), in three groups
// (§9): goods, services and parcels. "hire" is a merchant that only hires.
var (
	goodsModes   = []string{"delivery", "pickup", "dine_in"}
	serviceModes = []string{"visit", "home"}
	parcelModes  = []string{"parcel"}
)

// How promotions and coupons see a parcel order (rule JY10): fetched at a
// pickup point, or brought to the door (where free delivery is the fee for
// bringing it).
const (
	promoParcel     = "parcel"
	promoParcelHome = "parcel_home"
)

// promoService is the way an order is delivered as promotions and coupons
// see it: its service type, or for a parcel order one of the two above.
func promoService(kind, serviceType string) string {
	if kind != KindParcel {
		return serviceType
	}
	if serviceType == "delivery" {
		return promoParcelHome
	}
	return promoParcel
}

// isService says an order delivered this way is a service order: served at
// the store (visit) or at the customer's home (home).
func isService(serviceType string) bool { return serviceType == "visit" || serviceType == "home" }

// orderKindOf is the kind of an order delivered this way (as promoService
// says it): an order served at the store (visit) or at the customer's home
// is a service order, a parcel shipment a parcel order.
func orderKindOf(serviceType string) string {
	switch {
	case isService(serviceType):
		return KindService
	case serviceType == promoParcel || serviceType == promoParcelHome:
		return KindParcel
	}
	return KindGoods
}

// promoScope is the set of promotions an order delivered this way takes
// (rule K2): service orders only service promotions, parcel orders only
// parcel ones (JY10), table bills only dine-in ones, delivery and pickup
// orders the delivery ones.
func promoScope(serviceType string) string {
	switch {
	case orderKindOf(serviceType) == KindService:
		return "service"
	case orderKindOf(serviceType) == KindParcel:
		return "parcel"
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

// SellsParcel says the store sends parcels (集运, docs/PARCEL_DESIGN.md §5.1).
func (b *Branch) SellsParcel() bool { return slices.Contains(b.ServiceModes, "parcel") }

// cleanModes checks the ways a store sells and puts them in their order:
// the goods ones, the service ones, then parcels. At least one is needed.
func cleanModes(modes []string) ([]string, error) {
	want := map[string]bool{}
	for _, m := range modes {
		if !slices.Contains(goodsModes, m) && !slices.Contains(serviceModes, m) && !slices.Contains(parcelModes, m) {
			return nil, ErrValidation("modes are delivery, pickup, dine_in, visit, home and parcel")
		}
		want[m] = true
	}
	out := []string{}
	for _, m := range slices.Concat(goodsModes, serviceModes, parcelModes) {
		if want[m] {
			out = append(out, m)
		}
	}
	if len(out) == 0 {
		return nil, ErrValidation("choose at least one way of selling")
	}
	return out, nil
}
