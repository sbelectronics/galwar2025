package consoleui

import (
	"strconv"
	"strings"
	"testing"

	"github.com/sbelectronics/galwar/pkg/galwar"
)

// plasmaPair finds two sectors outside the Federation core that aren't linked
// and both have a free warp slot.
func plasmaPair(t *testing.T, u *galwar.UniverseType) (int, int) {
	t.Helper()
	for s := 11; s < len(u.Sectors); s++ {
		if len(u.Sectors[s].Warps) >= 8 {
			continue
		}
		for d := s + 1; d < len(u.Sectors); d++ {
			if !u.Sectors[s].HasWarp(d) && len(u.Sectors[d].Warps) < 8 {
				return s, d
			}
		}
	}
	t.Fatal("no free sector pair")
	return 0, 0
}

// W shows the day's remaining allowance, and a used-up allowance stops the
// command before it asks anything.
func TestPlasmaCommandShowsTheAllowance(t *testing.T) {
	u := displayUniverse(t)
	src, dst := plasmaPair(t, u)
	p := addShip(t, u, "Wirer", "w@x.com", src, 0)
	p.SetQuantity(galwar.PLASMA, 3)

	ui, term := session(t, u, p, "a", strconv.Itoa(dst))
	ui.ExecutePlasma()
	term.wants(t, "Plasma device (3 available; you may use 10 more today)", "A warp now links sectors")
	if !u.Sectors[src].HasWarp(dst) || p.PlasmaUsed != 1 {
		t.Errorf("link %v, PlasmaUsed %d", u.Sectors[src].HasWarp(dst), p.PlasmaUsed)
	}

	p.PlasmaUsed = 10
	ui, term = session(t, u, p, "a", strconv.Itoa(dst+1))
	ui.ExecutePlasma()
	term.wants(t, "you may use 0 more today", "plasma conduits need to recharge")
	term.rejects(t, "(R)emove one")
	if p.GetQuantity(galwar.PLASMA) != 2 {
		t.Errorf("plasma %d; want 2 (the refused use is free)", p.GetQuantity(galwar.PLASMA))
	}

	// with the limit lifted, no allowance is mentioned
	u.SetConfig("plasma_per_day", "0")
	ui, term = session(t, u, p, "")
	ui.ExecutePlasma()
	term.wants(t, "Plasma device (2 available)")
	term.rejects(t, "more today", "recharge")
}

// A refused cut is explained to the player.
func TestPlasmaCommandExplainsARefusedCut(t *testing.T) {
	u := displayUniverse(t)
	src, dst := plasmaPair(t, u)
	// make src a dead end hanging off dst alone
	for _, w := range append([]int{}, u.Sectors[src].Warps...) {
		u.Sectors[src].RemoveWarp(w)
		u.Sectors[w].RemoveWarp(src)
	}
	u.Sectors[src].AddWarp(dst)
	u.Sectors[dst].AddWarp(src)
	p := addShip(t, u, "Cutter", "c@x.com", src, 0)
	p.SetQuantity(galwar.PLASMA, 1)

	ui, term := session(t, u, p, "r", strconv.Itoa(dst))
	ui.ExecutePlasma()
	if !strings.Contains(term.text(), "strand") && !strings.Contains(term.text(), "Federation guards") {
		t.Errorf("refusal not explained:\n%s", term.text())
	}
	if !u.Sectors[src].HasWarp(dst) || p.GetQuantity(galwar.PLASMA) != 1 {
		t.Errorf("the refused cut went through or cost a device")
	}
}

// The guide's "ten a day" matches the default.
func TestGuidePlasmaLimitsAccurate(t *testing.T) {
	text := strings.Join(strings.Fields(guideText()), " ")
	u := galwar.NewUniverse()
	u.SeedDefaultConfig()
	if n := u.ConfigInt("plasma_per_day", -1); n != 10 {
		t.Fatalf("plasma_per_day default is %d: update the guide and this test", n)
	}
	for _, want := range []string{"a trader may use ten a day", "leave sectors stranded", "the warps around them"} {
		if !strings.Contains(text, want) {
			t.Errorf("guide is missing %q", want)
		}
	}
}
