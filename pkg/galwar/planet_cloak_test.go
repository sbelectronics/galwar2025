package galwar

import (
	"strings"
	"testing"
)

func planetVisibleTo(u *UniverseType, sector int, viewer *Player) bool {
	return len(u.GetVisibleObjectsInSector(sector, TYPE_PLANET, viewer, Now())) > 0
}

func TestPlanetCloakProduction(t *testing.T) {
	u, _, _, planet := invasionSetup(t, 0, 0)

	// a fresh planet's index is far below cloakUnits: nothing made
	growPlanetCloaks(planet, 30)
	if got := planet.GetQuantity(CLOAK); got != 0 {
		t.Fatalf("fresh planet made %d cloaks", got)
	}

	// t = 4000/4 + 4000/2 + 6000 = 9000 -> 3 cloaks a night
	planet.GetCommodity(ORE).Prod = 4000
	planet.GetCommodity(ORGANICS).Prod = 4000
	planet.GetCommodity(EQUIPMENT).Prod = 6000
	growPlanetCloaks(planet, 30)
	if c := planet.GetCommodity(CLOAK); c == nil || c.Quantity != 3 || c.Prod != 3 {
		t.Fatalf("after one night: %+v; want 3 cloaks at 3/night", c)
	}

	// production stops at the limit
	for i := 0; i < 20; i++ {
		growPlanetCloaks(planet, 30)
	}
	if got := planet.GetQuantity(CLOAK); got != 30 {
		t.Errorf("cloaks %d; want capped at 30", got)
	}

	// a lowered limit trims the planet that night, as the original did
	growPlanetCloaks(planet, 10)
	if got := planet.GetQuantity(CLOAK); got != 10 {
		t.Errorf("after lowering the limit to 10: %d cloaks; want trimmed to 10", got)
	}
	// a limit of 0 turns planetary cloaks off
	growPlanetCloaks(planet, 0)
	if got := planet.GetQuantity(CLOAK); got != 0 {
		t.Errorf("limit 0 left %d cloaks", got)
	}

	// the nightly maintenance pass runs it
	planet.SetQuantity(CLOAK, 0)
	u.SetConfig("planet_max_cloaks", "30")
	u.RunDailyMaintenance(Now().AddDate(0, 0, 1))
	if got := planet.GetQuantity(CLOAK); got < 3 {
		t.Errorf("daily maintenance made %d cloaks; want at least 3", got)
	}
}

// a planet made before planetary cloaks has no cloak row; it gains one only
// once it produces, and the report shows the rate
func TestPlanetCloakRowAddedOnFirstProduction(t *testing.T) {
	u, _, _, planet := invasionSetup(t, 0, 0)
	_ = u
	var kept []*Commodity
	for _, c := range planet.Inventory {
		if c.Name != CLOAK {
			kept = append(kept, c)
		}
	}
	planet.Inventory = kept

	growPlanetCloaks(planet, 30)
	if planet.GetCommodity(CLOAK) != nil {
		t.Errorf("a non-producing legacy planet gained a cloak row")
	}
	planet.GetCommodity(EQUIPMENT).Prod = 3000
	growPlanetCloaks(planet, 30)
	if c := planet.GetCommodity(CLOAK); c == nil || c.Quantity != 1 || c.Prod != 1 {
		t.Errorf("legacy planet after producing: %+v; want 1 cloak at 1/night", c)
	}
}

func TestPlanetCloakTransfer(t *testing.T) {
	u, _, owner, planet := invasionSetup(t, 0, 0)
	owner.SetQuantity(CLOAK, 40)

	if err := u.TransferSet(owner, 50, CLOAK, 31); err == nil {
		t.Errorf("left 31 cloaks past the limit of 30")
	}
	if err := u.TransferSet(owner, 50, CLOAK, 30); err != nil {
		t.Fatalf("leave 30: %v", err)
	}
	if planet.GetQuantity(CLOAK) != 30 || owner.GetQuantity(CLOAK) != 10 {
		t.Errorf("after leave 30: planet %d ship %d; want 30/10", planet.GetQuantity(CLOAK), owner.GetQuantity(CLOAK))
	}
	if got := planet.CloakChance(); got != 95 {
		t.Errorf("30 cloaks: chance %d; want the 95 cap", got)
	}
	if err := u.TransferSet(owner, 50, CLOAK, 0); err != nil {
		t.Fatalf("take all: %v", err)
	}
	if owner.GetQuantity(CLOAK) != 40 {
		t.Errorf("ship has %d cloaks after taking all back; want 40", owner.GetQuantity(CLOAK))
	}
}

