package galwar

import "testing"

// TestFedSpaceGarrisonDeployed checks that deployFederationGarrisons (run each
// nightly maintenance, not at generation) stations the Federation patrol in the
// fed core, with the heaviest garrison at Sol.
func TestFedSpaceGarrisonDeployed(t *testing.T) {
	u := NewUniverse()
	u.Generate(100)
	u.SeedDefaultConfig()
	u.deployFederationGarrisons() // maintenance stations the patrol

	for s := 1; s <= 10; s++ {
		g := u.federationGarrison(s)
		if g == nil || g.GetQuantity(FIGHTERS) <= 0 {
			t.Fatalf("sector %d has no Federation garrison", s)
		}
	}
	if u.federationGarrison(1).GetQuantity(FIGHTERS) <= u.federationGarrison(5).GetQuantity(FIGHTERS) {
		t.Errorf("Sol (sector 1) should carry a heavier garrison than a core sector")
	}
	if g := u.federationGarrison(20); g != nil {
		t.Errorf("no Federation garrison should stand outside the fed core, found one in sector 20")
	}
}

// TestFedSpaceCombatAllowedButPunished is the core of the new model: combat in
// the fed core is no longer banned, but the Federation patrol retaliates, so an
// attacker pays a heavy price a normal-space attack never incurs.
func TestFedSpaceCombatAllowedButPunished(t *testing.T) {
	u, attacker, defender := combatUniverse(t)
	u.deployFederationGarrisons()
	attacker.MoveTo(5)
	defender.MoveTo(5)
	attacker.SetQuantity(FIGHTERS, 3000)
	defender.SetQuantity(FIGHTERS, 100)
	garrisonBefore := u.federationGarrison(5).GetQuantity(FIGHTERS)

	report, err := u.AttackPlayer(attacker, defender.Id, 200)
	if err != nil {
		t.Fatalf("attack in fed space should be allowed now, got: %v", err)
	}
	// the patrol must have engaged: attacker lost far more than the 200 it
	// committed to the duel, and the garrison took losses
	if u.federationGarrison(5) != nil {
		if u.federationGarrison(5).GetQuantity(FIGHTERS) >= garrisonBefore {
			t.Errorf("Federation garrison took no losses; retaliation did not fire")
		}
	}
	if got := attacker.GetQuantity(FIGHTERS); got > 3000-200 {
		t.Errorf("attacker fighters=%d; expected the patrol to have cost it more than the duel alone", got)
	}
	if !containsSub(report, "Federation patrol") {
		t.Errorf("attack report should mention the Federation patrol; got %v", report)
	}
}

// TestFedSpacePassageIsSafe confirms the patrol only punishes aggressors:
// simply moving through a garrisoned sector triggers no combat.
func TestFedSpacePassageIsSafe(t *testing.T) {
	u := NewUniverse()
	u.Generate(100)
	u.SeedDefaultConfig()
	u.deployFederationGarrisons()
	p, err := u.RegisterPlayer("Passerby", "p@example.com", "sub-p")
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	// place the player adjacent to a fed sector and move in; a garrison sits there
	p.MoveTo(1)
	before := p.GetQuantity(FIGHTERS)
	dest := u.Sectors[1].Warps[0]
	report, err := u.MovePlayer(p, dest)
	if err != nil {
		t.Fatalf("move within fed space: %v", err)
	}
	if p.GetQuantity(FIGHTERS) != before || p.IsDead() {
		t.Errorf("peaceful passage through the fed patrol cost fighters (%d -> %d) or killed the player",
			before, p.GetQuantity(FIGHTERS))
	}
	if len(report) != 0 {
		t.Errorf("peaceful fed-space move should be quiet; got combat report %v", report)
	}
}

func containsSub(lines []string, sub string) bool {
	for _, l := range lines {
		for i := 0; i+len(sub) <= len(l); i++ {
			if l[i:i+len(sub)] == sub {
				return true
			}
		}
	}
	return false
}
