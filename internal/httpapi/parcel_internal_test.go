package httpapi

import (
	"slices"
	"testing"
)

// Marking a quote paid, checking a transfer and cancelling a shipment move
// money: a warehouse or pickup point post alone does not do them
// (docs/SECURITY_REVIEW_NEW_MODULES.md R13).
func TestParcelMoneyIsTheBackOffices(t *testing.T) {
	for _, p := range [][]string{pParcelPay, pParcelCancel} {
		if slices.Contains(p, needWarehouse) || slices.Contains(p, needPoint) || len(p) == 0 {
			t.Fatalf("a post may move money: %v", p)
		}
	}
}
