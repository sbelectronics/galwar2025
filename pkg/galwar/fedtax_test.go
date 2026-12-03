package galwar

import (
	"math"
	"testing"
)

func newTaxUniverse(t *testing.T) *UniverseType {
	t.Helper()
	u := NewUniverse()
	u.Generate(100)
	u.SeedDefaultConfig()
	return u
}

func setMoney(p *Player, m int) { p.AdjustMoney(m - p.GetMoney()) }

// addCrowd adds n active starter players. A player's value over the average
// can never reach the player count, so ceilings need a crowd to be reachable.
func addCrowd(u *UniverseType, n int) {
	for i := 0; i < n; i++ {
		p := u.NewPlayer("Crowd"+string(rune('A'+i)), "")
		u.TouchLastSeen(p, Now().Unix())
	}
}

// price_fix: factor = own value / average value, clamped to [0.55, 2.00].
func TestFedTaxFactor(t *testing.T) {
	u := newTaxUniverse(t)
	now := Now()
	rich := u.NewPlayer("Rich", "r@example.com")
	mid := u.NewPlayer("Mid", "m@example.com")
	poor := u.NewPlayer("Poor", "p@example.com")
	for _, p := range []*Player{rich, mid, poor} {
		u.TouchLastSeen(p, now.Unix())
	}

	// everyone equal: par, no announcement
	if f := u.FedTaxFactor(mid, now); math.Abs(f-1) > 1e-9 {
		t.Fatalf("equal players: factor %v; want 1", f)
	}
	if msg := FedTaxMessage(1); msg != "" {
		t.Errorf("par message = %q; want none", msg)
	}

	// one player hugely ahead: they hit the ceiling, the others the floor
	setMoney(rich, 100_000_000)
	if f := u.FedTaxFactor(rich, now); f != 2.0 {
		t.Errorf("rich factor %v; want ceiling 2.0", f)
	}
	if f := u.FedTaxFactor(poor, now); f != 0.55 {
		t.Errorf("poor factor %v; want floor 0.55", f)
	}
	if msg := FedTaxMessage(2.0); msg != "The Federation is charging a tax of 100 percent!" {
		t.Errorf("tax message = %q", msg)
	}
	if msg := FedTaxMessage(0.55); msg != "The Federation is having a sale of 45 percent!" {
		t.Errorf("sale message = %q", msg)
	}

	// in between, unclamped: values v, v, 2v -> avg 4v/3 -> 2v/(4v/3) = 1.5
	setMoney(rich, 0)
	base := u.PlayerValue(mid)
	setMoney(rich, base) // rich = 2*base
	want := float64(u.PlayerValue(rich)) / (float64(u.PlayerValue(rich)+u.PlayerValue(mid)+u.PlayerValue(poor)) / 3)
	if f := u.FedTaxFactor(rich, now); math.Abs(f-want) > 1e-9 || f <= 1 || f >= 2 {
		t.Errorf("mid-range factor %v; want %v", f, want)
	}

	// the clamps are tunable
	addCrowd(u, 5)
	u.SetConfig("fed_tax_max_pct", "300")
	setMoney(rich, 100_000_000)
	if f := u.FedTaxFactor(rich, now); f != 3.0 {
		t.Errorf("raised ceiling: factor %v; want 3.0", f)
	}
}

// NPCs, the dead, and dormant players don't count toward the average.
func TestFedTaxAverageExcludes(t *testing.T) {
	u := newTaxUniverse(t)
	now := Now()
	a := u.NewPlayer("A", "a@example.com")
	b := u.NewPlayer("B", "b@example.com")
	u.TouchLastSeen(a, now.Unix())
	u.TouchLastSeen(b, now.Unix())
	ghost := u.NewPlayer("Ghost", "g@example.com")
	u.TouchLastSeen(ghost, now.AddDate(0, 0, -10).Unix()) // dormant
	setMoney(ghost, 1_000_000_000)
	npc := u.EnsureNPC("cabal")
	setMoney(npc, 1_000_000_000)

	if f := u.FedTaxFactor(a, now); math.Abs(f-1) > 1e-9 {
		t.Errorf("factor %v; dormant/NPC wealth leaked into the average", f)
	}
}

