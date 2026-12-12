package consoleui

import (
	"strings"
	"testing"

	"github.com/sbelectronics/galwar/pkg/galwar"
)

// colony gives a fresh ship a planet in sector 20 and parks it there.
func colony(t *testing.T, u *galwar.UniverseType, name, email string) (*galwar.Player, *galwar.Planet) {
	t.Helper()
	p := addShip(t, u, name, email, 20, 5000)
	p.SetQuantity(galwar.GENESIS, 1)
	if err := u.UseGenesisDevice(p, 20, name+"'s World"); err != nil {
		t.Fatalf("genesis: %v", err)
	}
	pl, err := u.Planets.GetPlanet(p, 20, galwar.MUST_EXIST)
	if err != nil {
		t.Fatal(err)
	}
	return p, pl
}

func TestPlanetMenuHelpListsNewCommands(t *testing.T) {
	u := displayUniverse(t)
	p, _ := colony(t, u, "Helper", "h@x.com")
	ui, term := session(t, u, p, "?", "l")
	ui.ExecuteLand()
	term.wants(t, "[M] Mine transfer", "[N] Rename planet", "[Z] Cloak transfer", "[F] Fighter transfer")
}

func TestPlanetMenuMineTransfer(t *testing.T) {
	u := displayUniverse(t)
	p, pl := colony(t, u, "Miner", "m@x.com")
	pl.SetQuantity(galwar.MINES, 10)
	p.SetQuantity(galwar.MINES, 50)

	ui, term := session(t, u, p, "m", "40", "l")
	ui.ExecuteLand()

	term.wants(t, "You have 60 mines available (10 on the planet)", "[10]", "40 mines on the planet, 20 aboard your ship.")
	if pl.GetQuantity(galwar.MINES) != 40 || p.GetQuantity(galwar.MINES) != 20 {
		t.Errorf("planet %d ship %d; want 40/20", pl.GetQuantity(galwar.MINES), p.GetQuantity(galwar.MINES))
	}
}

// A bare Enter keeps the planet as it is (the original took it as 0 and
// stripped the planet bare); Q cancels.
func TestPlanetTransferEnterKeepsAndQCancels(t *testing.T) {
	for _, item := range []string{galwar.FIGHTERS, galwar.MINES, galwar.CLOAK} {
		key := map[string]string{galwar.FIGHTERS: "f", galwar.MINES: "m", galwar.CLOAK: "z"}[item]
		for _, answer := range []string{"", "q", "Q"} {
			u := displayUniverse(t)
			p, pl := colony(t, u, "Keeper", "k@x.com")
			pl.SetQuantity(item, 7)
			p.SetQuantity(item, 3)

			ui, term := session(t, u, p, key, answer, "l")
			ui.ExecuteLand()

			if pl.GetQuantity(item) != 7 || p.GetQuantity(item) != 3 {
				t.Errorf("%s with answer %q: planet %d ship %d; want unchanged 7/3", item, answer, pl.GetQuantity(item), p.GetQuantity(item))
			}
			term.rejects(t, "aboard your ship", "no longer cloaked")
		}
	}
}

func TestPlanetMenuMineTransferRefusals(t *testing.T) {
	u := displayUniverse(t)
	p, pl := colony(t, u, "Greedy", "g@x.com")
	p.SetQuantity(galwar.MINES, 5000)

	ui, term := session(t, u, p, "m", "1001", "m", "6000", "m", "-5", "m", "abc", "q", "l")
	ui.ExecuteLand()

	term.wants(t, "Planets may only hold a maximum of 1000 mines.",
		"don't have that many Mines",
		"negative",
		"Please enter a number")
	if pl.GetQuantity(galwar.MINES) != 0 || p.GetQuantity(galwar.MINES) != 5000 {
		t.Errorf("refused transfers moved mines: planet %d ship %d", pl.GetQuantity(galwar.MINES), p.GetQuantity(galwar.MINES))
	}
	if ui.Terminated {
		t.Errorf("a bad answer ended the session")
	}
}

func TestPlanetMenuRename(t *testing.T) {
	u := displayUniverse(t)
	p, pl := colony(t, u, "Namer", "n@x.com")

	// blank cancels; a reserved name and an empty-after-trim name are refused;
	// then a real rename
	ui, term := session(t, u, p, "n", "", "n", "Cabal Stronghold", "n", "  Shiny New Name  ", "l")
	ui.ExecuteLand()

	term.wants(t, "Enter new name of planet:", "That name is reserved.", "Planet renamed.")
	term.rejects(t, "needs a name") // a blank answer cancels quietly
	if pl.Name != "Shiny New Name" {
		t.Errorf("planet name %q; want %q", pl.Name, "Shiny New Name")
	}
	if strings.Count(term.text(), "Planet renamed.") != 1 {
		t.Errorf("expected exactly one successful rename:\n%s", term.text())
	}
}

