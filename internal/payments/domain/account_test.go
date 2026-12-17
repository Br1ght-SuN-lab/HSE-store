package domain

import "testing"

func TestPositiveAmountOnly(t *testing.T) {
	for _, amount := range []int64{0, -1, -999} {
		if ValidateAmount(amount) == nil {
			t.Fatalf("допущена сумма %d", amount)
		}
	}
	if err := ValidateAmount(1); err != nil {
		t.Fatal(err)
	}
}
