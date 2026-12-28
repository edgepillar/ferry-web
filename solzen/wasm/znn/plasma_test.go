package znn

import (
	"encoding/json"
	"testing"
)

var plasmaQuotes = []struct {
	name, result                        string
	available, base, target, difficulty uint64
}{
	{"legacy exact", `{"availablePlasma":21000,"basePlasma":21000,"requiredDifficulty":0}`, 21000, 21000, 21000, 0},
	{"legacy work", `{"availablePlasma":0,"basePlasma":21000,"requiredDifficulty":31500000}`, 0, 21000, 21000, 31500000},
	{"floor", `{"availablePlasma":42000,"basePlasma":21000,"requiredFusedPlasma":21000,"requiredDifficulty":0}`, 42000, 21000, 21000, 0},
	{"priced", `{"availablePlasma":63000,"basePlasma":21000,"requiredFusedPlasma":42000,"requiredDifficulty":0}`, 63000, 21000, 42000, 0},
	{"priced exact", `{"availablePlasma":42000,"basePlasma":21000,"requiredFusedPlasma":42000,"requiredDifficulty":0}`, 42000, 21000, 42000, 0},
	{"priced work", `{"availablePlasma":28000,"basePlasma":21000,"requiredFusedPlasma":42000,"requiredDifficulty":10500000}`, 28000, 21000, 42000, 10500000},
}

func TestPlasmaQuoteCompatibility(t *testing.T) {
	var quote RequiredPoW
	for _, tc := range plasmaQuotes {
		if err := json.Unmarshal([]byte(tc.result), &quote); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if quote.AvailablePlasma != tc.available || quote.BasePlasma != tc.base ||
			quote.RequiredFusedPlasma != tc.target || quote.RequiredDifficulty != tc.difficulty {
			t.Errorf("%s: unexpected quote %+v", tc.name, quote)
		}
	}
}

func TestInvalidPlasmaQuoteCompatibility(t *testing.T) {
	for _, result := range []string{
		`{"basePlasma":10,"requiredDifficulty":12}`,
		`{"availablePlasma":20,"requiredDifficulty":0}`,
		`{"availablePlasma":20,"basePlasma":10}`,
		`{"availablePlasma":20,"basePlasma":10,"requiredDifficulty":null}`,
		`{"availablePlasma":20,"basePlasma":0,"requiredDifficulty":0}`,
		`{"availablePlasma":20,"basePlasma":10,"requiredDifficulty":0,"requiredFusedPlasma":null}`,
		`{"availablePlasma":20,"basePlasma":10,"requiredDifficulty":0,"requiredFusedPlasma":9}`,
		`{"availablePlasma":20,"basePlasma":10,"requiredDifficulty":0,"requiredFusedPlasma":"20"}`,
		`{"availablePlasma":20,"basePlasma":10,"requiredDifficulty":0,"requiredFusedPlasma":18446744073709551616}`,
		`{"availablePlasma":9,"basePlasma":10,"requiredDifficulty":0}`,
		`{"availablePlasma":19,"basePlasma":10,"requiredDifficulty":0,"requiredFusedPlasma":20}`,
		`{"availablePlasma":20,"basePlasma":10,"requiredDifficulty":1,"requiredFusedPlasma":20}`,
	} {
		var quote RequiredPoW
		if err := json.Unmarshal([]byte(result), &quote); err == nil {
			t.Errorf("accepted invalid quote %s", result)
		}
	}
}