// The tax is charged on Sol purchases; repairs and the free engine path aren't.
func TestFedTaxChargedAtSol(t *testing.T) {
	u := newTaxUniverse(t)
	now := Now()
	rich := u.NewPlayer("Rich", "r@example.com")
	other := u.NewPlayer("Other", "o@example.com")
	u.TouchLastSeen(rich, now.Unix())
	u.TouchLastSeen(other, now.Unix())
	addCrowd(u, 3)
	setMoney(rich, 100_000_000) // ceiling: 2x

	fighters := &Commodity{Name: FIGHTERS, SellPrice: 98, Sell: true}
	before := rich.GetMoney()
	if err := u.TradeBuyNoLimit(fighters, rich, 100); err != nil {
		t.Fatal(err)
	}
	if paid := before - rich.GetMoney(); paid != 19600 {
		t.Errorf("rich paid %d for 100 fighters; want 2x = 19600", paid)
	}
}

// The k-th planet held costs base*(1+k/5)^2; owned planets and Genesis
// devices aboard both count.
func TestGenesisEscalation(t *testing.T) {
	u := newTaxUniverse(t)
	p := u.NewPlayer("Builder", "b@example.com")
	u.TouchLastSeen(p, Now().Unix())
	gen := &Commodity{Name: GENESIS, SellPrice: 10000, Sell: true}

	// alone in the universe the tax is par
	if got := u.SolPriceAt(p, gen, 1, 1); got != 10000 {
		t.Errorf("first planet costs %d; want 10000", got)
	}
	// two at once: k=0 and k=1 -> 10000*(1 + 1.44) = 24400
	if got := u.SolPriceAt(p, gen, 2, 1); got != 24400 {
		t.Errorf("first two cost %d; want 24400", got)
	}

	// hold 5 (3 planets + 2 devices): next is k=5 -> (1+1)^2 = 4x
	for _, s := range []int{20, 21, 22} {
		u.NewPlanet(p.Id, s, "P")
	}
	p.SetQuantity(GENESIS, 2)
	if got := u.PlanetsHeld(p); got != 5 {
		t.Fatalf("PlanetsHeld = %d; want 5", got)
	}
	if got := u.SolPriceAt(p, gen, 1, 1); got != 40000 {
		t.Errorf("6th planet costs %d; want 40000", got)
	}
	// the tax multiplies on top
	if got := u.SolPriceAt(p, gen, 1, 2); got != 80000 {
		t.Errorf("taxed 6th planet costs %d; want 80000", got)
	}
	// closed form matches the unit-by-unit sum
	sum := 0.0
	for k := 5; k < 5+37; k++ {
		x := 1 + float64(k)/5
		sum += 10000 * x * x
	}
	if got := u.SolPriceAt(p, gen, 37, 1); math.Abs(float64(got)-sum) > 1 {
		t.Errorf("37 more cost %d; want %v", got, sum)
	}
	// a typo'd quantity quotes without overflowing
	if got := u.SolPriceAt(p, gen, math.MaxInt32, 1); got != maxPrice {
		t.Errorf("huge quote = %d; want maxPrice", got)
	}

	// affordability respects the escalation, and buying charges it
	setMoney(p, 100000)
	n := u.SolAffordableAt(p, gen, 1)
	if u.SolPriceAt(p, gen, n, 1) > 100000 || u.SolPriceAt(p, gen, n+1, 1) <= 100000 {
		t.Errorf("SolAffordableAt = %d is not the largest affordable quantity", n)
	}
	if err := u.TradeBuyNoLimit(gen, p, n); err != nil {
		t.Fatalf("buying the affordable amount: %v", err)
	}
	if err := u.TradeBuyNoLimit(gen, p, 1); err == nil {
		t.Errorf("bought a Genesis Device past what was affordable")
	}

	// scale 0 restores the flat price
	u.SetConfig("genesis_price_scale", "0")
	if got := u.SolPriceAt(p, gen, 3, 1); got != 30000 {
		t.Errorf("flat price for 3 = %d; want 30000", got)
	}
}
