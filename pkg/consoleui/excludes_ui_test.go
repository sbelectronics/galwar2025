package consoleui

import (
	"strings"
	"testing"

	"github.com/sbelectronics/galwar/pkg/galwar"
)

// The Computer's [X]: five sector excludes that the autopilot, the finders
// and battle groups route around (COMPUTER.PAS set_excludes).

// ringWorld is sectors 1..n in a loop, with ports in the sectors named.
func ringWorld(t *testing.T, n int, ports ...int) *galwar.UniverseType {
	t.Helper()
	u := galwar.NewUniverse()
	u.SeedDefaultConfig()
	for i := 0; i <= n; i++ {
		u.Sectors = append(u.Sectors, galwar.Sector{Number: i, Warps: []int{}})
	}
	for i := 1; i <= n; i++ {
		next := i%n + 1
		u.Sectors[i].AddWarp(next)
		u.Sectors[next].AddWarp(i)
	}
	for _, s := range ports {
		port := &galwar.Port{}
		port.Name, port.Sector = "Port "+strings.Repeat("I", s), s
		u.Ports.Ports = append(u.Ports.Ports, port)
	}
	return u
}

func TestSetExcludesMenu(t *testing.T) {
	u := ringWorld(t, 12)
	p := addShip(t, u, "Nav", "n@x.com", 3, 0)
	ui, term := session(t, u, p,
		"x",
		"2", "7", // slot 2 = sector 7
		"5", "9999", // no such sector: cleared
		"6", // not a slot: ignored
		"junk",
		"L",
		"q", "q")
	ui.ExecuteComputer()
	term.wants(t, "<Set eXcludes>", "Set which exclude [1..5], [L] to list, [Q] to quit ? ", "Exclude sector number ? ", "2. 7")
	if ui.excludes != [5]int{0, 7, 0, 0, 0} {
		t.Errorf("excludes = %v", ui.excludes)
	}
	if strings.Count(term.text(), "Exclude sector number ? ") != 2 {
		t.Errorf("only slots 1-5 should ask for a sector:\n%s", term.text())
	}
	if strings.Count(term.text(), "1. 0") != 2 {
		t.Errorf("the list should show on entry and on L:\n%s", term.text())
	}

	// Q or Enter at the sector prompt leaves the slot alone; a non-number
	// asks again
	ui2, _ := session(t, u, p, "x", "2", "q", "2", "", "2", "abc", "q", "q", "q")
	ui2.excludes = ui.excludes
	ui2.ExecuteComputer()
	if ui2.excludes != [5]int{0, 7} {
		t.Errorf("backing out changed the slot: %v", ui2.excludes)
	}

	// 0 clears a slot
	ui2, _ = session(t, u, p, "x", "2", "0", "q", "q")
	ui2.excludes = ui.excludes
	ui2.ExecuteComputer()
	if ui2.excludes != [5]int{} {
		t.Errorf("0 should clear the slot: %v", ui2.excludes)
	}
}

// A battle group that can't get round the excludes says so.
func TestBattleGroupExcludeHint(t *testing.T) {
	u := ringWorld(t, 12)
	p := addShip(t, u, "Nav", "n@x.com", 1, 0)
	p.SetQuantity(galwar.FIGHTERS, 500)

	ui, term := session(t, u, p, "6", "10")
	ui.excludes = [5]int{3, 11}
	ui.ExecuteLaunchGroup()
	term.wants(t, "There is no route to that sector!", "Your sector excludes are in effect")
	if p.GetQuantity(galwar.FIGHTERS) != 500 {
		t.Error("a refused launch spent ships")
	}

	// a bad sector number isn't blamed on the excludes
	ui, term = session(t, u, p, "999", "10")
	ui.excludes = [5]int{3, 11}
	ui.ExecuteLaunchGroup()
	term.wants(t, "There is no such sector!")
	term.rejects(t, "excludes")
}

func TestComputerHelpListsExcludes(t *testing.T) {
	u := ringWorld(t, 12)
	p := addShip(t, u, "Nav", "n@x.com", 1, 0)
	ui, term := session(t, u, p, "?", "q")
	ui.ExecuteComputer()
	term.wants(t, "[X] Set sector excludes", "[Q] Quit the computer")
}

func TestSectorFinderHonorsExcludes(t *testing.T) {
	u := ringWorld(t, 8)
	p := addShip(t, u, "Nav", "n@x.com", 1, 0)
	ui, term := session(t, u, p, "x", "1", "2", "q", "a", "3", "q")
	ui.ExecuteComputer()
	term.wants(t, " 1 - 8 - 7 - 6 - 5 - 4 - 3")

	// both ways blocked: no route, and a reminder why
	ui, term = session(t, u, p, "a", "5", "q")
	ui.excludes = [5]int{3, 7}
	ui.ExecuteComputer()
	term.wants(t, "There is no route from sector 1 to sector 5!", "Your sector excludes are in effect")

	// no excludes, no reminder
	cut := ringWorld(t, 8)
	cut.Sectors[8].RemoveWarp(1)
	cut.Sectors[1].RemoveWarp(8)
	cut.Sectors[4].RemoveWarp(5)
	cut.Sectors[5].RemoveWarp(4)
	q := addShip(t, cut, "Nav", "n@x.com", 1, 0)
	ui, term = session(t, cut, q, "a", "6", "q")
	ui.ExecuteComputer()
	term.wants(t, "There is no route from sector 1 to sector 6!")
	term.rejects(t, "excludes")
}

func TestAutopilotHonorsExcludes(t *testing.T) {
	u := ringWorld(t, 8)
	p := addShip(t, u, "Nav", "n@x.com", 1, 0)
	ui, term := session(t, u, p, "3", "n")
	ui.excludes = [5]int{0, 0, 2}
	ui.ExecuteAutopilot()
	term.wants(t, "The shortest path from sector 1 to sector 3 is: 1,8,7,6,5,4,3")

	ui, _ = session(t, u, p, "3", "y")
	ui.excludes = [5]int{0, 0, 2}
	ui.ExecuteAutopilot()
	if ui.input != "m;8;m;7;m;6;m;5;m;4;m;3" {
		t.Errorf("queued course %q", ui.input)
	}

	ui, term = session(t, u, p, "5")
	ui.excludes = [5]int{3, 7}
	ui.ExecuteAutopilot()
	term.wants(t, "There is no route", "Your sector excludes are in effect")
}

func TestPortFinderHonorsExcludes(t *testing.T) {
	u := ringWorld(t, 8, 2, 6)
	p := addShip(t, u, "Nav", "n@x.com", 1, 0)

	ui, term := session(t, u, p, "f", "a", "q")
	ui.ExecuteComputer()
	term.wants(t, "in sector 2 (1 jumps)")

	ui, term = session(t, u, p, "f", "a", "q")
	ui.excludes = [5]int{2}
	ui.ExecuteComputer()
	term.wants(t, "in sector 6 (3 jumps)", "Course: 1, 8, 7, 6")

	ui, term = session(t, u, p, "f", "a", "q")
	ui.excludes = [5]int{2, 7}
	ui.ExecuteComputer()
	term.wants(t, "No reachable port", "Your sector excludes are in effect")
}
