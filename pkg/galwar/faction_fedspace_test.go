package galwar

import (
	"strings"
	"testing"
	"time"
)

// Federation space is no refuge from the Cabal, as in the original (do_cabal,
// MAINT2.PAS:508-530): the leader hunt reaches the top player wherever they
// are, Sol included; raids reach sectors 2-10 but never choose a target at
// Sol; routes go around Sol unless it is the destination; and the
// Federation's garrisons fight Cabal and Renegade fleets on the way.

// fedSpaceWorld is a chain 1-2-...-n with the Cabal stronghold parked at
// stronghold (topped up to fighters), and no Federation garrisons yet.
func fedSpaceWorld(t *testing.T, n, stronghold, fighters int) (*UniverseType, *Player, *Planet) {
	t.Helper()
	u := linearUniverse(t, n)
	cabal := u.EnsureNPC("cabal")
	fortress := u.NewPlanet(cabal.Id, stronghold, cabalStrongholdName)
	fortress.SetQuantity(FIGHTERS, fighters)
	return u, cabal, fortress
}

func sittingDuck(t *testing.T, u *UniverseType, name string, sector, fighters int) *Player {
	t.Helper()
	p := makeActivePlayer(t, u, name, strings.ToLower(name)+"@x.com", 900000, time.Now())
	p.EverMoved = true
	p.MoveTo(sector)
	p.SetQuantity(FIGHTERS, fighters)
	p.SetQuantity(EMWARP, 0)
	return p
}

// The question that started it: a leader parked at Sol is hit there.
func TestCabalStrikeReachesSol(t *testing.T) {
	u, cabal, fortress := fedSpaceWorld(t, 20, 15, 100000)
	leader := sittingDuck(t, u, "Leader", 1, 500)

	if !u.factionStrike(cabal, fortress, leader, 50000, time.Now().Unix()) {
		t.Fatal("an overwhelming strike on a player at Sol didn't kill them")
	}
	if !leader.IsDead() {
		t.Error("leader at Sol survived")
	}
	news := strings.Join(u.TakeNews(leader.Id), "\n")
	if !strings.Contains(news, "in sector 1") {
		t.Errorf("victim's news doesn't say where: %q", news)
	}
}

// Sectors 2-10 are reachable too, for the hunt and for raids.
func TestCabalStrikeReachesFedSpace(t *testing.T) {
	u, cabal, fortress := fedSpaceWorld(t, 20, 15, 100000)
	p := sittingDuck(t, u, "Docked", 5, 500)
	if !u.factionStrike(cabal, fortress, p, 50000, time.Now().Unix()) || !p.IsDead() {
		t.Error("a player in sector 5 was out of reach")
	}

	// a raid picks a worthy player in sector 5
	u, cabal, fortress = fedSpaceWorld(t, 20, 15, 100000)
	p = sittingDuck(t, u, "Raided", 5, 1000)
	if hit := u.factionMayhem(cabal, fortress, time.Now(), 1, nil); hit != 1 {
		t.Fatalf("mayhem hit %d players, want the one in sector 5", hit)
	}
	if p.GetQuantity(FIGHTERS) == 1000 && !p.IsDead() {
		t.Error("the raid on sector 5 did nothing")
	}
}

// Raids never choose a target at Sol, however worthy.
func TestCabalRaidsSpareSol(t *testing.T) {
	u, cabal, fortress := fedSpaceWorld(t, 20, 15, 100000)
	p := sittingDuck(t, u, "Safe", 1, 1000)
	for i := 0; i < 20; i++ {
		if hit := u.factionMayhem(cabal, fortress, time.Now(), 3, nil); hit != 0 {
			t.Fatalf("mayhem struck %d players; the only one is at Sol", hit)
		}
	}
	if p.GetQuantity(FIGHTERS) != 1000 || p.IsDead() {
		t.Errorf("player at Sol took losses: %d fighters, dead=%v", p.GetQuantity(FIGHTERS), p.IsDead())
	}
}

