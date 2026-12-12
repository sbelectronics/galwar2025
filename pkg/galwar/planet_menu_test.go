package galwar

import "testing"

func TestPlanetMineTransfer(t *testing.T) {
	u, _, owner, planet := invasionSetup(t, 0, 10)
	owner.SetQuantity(MINES, 50)

	// leave 40: 30 move from the ship to the planet
	if err := u.TransferSet(owner, 50, MINES, 40); err != nil {
		t.Fatalf("leave 40: %v", err)
	}
	if planet.GetQuantity(MINES) != 40 || owner.GetQuantity(MINES) != 20 {
		t.Errorf("after leave 40: planet %d ship %d; want 40/20", planet.GetQuantity(MINES), owner.GetQuantity(MINES))
	}

	// leave 0: everything comes back aboard
	if err := u.TransferSet(owner, 50, MINES, 0); err != nil {
		t.Fatalf("leave 0: %v", err)
	}
	if planet.GetQuantity(MINES) != 0 || owner.GetQuantity(MINES) != 60 {
		t.Errorf("after leave 0: planet %d ship %d; want 0/60", planet.GetQuantity(MINES), owner.GetQuantity(MINES))
	}

	// more than ship + planet hold
	if err := u.TransferSet(owner, 50, MINES, 61); err == nil {
		t.Errorf("leaving 61 of 60 mines succeeded")
	}
}

func TestPlanetMineTransferLimit(t *testing.T) {
	u, _, owner, planet := invasionSetup(t, 0, 0)
	u.SetConfig("planet_max_mines", "100")
	owner.SetQuantity(MINES, 500)

	if err := u.TransferSet(owner, 50, MINES, 101); err == nil {
		t.Errorf("leaving 101 mines past a limit of 100 succeeded")
	}
	if planet.GetQuantity(MINES) != 0 || owner.GetQuantity(MINES) != 500 {
		t.Errorf("refused transfer moved mines: planet %d ship %d", planet.GetQuantity(MINES), owner.GetQuantity(MINES))
	}
	if err := u.TransferSet(owner, 50, MINES, 100); err != nil {
		t.Errorf("leaving exactly the limit: %v", err)
	}

	// a planet already over the limit keeps what it has, may shed some,
	// but may not gain more
	planet.SetQuantity(MINES, 150)
	if err := u.TransferSet(owner, 50, MINES, 150); err != nil {
		t.Errorf("keeping 150 on an over-limit planet: %v", err)
	}
	if err := u.TransferSet(owner, 50, MINES, 151); err == nil {
		t.Errorf("adding to an over-limit planet succeeded")
	}
	if err := u.TransferSet(owner, 50, MINES, 120); err != nil {
		t.Errorf("shedding mines from an over-limit planet: %v", err)
	}

	// fighters are not limited by the mine cap
	owner.SetQuantity(FIGHTERS, 5000)
	if err := u.TransferSet(owner, 50, FIGHTERS, 5000); err != nil {
		t.Errorf("fighter transfer hit the mine limit: %v", err)
	}
}

func TestRenamePlanet(t *testing.T) {
	u, attacker, owner, planet := invasionSetup(t, 0, 0)

	if err := u.RenamePlanet(owner, 50, "  New Haven  "); err != nil {
		t.Fatalf("rename: %v", err)
	}
	if planet.Name != "New Haven" {
		t.Errorf("name %q; want %q", planet.Name, "New Haven")
	}

	// someone else can't rename it
	if err := u.RenamePlanet(attacker, 50, "Stolen"); err == nil {
		t.Errorf("a non-owner renamed the planet")
	}
	// no planet in the sector
	owner.MoveTo(60)
	if err := u.RenamePlanet(owner, 60, "Nowhere"); err == nil {
		t.Errorf("renamed a planet in an empty sector")
	}
	owner.MoveTo(50)

	for _, bad := range []string{"", "   ", "cabal stronghold", "Renegade Nest"} {
		if err := u.RenamePlanet(owner, 50, bad); err == nil {
			t.Errorf("rename to %q succeeded", bad)
		}
	}
	if planet.Name != "New Haven" {
		t.Errorf("a refused rename changed the name to %q", planet.Name)
	}
}

func TestGenesisRefusesFactionNames(t *testing.T) {
	u := NewUniverse()
	u.Generate(100)
	u.SeedDefaultConfig()
	p, _ := u.RegisterPlayer("Founder", "f@example.com", "sf")
	p.MoveTo(50)
	p.SetQuantity(GENESIS, 1)
	if err := u.UseGenesisDevice(p, 50, "Cabal Stronghold"); err == nil {
		t.Fatalf("genesis named a planet after the Cabal stronghold")
	}
	if p.GetQuantity(GENESIS) != 1 {
		t.Errorf("a refused genesis used up the device")
	}
}
