package quality

import "testing"

func TestServiceItem(t *testing.T) {
	junk := []string{"Repair Invoice: #10415", "Gift Card", "Shipping Insurance", "Order #5521", "Price Difference", "Custom Payment Link"}
	for _, n := range junk {
		if Assess(n, "rx", 5).OK {
			t.Errorf("%q passed the gate", n)
		}
	}
	real := []string{"Futaba R3008SB Receiver", "T-Motor F60 Pro V 2207 1950KV", "RadioMaster ER8 ELRS Receiver"}
	for _, n := range real {
		if ServiceItem(n) {
			t.Errorf("%q flagged as a service item", n)
		}
	}
}