// Routes go around Sol unless it is the destination; when Sol is the only
// way through, the fleet goes through it (move_cabal's fallback).
func TestCabalRoutesAvoidSol(t *testing.T) {
	// a ring 1..30: from 29 to 3 the short way is 29-30-1-2-3
	u, cabal, fortress := fedSpaceWorld(t, 30, 29, 200000)
	u.Sectors[30].AddWarp(1)
	u.Sectors[1].AddWarp(30)
	u.deployFederationGarrisons()
	sol := u.federationGarrison(1)
	p := sittingDuck(t, u, "Target", 3, 500)

	u.factionStrike(cabal, fortress, p, 100000, time.Now().Unix())
	if sol == nil || sol.GetQuantity(FIGHTERS) != 5000 {
		t.Error("the fleet went through Sol on its way to sector 3")
	}
	if g := u.federationGarrison(4); g != nil && g.GetQuantity(FIGHTERS) == 2000 {
		t.Error("the long way round should have met sector 4's garrison")
	}

	// a chain whose two halves meet only at Sol: 11-20 reach 2-10 via 1
	u, cabal, fortress = fedSpaceWorld(t, 20, 15, 200000)
	u.Sectors[10].RemoveWarp(11)
	u.Sectors[11].RemoveWarp(10)
	u.Sectors[1].AddWarp(11)
	u.Sectors[11].AddWarp(1)
	p = sittingDuck(t, u, "Cornered", 5, 500)
	if !u.factionStrike(cabal, fortress, p, 100000, time.Now().Unix()) {
		t.Error("with Sol the only way through, the strike should still go")
	}
}

// The Federation's garrisons fight Cabal fleets - Sol's 5,000 stand between
// the hunt and a leader parked there - but let traders' battle groups pass.
func TestFederationGarrisonsFightCabal(t *testing.T) {
	u, cabal, fortress := fedSpaceWorld(t, 20, 15, 100000)
	u.deployFederationGarrisons()
	leader := sittingDuck(t, u, "Leader", 1, 100000)

	// a small fleet is spent on the route's garrisons (2,000 in each of 2-10
	// on the way, 5,000 at Sol) and never reaches the leader
	u.factionStrike(cabal, fortress, leader, 3000, time.Now().Unix())
	if leader.GetQuantity(FIGHTERS) != 100000 {
		t.Errorf("a 3,000-ship fleet got past the Federation to the leader: %d left", leader.GetQuantity(FIGHTERS))
	}
	paper := strings.Join(paperLines(u), "\n")
	if !strings.Contains(paper, "cabal fighters attacked The Federation's defense force.") {
		t.Errorf("the paper doesn't report the fight with the garrison:\n%s", paper)
	}

	// garrisons oppose the factions, not traders
	trader := sittingDuck(t, u, "Trader", 12, 100)
	if g := u.opposingGarrison(trader, 5); g != nil {
		t.Error("a Federation garrison opposed a trader's battle group")
	}
	if g := u.opposingGarrison(cabal, 5); g == nil || !u.IsFederationOwned(g.Owner) {
		t.Error("a Federation garrison let the Cabal pass")
	}
	ren := u.EnsureNPC("renegades")
	if g := u.opposingGarrison(ren, 5); g == nil {
		t.Error("a Federation garrison let the Renegades pass")
	}
	if g := u.opposingGarrison(u.EnsureNPC("federation"), 5); g != nil {
		t.Error("the Federation fought its own garrison")
	}
}

// The dead, parked off-map in sector 0, are never struck.
func TestCabalSparesTheDead(t *testing.T) {
	u, cabal, fortress := fedSpaceWorld(t, 20, 15, 100000)
	p := sittingDuck(t, u, "Ghost", 0, 500)
	if u.factionStrike(cabal, fortress, p, 50000, time.Now().Unix()) || p.GetQuantity(FIGHTERS) != 500 {
		t.Error("a strike reached sector 0")
	}
}
