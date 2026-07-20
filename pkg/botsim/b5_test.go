package botsim

import (
	"math/rand"
	"testing"

	"github.com/sbelectronics/galwar/pkg/galwar"
)

func TestEmwarpTargetScalesWithWorth(t *testing.T) {
	tr := NewTrader("T", "trader", rand.New(rand.NewSource(1)))
	for _, c := range []struct {
		value, want int
	}{
		{100000, 0}, {199999, 0}, {200000, 1}, {399999, 1}, {400000, 2}, {900000, 2},
	} {
		v := baseView(1)
		v.Self.Value = c.value
		if got := tr.emwarpTarget(v); got != c.want {
			t.Errorf("value %d: emwarpTarget=%d, want %d", c.value, got, c.want)
		}
	}
}

func TestInsureEmwarpBuysAtSol(t *testing.T) {
	tr := NewTrader("T", "trader", rand.New(rand.NewSource(1)))
	v := baseView(1) // at Sol (sector 1)
	v.Self.Value = 250000
	v.Self.Money = 40000
	v.Prices.Escape = 27000
	sol := PortView{Sector: 1, Name: "Sol", Kind: galwar.Sol, Sells: map[string]bool{}, Full: true,
		Menu: []string{galwar.HOLDS, galwar.FIGHTERS, galwar.MINES, galwar.GENESIS,
			galwar.PLASMA, galwar.PULSAR, galwar.EMWARP}}
	v.Here.Ports = []PortView{sol}
	observeService(v.Mem, 1, galwar.Sol)

	a := tr.Plan(v)
	if a.Kind != "buy_device" {
		t.Fatalf("a 250k bot at Sol without an EmWarp should buy one, got %+v", a)
	}
	if len(a.Tokens) < 3 || a.Tokens[1] != "7" { // EmWarp is menu slot 7
		t.Errorf("expected to buy the EmWarp menu slot, got tokens %v", a.Tokens)
	}
}

func TestInsureEmwarpSatisfiedDoesNothing(t *testing.T) {
	tr := NewTrader("T", "trader", rand.New(rand.NewSource(1)))
	v := baseView(1)
	v.Self.Value = 250000
	v.Self.Money = 40000
	v.Self.Devices[galwar.EMWARP] = 1 // already at target for this net worth
	if _, ok := tr.insureEmwarp(v); ok {
		t.Error("an already-insured bot should not keep buying Emergency Warps")
	}
	// but cross 400k and it wants a second
	v.Self.Value = 450000
	if !tr.needsEmwarp(v) {
		t.Error("above 400k the bot should want a second Emergency Warp")
	}
}

func TestFighterGoalScalesWithHoldsAndRank(t *testing.T) {
	tr := NewTrader("T", "trader", rand.New(rand.NewSource(1)))
	v := baseView(5)
	v.Self.Name = "T"
	v.Self.Holds = 1000

	// not in the top three: goal is holds * 0.5
	v.Rankings = []galwar.Ranking{{Name: "A"}, {Name: "B"}, {Name: "C"}, {Name: "T"}}
	if g := tr.fighterGoal(v); g != 500 {
		t.Errorf("unranked goal = %d, want 500 (holds*0.5)", g)
	}
	// rank 1 carries +20%
	v.Rankings = []galwar.Ranking{{Name: "T"}}
	if g := tr.fighterGoal(v); g != 600 {
		t.Errorf("rank-1 goal = %d, want 600 (+20%%)", g)
	}
	// rank 3 carries +10%
	v.Rankings = []galwar.Ranking{{Name: "A"}, {Name: "B"}, {Name: "T"}}
	if g := tr.fighterGoal(v); g != 550 {
		t.Errorf("rank-3 goal = %d, want 550 (+10%%)", g)
	}
}

func TestRebalanceBuysFightersBelowGoal(t *testing.T) {
	tr := NewTrader("T", "trader", rand.New(rand.NewSource(1)))
	v := baseView(1) // at Sol
	v.Self.Name = "T"
	v.Self.Holds = 1000
	v.Self.Fighters = 100 // far below the 500 goal
	v.Self.Money = 60000
	v.Rankings = []galwar.Ranking{{Name: "T"}}
	sol := PortView{Sector: 1, Name: "Sol", Kind: galwar.Sol, Sells: map[string]bool{}, Full: true,
		Menu: []string{galwar.HOLDS, galwar.FIGHTERS}}
	v.Here.Ports = []PortView{sol}
	observeService(v.Mem, 1, galwar.Sol)

	a := tr.Plan(v)
	if a.Kind != "reinvest" || len(a.Tokens) < 3 || a.Tokens[1] != "2" { // Fighters is menu slot 2
		t.Fatalf("a bot below its fighter goal at Sol should buy fighters, got %+v", a)
	}
}

func TestReinvestPausedBelowFighterGoal(t *testing.T) {
	tr := NewTrader("T", "trader", rand.New(rand.NewSource(1)))
	v := baseView(5)
	v.Self.Name = "T"
	v.Self.Holds = 1000
	v.Self.Money = 100000
	tr.trips = tr.reinvestEvery + 1
	v.Rankings = []galwar.Ranking{{Name: "T"}} // goal 600

	v.Self.Fighters = 100
	if tr.reinvestDue(v) {
		t.Error("growth (buying holds) must pause while the escort is below goal")
	}
	v.Self.Fighters = 700
	if !tr.reinvestDue(v) {
		t.Error("growth should resume once the escort meets its goal")
	}
}

func TestReinvestPausedUntilInsured(t *testing.T) {
	tr := NewTrader("T", "trader", rand.New(rand.NewSource(1)))
	v := baseView(5)
	v.Self.Value = 250000 // wants 1 EmWarp, owns 0
	v.Self.Money = 100000 // plenty to reinvest
	tr.trips = tr.reinvestEvery + 1

	if tr.reinvestDue(v) {
		t.Error("reinvest must pause while the bot still owes itself EmWarp insurance")
	}
	v.Self.Devices[galwar.EMWARP] = 1
	if !tr.reinvestDue(v) {
		t.Error("reinvest should resume once the bot is insured")
	}
}
