package galwar

import "testing"

// Sol refuses cargo holds past max_holds (SOLPORT.PAS:252), and a refused
// purchase changes nothing.
func TestSolHoldsCap(t *testing.T) {
	u := NewUniverse()
	u.Generate(100)
	u.SeedDefaultConfig()
	u.SetConfig("max_holds", "1000")
	p := u.NewPlayer("Hauler", "h@example.com")
	p.SetQuantity(HOLDS, 900)
	p.AdjustMoney(10_000_000 - p.GetMoney())
	holds := &Commodity{Name: HOLDS, SellPrice: 500, Sell: true}

	if err := u.TradeBuyNoLimit(holds, p, 101); err == nil {
		t.Fatalf("bought past max_holds")
	}
	if p.GetQuantity(HOLDS) != 900 || p.GetMoney() != 10_000_000 {
		t.Fatalf("refused purchase changed state: holds %d money %d", p.GetQuantity(HOLDS), p.GetMoney())
	}
	if err := u.TradeBuyNoLimit(holds, p, 100); err != nil {
		t.Fatalf("buying up to the cap: %v", err)
	}
	if err := u.TradeBuyNoLimit(holds, p, 1); err == nil {
		t.Fatalf("bought a hold at the cap")
	}

	// a ship already over the cap (from before enforcement) has no room,
	// never negative room
	p.SetQuantity(HOLDS, 5000)
	if r := u.HoldsRoom(p); r != 0 {
		t.Errorf("over-cap HoldsRoom = %d; want 0", r)
	}
	// other Sol goods are unaffected
	if err := u.TradeBuyNoLimit(&Commodity{Name: FIGHTERS, SellPrice: 98, Sell: true}, p, 10); err != nil {
		t.Errorf("fighter purchase blocked by holds cap: %v", err)
	}
}

func newGrowthPlanet(t *testing.T) *Planet {
	t.Helper()
	u := NewUniverse()
	u.Generate(100)
	u.SeedDefaultConfig()
	owner := u.NewPlayer("Farmer", "f@example.com")
	owner.MoveTo(50)
	owner.SetQuantity(GENESIS, 1)
	if err := u.UseGenesisDevice(owner, 50, "Farm"); err != nil {
		t.Fatalf("genesis: %v", err)
	}
	return u.Planets.Planets[0]
}

// Production compounds as in the original until it reaches planet_max_prod,
// then levels off; weapon production derives from the capped rates.
func TestPlanetProductionCap(t *testing.T) {
	const maxProd = 20000
	planet := newGrowthPlanet(t)
	planet.AdjustQuantity(EQUIPMENT, 10000) // seed it so it compounds quickly

	for d := 0; d < 365; d++ {
		growPlanet(planet, 1000, maxProd, false)
		for _, n := range []string{ORE, ORGANICS, EQUIPMENT} {
			if got := planet.GetCommodity(n).Prod; got > maxProd {
				t.Fatalf("day %d: %s prod %d exceeds cap %d", d, n, got, maxProd)
			}
		}
	}
	for _, n := range []string{ORE, ORGANICS, EQUIPMENT} {
		if got := planet.GetCommodity(n).Prod; got != maxProd {
			t.Errorf("after a year %s prod = %d; want it at the cap %d", n, got, maxProd)
		}
	}
	// t = 20000/4 + 20000/2 + 20000 = 35000; fighters t/5, mines t/1000
	if got := planet.GetCommodity(FIGHTERS).Prod; got != 7000 {
		t.Errorf("capped fighter prod = %d; want 7000", got)
	}
	if got := planet.GetCommodity(MINES).Prod; got != 35 {
		t.Errorf("capped mine prod = %d; want 35", got)
	}
}

// A planet that grew past the cap before it existed is clamped before the
// next accrual, weapons included - even when its owner is dormant.
func TestPlanetProductionCapClampsExisting(t *testing.T) {
	for _, frozen := range []bool{false, true} {
		planet := newGrowthPlanet(t)
		for _, n := range []string{ORE, ORGANICS, EQUIPMENT} {
			planet.GetCommodity(n).Prod = 5_000_000
		}
		planet.GetCommodity(FIGHTERS).Prod = 1_750_000
		planet.SetQuantity(FIGHTERS, 0)
		eqpBefore := planet.GetQuantity(EQUIPMENT)

		growPlanet(planet, 1000, 20000, frozen)

		if got := planet.GetCommodity(EQUIPMENT).Prod; got != 20000 {
			t.Errorf("frozen=%v: eqp prod = %d; want clamped to 20000", frozen, got)
		}
		if got := planet.GetQuantity(EQUIPMENT) - eqpBefore; got != 20000 {
			t.Errorf("frozen=%v: eqp accrued %d today; want the capped 20000", frozen, got)
		}
		if got := planet.GetQuantity(FIGHTERS); got != 7000 {
			t.Errorf("frozen=%v: fighters accrued %d today; want the capped 7000", frozen, got)
		}
	}
}

// planet_max_prod reaches growPlanet through the nightly maintenance pass.
func TestPlanetProductionCapConfig(t *testing.T) {
	planet := newGrowthPlanet(t)
	u := planet.universe
	u.SetConfig("planet_max_prod", "50")
	for _, n := range []string{ORE, ORGANICS, EQUIPMENT} {
		planet.GetCommodity(n).Prod = 1000
	}
	u.RunDailyMaintenance(Now())
	if got := planet.GetCommodity(ORE).Prod; got != 50 {
		t.Errorf("ore prod after maintenance = %d; want config cap 50", got)
	}
}

// A panic inside the nightly pass is contained: the server survives, and the
// half-finished pass is not retried (it isn't idempotent).
func TestMaintenancePanicIsContained(t *testing.T) {
	u := NewUniverse()
	u.Generate(100)
	u.SeedDefaultConfig()
	u.Start()
	p := u.NewPlayer("Victim", "v@example.com")
	// a nil planet entry makes the planet-growth step panic, after turns reset
	u.Do(func() {
		p.SetQuantity(TURNS, 7)
		u.Planets.Planets = append(u.Planets.Planets, nil)
	})

	m := NewMaintenanceDaemon(u)
	m.check() // must not panic out
	var turns int
	var marked string
	u.Do(func() {
		turns = p.GetQuantity(TURNS)
		marked = u.ConfigString("last_maint", "")
		p.SetQuantity(TURNS, 7)
	})
	if turns != 250 {
		t.Fatalf("test setup: pass did not get as far as the turn reset (turns %d)", turns)
	}
	if marked == "" {
		t.Fatalf("panicked pass was not marked done; it would be retried every minute")
	}
	m.check() // second check the same day: nothing runs again
	u.Do(func() { turns = p.GetQuantity(TURNS) })
	if turns != 7 {
		t.Errorf("maintenance re-ran after a panic: turns %d; want 7", turns)
	}
}
