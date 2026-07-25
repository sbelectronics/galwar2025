package botsim

import (
	"math/rand"
	"testing"

	"github.com/sbelectronics/galwar/pkg/galwar"
)

// scannedPlanet is a foreign planet the bot has read with a Planetary Scanner.
func scannedPlanet(sector int, owner string, garrison int) PlanetView {
	return PlanetView{Sector: sector, Name: "Colony", Owner: galwar.PlayerId(owner),
		OwnerName: owner, Fighters: garrison, KnownDefense: true}
}

func TestAggressorHuntsScannedWinnablePlanet(t *testing.T) {
	a := NewAggressor("A", rand.New(rand.NewSource(1)))
	v := baseView(30)
	v.Self.Devices[galwar.PLANETSCANNER] = 1 // owns a scanner, so it hunts
	v.Self.Fighters = 3000
	// knows a reachable, softly-held foreign colony two hops away
	v.Mem.Observe(SectorView{Sector: 30, Warps: []int{40}}, "self", 1, false)
	v.Mem.MarkVisited(30)
	v.Mem.Observe(SectorView{Sector: 40, Warps: []int{30}, Planets: []PlanetView{scannedPlanet(40, "Rival", 200)}}, "self", 1, false)
	v.Mem.MarkVisited(40)

	act := a.Plan(v)
	if act.Kind != "move" || act.Tokens[1] != "40" {
		t.Fatalf("Aggressor with a scanner should march on the scanned weak colony at 40, got %+v", act)
	}
}

func TestAggressorSkipsUnscannedAndFortressPlanets(t *testing.T) {
	a := NewAggressor("A", rand.New(rand.NewSource(1)))
	v := baseView(30)
	v.Self.Devices[galwar.PLANETSCANNER] = 1
	v.Self.Fighters = 1000
	v.Mem.Observe(SectorView{Sector: 30, Warps: []int{40, 50}}, "self", 1, false)
	v.Mem.MarkVisited(30)
	// a fortress (scanned, too strong) and an unscanned planet: neither is a target
	fortress := scannedPlanet(40, "Warlord", 5000)
	unscanned := PlanetView{Sector: 50, Name: "Mystery", Owner: "X", OwnerName: "X"} // KnownDefense false
	v.Mem.Observe(SectorView{Sector: 40, Warps: []int{30}, Planets: []PlanetView{fortress}}, "self", 1, false)
	v.Mem.Observe(SectorView{Sector: 50, Warps: []int{30}, Planets: []PlanetView{unscanned}}, "self", 1, false)
	v.Mem.MarkVisited(40)
	v.Mem.MarkVisited(50)

	if _, ok := a.huntPlanet(v); ok {
		t.Error("should not hunt a fortress it can't take or an unscanned planet")
	}
}

func TestAggressorInvadeCooldownStopsTheSiege(t *testing.T) {
	a := NewAggressor("A", rand.New(rand.NewSource(1)))
	v := baseView(40)
	v.Self.Fighters = 3000
	v.Here.Planets = []PlanetView{scannedPlanet(40, "Rival", 200)}

	act, ok := a.invade(v)
	if !ok || act.Kind != "invade" {
		t.Fatalf("first invasion of a weak colony should fire, got ok=%v %+v", ok, act)
	}
	// next turn the engine has resolved it; the review rests the planet either way
	a.reviewLastInvasion(v)
	if _, ok := a.invade(v); ok {
		t.Error("after an invasion the planet must be on cooldown, not re-attacked immediately")
	}
}

func TestAggressorGarrisonsCapturedPlanet(t *testing.T) {
	a := NewAggressor("A", rand.New(rand.NewSource(1)))
	v := baseView(40)
	v.Self.Fighters = 3000 // well above its escort goal, so it has spare to garrison
	v.Self.Holds = 100
	own := PlanetView{Sector: 40, Name: "Mine", Owner: "A", OwnerName: "A",
		Mine: true, Fighters: 0, KnownDefense: true}
	v.Here.Planets = []PlanetView{own}

	act, ok := a.holdPlanet(v)
	if !ok || act.Kind != "planet_transfer" || act.Tokens[0] != "l" {
		t.Fatalf("Aggressor flush with fighters should garrison its own undefended colony, got ok=%v %+v", ok, act)
	}
}