func TestPlanetCloakHidesPlanet(t *testing.T) {
	u, stranger, owner, planet := invasionSetup(t, 0, 0)
	stranger.MoveTo(50)

	// uncloaked: always visible (the original's 1-in-100 miss is fixed)
	for i := 0; i < 500; i++ {
		if !planetVisibleTo(u, 50, stranger) {
			t.Fatalf("uncloaked planet hidden on look %d", i)
		}
	}

	planet.SetQuantity(CLOAK, 5) // 50%
	if got := planet.CloakChance(); got != 50 {
		t.Fatalf("5 cloaks: chance %d; want 50", got)
	}
	seen := 0
	const looks = 4000
	for i := 0; i < looks; i++ {
		if planetVisibleTo(u, 50, stranger) {
			seen++
		}
	}
	if seen < looks*40/100 || seen > looks*60/100 {
		t.Errorf("50%% cloaked planet seen %d of %d looks", seen, looks)
	}
	// an anonymous observer is no better off
	hidden := 0
	for i := 0; i < 200; i++ {
		if !planetVisibleTo(u, 50, nil) {
			hidden++
		}
	}
	if hidden == 0 {
		t.Errorf("a nil viewer saw through the cloak every time")
	}

	// the owner, and an anti-cloak, always see it
	planet.SetQuantity(CLOAK, 30)
	for i := 0; i < 300; i++ {
		if !planetVisibleTo(u, 50, owner) {
			t.Fatalf("owner lost sight of their own cloaked planet")
		}
	}
	stranger.SetQuantity(ANTICLOAK, 1)
	for i := 0; i < 300; i++ {
		if !planetVisibleTo(u, 50, stranger) {
			t.Fatalf("anti-cloak failed to reveal the planet")
		}
	}
}

// hidden is not protected: the original's land never checked the cloak, so a
// trader who knows where the planet is can still invade it
func TestCloakedPlanetCanStillBeInvaded(t *testing.T) {
	u, attacker, _, planet := invasionSetup(t, 0, 0)
	planet.SetQuantity(CLOAK, 30)
	if _, err := u.InvadePlanet(attacker, 100); err != nil {
		t.Fatalf("invading a cloaked planet: %v", err)
	}
	if planet.Owner != attacker.Id {
		t.Errorf("undefended cloaked planet was not captured")
	}
	if planet.GetQuantity(CLOAK) != 30 {
		t.Errorf("captured planet lost its cloaks: %d", planet.GetQuantity(CLOAK))
	}
}

func TestPlanetCloakInValueAndReport(t *testing.T) {
	u, _, owner, planet := invasionSetup(t, 0, 0)
	before := u.PlayerValue(owner)
	planet.SetQuantity(CLOAK, 10)
	if got, want := u.PlayerValue(owner)-before, 10*u.ConfigInt("cost_of_cloak", 18000); got != want {
		t.Errorf("10 planetary cloaks added %d to value; want %d", got, want)
	}
	if extra := planet.GetNameExtra(); !strings.Contains(extra, "(Cloaked 95%)") {
		t.Errorf("name extra %q lacks the cloak percentage", extra)
	}
}

func TestPlanetScannerJammedByCloaks(t *testing.T) {
	_, _, _, planet := invasionSetup(t, 10000, 400)

	f, m, jammed := planet.ScanDefenses()
	if jammed || f != 10000 || m != 400 {
		t.Errorf("uncloaked scan: %d/%d jammed=%v; want exact 10000/400", f, m, jammed)
	}

	planet.SetQuantity(CLOAK, 10) // spread 50: within +/-25%
	off := false
	for i := 0; i < 200; i++ {
		f, m, jammed = planet.ScanDefenses()
		if !jammed {
			t.Fatalf("cloaked scan not reported as jammed")
		}
		if f < 7500 || f > 12500 || m < 300 || m > 500 {
			t.Fatalf("scan %d/%d outside +/-25%%", f, m)
		}
		if f != 10000 {
			off = true
		}
	}
	if !off {
		t.Errorf("200 cloaked scans all read exactly true")
	}
}

func TestBattleGroupReconMissesCloakedPlanet(t *testing.T) {
	u, sender, _, planet := invasionSetup(t, 0, 0)
	planet.SetQuantity(CLOAK, 30) // 95%
	misses := 0
	for i := 0; i < 200; i++ {
		fleet := 10
		report := u.battleSector(sender, 50, &fleet, Now().Unix(), false)
		if !strings.Contains(strings.Join(report, "\n"), "Planet:") {
			misses++
		}
	}
	if misses < 150 {
		t.Errorf("recon missed a 95%% cloaked planet only %d of 200 times", misses)
	}
	sender.SetQuantity(ANTICLOAK, 1)
	fleet := 10
	if report := u.battleSector(sender, 50, &fleet, Now().Unix(), false); !strings.Contains(strings.Join(report, "\n"), "Planet:") {
		t.Errorf("anti-cloak recon missed the planet")
	}
}
