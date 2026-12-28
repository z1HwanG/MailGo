package store

import "testing"

func TestPositiveQuotaBytesLegacyAndRoundTripValues(t *testing.T) {
	if got, ok := positiveQuotaBytes(float64(5368709120)); !ok || got != 5368709120 {
		t.Fatalf("custom quota = %d, %v", got, ok)
	}
	for _, v := range []any{nil, float64(0), float64(-1), "invalid"} {
		if _, ok := positiveQuotaBytes(v); ok {
			t.Fatalf("positiveQuotaBytes(%v) accepted invalid value", v)
		}
	}
}
