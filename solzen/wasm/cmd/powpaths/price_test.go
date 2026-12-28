package main

import (
	"math"
	"testing"
)

func TestUnlockCost(t *testing.T) {
	for _, tc := range []struct {
		prices             frontier
		base, target, work uint64
	}{
		{frontier{Version: 1}, 73_500, 73_500, 110_250_000},
		{frontier{Version: 2, NextFusionPrice: 1000, NextWorkPrice: 1000}, 82_204, 82_204, 123_306_000},
		{frontier{Version: 2, NextFusionPrice: 1001, NextWorkPrice: 1002}, 82_204, 82_287, 123_553_500},
	} {
		q, err := unlockCost(tc.prices, 132)
		if err != nil || q.AvailablePlasma != 0 || q.BasePlasma != tc.base ||
			q.RequiredFusedPlasma != tc.target || q.RequiredDifficulty != tc.work {
			t.Errorf("prices %+v gave %+v, %v", tc.prices, q, err)
		}
	}
	for _, prices := range []frontier{
		{Version: 2},
		{Version: 2, NextFusionPrice: 999, NextWorkPrice: 1000},
		{Version: 2, NextFusionPrice: 1000, NextWorkPrice: math.MaxUint64},
	} {
		if _, err := unlockCost(prices, 132); err == nil {
			t.Errorf("accepted invalid prices %+v", prices)
		}
	}
	if _, err := unlockCost(frontier{Version: 1}, 131); err == nil {
		t.Error("accepted truncated unlock")
	}
}