func TestPlanetMenuCloakTransfer(t *testing.T) {
	u := displayUniverse(t)
	p, pl := colony(t, u, "Shade", "s@x.com")
	p.SetQuantity(galwar.CLOAK, 3)

	// leave 2 (the ship keeps one and stays cloaked), then all 3
	ui, term := session(t, u, p, "z", "2", "z", "3", "l")
	ui.ExecuteLand()

	term.wants(t, "2 cloaking devices on the planet, 1 aboard your ship.",
		"hides it 20% of the time",
		"3 cloaking devices on the planet, 0 aboard your ship.",
		"hides it 30% of the time",
		"Your ship is no longer cloaked.")
	if strings.Count(term.text(), "no longer cloaked") != 1 {
		t.Errorf("the uncloak warning should appear exactly once:\n%s", term.text())
	}
	if pl.GetQuantity(galwar.CLOAK) != 3 || p.IsCloaked() {
		t.Errorf("planet %d cloaks, ship cloaked=%v; want 3 and false", pl.GetQuantity(galwar.CLOAK), p.IsCloaked())
	}

	// over the limit
	p.SetQuantity(galwar.CLOAK, 40)
	ui, term = session(t, u, p, "z", "31", "l")
	ui.ExecuteLand()
	term.wants(t, "Planets may only hold a maximum of 30 cloaking devices.")
	if pl.GetQuantity(galwar.CLOAK) != 3 {
		t.Errorf("refused transfer changed the planet to %d", pl.GetQuantity(galwar.CLOAK))
	}
}

// The planet report and the computer's planetary status keep their columns:
// "Cloaking Device" would overflow the 10-wide item column.
func TestPlanetReportsShowCloaks(t *testing.T) {
	u := displayUniverse(t)
	p, pl := colony(t, u, "Viewer", "v@x.com")
	pl.SetQuantity(galwar.CLOAK, 4)
	pl.GetCommodity(galwar.CLOAK).Prod = 2

	ui, term := session(t, u, p, "l")
	ui.ExecuteLand()
	term.wants(t, "Cloak", "Cloaked: hidden from other traders 40% of the time.")
	term.rejects(t, "Cloaking Device")

	ui, term = session(t, u, p)
	ui.ShowPlanetaryStatus()
	term.wants(t, "Cloaked 40%")
	term.rejects(t, "Cloaking Device")
	for _, line := range strings.Split(term.text(), "\n") {
		if strings.HasPrefix(line, "  Cloak ") && !strings.HasPrefix(line, "  Cloak      ") {
			t.Errorf("cloak row misaligned: %q", line)
		}
	}
}

// Another trader looking at the sector: a 95% cloaked planet is mostly
// missing, and always shown (with its cloak percentage) to an anti-cloak.
func TestSectorDisplayHidesCloakedPlanet(t *testing.T) {
	u := displayUniverse(t)
	_, pl := colony(t, u, "Hider", "hi@x.com")
	pl.SetQuantity(galwar.CLOAK, 30)
	seeker := addShip(t, u, "Seeker", "se@x.com", 20, 5000)

	shown := 0
	for i := 0; i < 200; i++ {
		ui, term := session(t, u, seeker)
		ui.DisplaySector(20)
		if strings.Contains(term.text(), "Hider's World") {
			shown++
			term.wants(t, "(Cloaked 95%)")
		}
	}
	if shown > 40 {
		t.Errorf("95%% cloaked planet shown on %d of 200 displays", shown)
	}

	seeker.SetQuantity(galwar.ANTICLOAK, 1)
	for i := 0; i < 50; i++ {
		ui, term := session(t, u, seeker)
		ui.DisplaySector(20)
		term.wants(t, "Hider's World", "(Cloaked 95%)")
	}
}

// Landing on a hidden planet still invades it - and a Planetary Scanner warns
// that its reading is jammed.
func TestInvadeCloakedPlanetWithScanner(t *testing.T) {
	u := displayUniverse(t)
	_, pl := colony(t, u, "Target", "ta@x.com")
	pl.SetQuantity(galwar.CLOAK, 10)
	pl.SetQuantity(galwar.FIGHTERS, 1000)
	raider := addShip(t, u, "Raider", "ra@x.com", 20, 5000)
	raider.SetQuantity(galwar.PLANETSCANNER, 1)

	ui, term := session(t, u, raider, "n")
	ui.ExecuteLand()
	term.wants(t, "Target's World is held by Target", "Planetary cloaking is interfering with your scanner.", "Planetary Scanner:")

	pl.SetQuantity(galwar.CLOAK, 0)
	ui, term = session(t, u, raider, "n")
	ui.ExecuteLand()
	term.wants(t, "Planetary Scanner: 1000 defending fighters")
	term.rejects(t, "interfering")
}
