package galwar

import (
	"strings"
	"testing"
)

// everHiddenFrom reports whether a 95% cloaked planet in sector 50 was
// hidden on at least one of n looks by viewer - i.e. viewer is NOT exempt.
func everHiddenFrom(u *UniverseType, viewer *Player, n int) bool {
	for i := 0; i < n; i++ {
		if !planetVisibleTo(u, 50, viewer) {
			return true
		}
	}
	return false
}

// Capture hands the cloaks to the new owner: the cloaks stay on the planet,
// the new owner is exempt, and the old owner now has to find it like anyone.
func TestCapturedPlanetKeepsCloaksAndSwapsSight(t *testing.T) {
	u, attacker, oldOwner, planet := invasionSetup(t, 0, 0)
	planet.SetQuantity(CLOAK, 30)
	oldOwner.MoveTo(50)

	if _, err := u.InvadePlanet(attacker, 100); err != nil {
		t.Fatal(err)
	}
	if planet.Owner != attacker.Id || planet.GetQuantity(CLOAK) != 30 {
		t.Fatalf("after capture: owner %s cloaks %d", planet.Owner, planet.GetQuantity(CLOAK))
	}
	if everHiddenFrom(u, attacker, 200) {
		t.Errorf("the new owner can't always see their captured planet")
	}
	if !everHiddenFrom(u, oldOwner, 200) {
		t.Errorf("the old owner still sees through the cloak after losing the planet")
	}
	if !strings.Contains(planet.GetNameExtra(), "Owned by Invader (Cloaked 95%)") {
		t.Errorf("name extra %q", planet.GetNameExtra())
	}
}

// A dead owner's planets revolt to an NPC faction, cloaks and all; the planet
// stays cloaked and counts for no one's value.
func TestRevoltedPlanetKeepsCloaks(t *testing.T) {
	u, _, owner, planet := invasionSetup(t, 0, 0)
	planet.SetQuantity(CLOAK, 12)
	u.KillPlayer(owner, Now().Unix())
	if npc := u.Players.GetById(planet.Owner); npc == nil || !npc.IsNPC() {
		t.Fatalf("planet did not revolt to an NPC: owner %q", planet.Owner)
	}
	if planet.GetQuantity(CLOAK) != 12 {
		t.Errorf("revolt changed the cloaks to %d", planet.GetQuantity(CLOAK))
	}
	if !strings.Contains(planet.GetNameExtra(), "(Cloaked 95%)") {
		t.Errorf("revolted planet name extra %q", planet.GetNameExtra())
	}
}

// Pulsar-bombing a planet to death destroys its cloaks with it: the value
// they carried disappears rather than lingering.
func TestDestroyedPlanetTakesItsCloaks(t *testing.T) {
	u, _, owner, planet := invasionSetup(t, 0, 0)
	planet.SetQuantity(CLOAK, 30)
	withCloaks := u.PlayerValue(owner)
	owner.SetQuantity(PULSAR, 1)
	report, err := u.UsePulsar(owner, 1) // a fresh planet's production is tiny: one bomb kills it
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(report, "\n"), "destroyed") || len(u.Planets.Planets) != 0 {
		t.Fatalf("planet survived the bombing: %v", report)
	}
	lost := withCloaks - u.PlayerValue(owner)
	if minLost := 30 * u.ConfigInt("cost_of_cloak", 18000); lost < minLost {
		t.Errorf("destroying the planet removed only %d of value; its cloaks alone were %d", lost, minLost)
	}
}

// A dormant owner's planet coasts (no compounding) but its production still
// runs - cloaks included, at the planet's current rate.
func TestDormantOwnersPlanetStillMakesCloaks(t *testing.T) {
	u, _, owner, planet := invasionSetup(t, 0, 0)
	planet.GetCommodity(EQUIPMENT).Prod = 6000 // 2 cloaks a night
	owner.LastSeen = Now().AddDate(0, 0, -20).Unix()
	owner.EverMoved = true
	now := Now().AddDate(0, 0, 1)
	if !u.IsDormant(owner, now) {
		t.Fatalf("test setup: owner should be dormant")
	}
	u.RunDailyMaintenance(now)
	if got := planet.GetQuantity(CLOAK); got != 2 {
		t.Errorf("dormant owner's planet made %d cloaks; want 2", got)
	}
}

