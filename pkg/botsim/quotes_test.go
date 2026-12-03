package botsim

import (
	"math"
	"testing"

	"github.com/sbelectronics/galwar/pkg/galwar"
)

// Bots budget with what the service ports will really charge: Federation tax
// included, rounded up, with hand-built Views (no quote) falling back to base.
func TestViewServicePortQuotes(t *testing.T) {
	v := &View{Prices: Prices{Hold: 500, Fighter: 98, Genesis: 10000}}
	if got := v.SolCost(98); got != 98 {
		t.Errorf("unquoted SolCost = %d; want base 98", got)
	}
	if got := v.GenesisCost(); got != 10000 {
		t.Errorf("unquoted GenesisCost = %d; want base 10000", got)
	}
	if got := v.HoldsRoom(); got != math.MaxInt32 {
		t.Errorf("unknown max holds: room = %d; want unlimited", got)
	}

	v.Self.SolTax = 1.375
	if got := v.SolCost(98); got != 135 { // 134.75 rounds up
		t.Errorf("taxed SolCost = %d; want 135", got)
	}
	v.Self.GenesisPrice = 55001
	if got := v.GenesisCost(); got != 55001 {
		t.Errorf("quoted GenesisCost = %d; want 55001", got)
	}
	v.Prices.MaxHolds = 16384
	v.Self.Holds = 16000
	if got := v.HoldsRoom(); got != 384 {
		t.Errorf("HoldsRoom = %d; want 384", got)
	}
	v.Self.Holds = 20000
	if got := v.HoldsRoom(); got != 0 {
		t.Errorf("over-cap HoldsRoom = %d; want 0", got)
	}
}

// A hold reinvestment never asks Sol for more holds than it will sell.
func TestSolReinvestRespectsHoldsCap(t *testing.T) {
	tr := &Trader{}
	v := &View{Prices: Prices{Hold: 500, MaxHolds: 16384}}
	v.Self.Money = 50_000_000
	v.Self.Holds = 16380
	port := PortView{Kind: galwar.Sol, Menu: []string{galwar.HOLDS}}
	a := tr.solReinvest(v, port)
	if got := a.Detail["holds"]; got != 4 {
		t.Errorf("reinvest asked for %v holds; want the 4 left under the cap", got)
	}
}
