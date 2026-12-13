package galwar

import (
	"slices"
	"testing"
)

// Sector excludes (the Computer's [X]): routes that go around named sectors,
// as the original's TradeWarsAuto and port finder did.

// ringUniverse is sectors 1..n in a loop: every pair has two routes.
func ringUniverse(t *testing.T, n int) *UniverseType {
	t.Helper()
	u := linearUniverse(t, n)
	u.Sectors[n].AddWarp(1)
	u.Sectors[1].AddWarp(n)
	return u
}

func TestShortestPathAvoiding(t *testing.T) {
	u := ringUniverse(t, 8)
	check := func(name string, got, want []int) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
	check("no excludes", u.ShortestPathAvoiding(1, 3, nil), []int{1, 2, 3})
	check("same as ShortestPathTo", u.ShortestPathTo(1, 3), []int{1, 2, 3})
	check("around sector 2", u.ShortestPathAvoiding(1, 3, []int{2}), []int{1, 8, 7, 6, 5, 4, 3})
	check("irrelevant exclude", u.ShortestPathAvoiding(1, 3, []int{6}), []int{1, 2, 3})
	// an excluded sector can still be the destination
	check("excluded destination", u.ShortestPathAvoiding(1, 3, []int{3}), []int{1, 2, 3})
	// and the sector you are in doesn't trap you
	check("excluded start", u.ShortestPathAvoiding(1, 3, []int{1}), []int{1, 2, 3})
	// both ways round blocked: no route
	if got := u.ShortestPathAvoiding(1, 5, []int{3, 7}); got != nil {
		t.Errorf("both ways blocked, got %v", got)
	}
	// zero and out-of-range entries are harmless
	check("junk excludes", u.ShortestPathAvoiding(1, 3, []int{0, -4, 999}), []int{1, 2, 3})
}

func TestNearestPortAvoiding(t *testing.T) {
	u := ringUniverse(t, 8)
	addPort := func(name string, sector int) {
		u.Ports.Ports = append(u.Ports.Ports, &Port{ObjectBase: ObjectBase{Name: name, Sector: sector}})
	}
	addPort("Near", 2)
	addPort("Far", 6)

	if sec, dist, name, ok := u.NearestPortAvoiding(1, nil, nil); !ok || sec != 2 || dist != 1 || name != "Near" {
		t.Errorf("no excludes: %d %d %s %v", sec, dist, name, ok)
	}
	// a port in an excluded sector isn't found; the next is reached the other way
	if sec, dist, _, ok := u.NearestPortAvoiding(1, nil, []int{2}); !ok || sec != 6 || dist != 3 {
		t.Errorf("excluding 2: sector %d dist %d ok %v, want 6 at 3", sec, dist, ok)
	}
	// nothing is reached through an excluded sector
	if sec, _, _, ok := u.NearestPortAvoiding(1, nil, []int{2, 7}); ok {
		t.Errorf("excluding 2 and 7 still found sector %d", sec)
	}
	// the sector you are in is always searched
	if sec, dist, _, ok := u.NearestPortAvoiding(2, nil, []int{2}); !ok || sec != 2 || dist != 0 {
		t.Errorf("own excluded sector: %d %d %v", sec, dist, ok)
	}
}

// A battle group flies the excluded route: around the garrison, not into it.
func TestBattleGroupRoutesAroundExcludes(t *testing.T) {
	u := ringUniverse(t, 30)
	me := trader(t, u, "Admiral", 15, 5000)
	rival := trader(t, u, "Rival", 1, 0)
	bg := garrison(t, u, rival, 16, 300, 0) // on the short way to 17

	if _, err := u.LaunchBattleGroup(me, 17, 1000, 16); err != nil {
		t.Fatal(err)
	}
	if got := bg.GetQuantity(FIGHTERS); got != 300 {
		t.Errorf("the group met the garrison it was told to avoid: %d fighters left", got)
	}
	if _, err := u.LaunchBattleGroup(me, 17, 1000); err != nil {
		t.Fatal(err)
	}
	if got := bg.GetQuantity(FIGHTERS); got == 300 {
		t.Error("without excludes the group should take the short way, through the garrison")
	}
	// no way round: refused before a turn or a ship is spent
	u2 := linearUniverse(t, 20)
	solo := trader(t, u2, "Loner", 12, 500)
	if _, err := u2.LaunchBattleGroup(solo, 15, 100, 13); err == nil {
		t.Error("launched with the only route excluded")
	}
	if solo.GetQuantity(FIGHTERS) != 500 || solo.GetQuantity(TURNS) != 1000 {
		t.Errorf("refused launch cost fighters or turns: %d, %d", solo.GetQuantity(FIGHTERS), solo.GetQuantity(TURNS))
	}
}