// planet_max_cloaks = 0 switches planetary cloaks off: nothing may be left on
// a planet, and the night trims any that are there.
func TestPlanetCloaksDisabledByConfig(t *testing.T) {
	u, _, owner, planet := invasionSetup(t, 0, 0)
	u.SetConfig("planet_max_cloaks", "0")
	owner.SetQuantity(CLOAK, 5)
	if err := u.TransferSet(owner, 50, CLOAK, 1); err == nil {
		t.Errorf("left a cloak on a planet with planetary cloaks disabled")
	}
	planet.SetQuantity(CLOAK, 8)
	planet.GetCommodity(EQUIPMENT).Prod = 9000
	u.RunDailyMaintenance(Now().AddDate(0, 0, 1))
	if got := planet.GetQuantity(CLOAK); got != 0 {
		t.Errorf("disabled cloaks: planet still holds %d after the night", got)
	}
	// the owner can still take the trimmed planet's (now zero) and keep the ship's
	if err := u.TransferSet(owner, 50, CLOAK, 0); err != nil {
		t.Errorf("taking cloaks off a disabled planet: %v", err)
	}
	if owner.GetQuantity(CLOAK) != 5 {
		t.Errorf("ship cloaks %d; want 5", owner.GetQuantity(CLOAK))
	}
}

// Faction strongholds are ordinary producing planets: once their production
// compounds past the threshold they cloak too, as in the original.
func TestFactionStrongholdCloaks(t *testing.T) {
	u, _, _, _ := invasionSetup(t, 0, 0)
	cabal := u.EnsureNPC("cabal")
	fortress := u.gateFactionPlanet(cabal, 1_000_000, cabalStrongholdName, 15000)
	if fortress == nil {
		t.Fatal("no stronghold")
	}
	for _, n := range []string{ORE, ORGANICS, EQUIPMENT} {
		fortress.GetCommodity(n).Prod = 20000
	}
	growPlanetCloaks(fortress, 30) // t = 5000+10000+20000 = 35000 -> 11/night
	if got := fortress.GetQuantity(CLOAK); got != 11 {
		t.Errorf("stronghold made %d cloaks; want 11", got)
	}
	if !strings.HasSuffix(fortress.GetNameExtra(), "(Cloaked 95%)") {
		t.Errorf("stronghold name extra %q", fortress.GetNameExtra())
	}
}

// A planet without the three commodity rows (malformed data) is skipped, not
// a panic in the nightly pass.
func TestCloakProductionSkipsMalformedPlanet(t *testing.T) {
	_, _, _, planet := invasionSetup(t, 0, 0)
	planet.Inventory = []*Commodity{{Name: CLOAK, Quantity: 4}}
	growPlanetCloaks(planet, 30)
	if planet.GetQuantity(CLOAK) != 4 {
		t.Errorf("malformed planet's cloaks changed to %d", planet.GetQuantity(CLOAK))
	}
	planet.Inventory = nil
	growPlanetCloaks(planet, 30) // must not panic
}

// Every look is independent: the same viewer gets different answers across
// looks at a partly cloaked planet, (the exempt owner is covered above).
func TestCloakRollsAreIndependentPerLook(t *testing.T) {
	u, stranger, _, planet := invasionSetup(t, 0, 0)
	planet.SetQuantity(CLOAK, 5)
	sawIt, missedIt := false, false
	for i := 0; i < 200 && !(sawIt && missedIt); i++ {
		if planetVisibleTo(u, 50, stranger) {
			sawIt = true
		} else {
			missedIt = true
		}
	}
	if !sawIt || !missedIt {
		t.Errorf("200 looks at a 50%% planet: saw=%v missed=%v", sawIt, missedIt)
	}
}
