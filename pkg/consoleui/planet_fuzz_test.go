package consoleui

import (
	"math/rand"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/sbelectronics/galwar/pkg/galwar"
	"github.com/sbelectronics/galwar/pkg/moderation"
)

// fuzzToken is a planet-menu command or a prompt answer: menu keys, the
// edges of the transfer dialogs (0, negatives, the limits and one past them,
// huge numbers), names good and bad, and junk.
func fuzzToken(rng *rand.Rand) string {
	pool := []string{
		"f", "m", "z", "n", "1", "2", "3", "t", "v", "?", "b", "x", "",
		"q", "Q", "y", "n", "0", "-1", "-999999", "1", "29", "30", "31", "999",
		"1000", "1001", "5000", "99999999999999999999", "9223372036854775807",
		"  12  ", "1e3", "0x10", "Cabal Stronghold", "renegade nest", "   ",
		"Good Name", "  Padded Name  ", strings.Repeat("a", 80), "\t", "l",
	}
	if rng.Intn(4) == 0 {
		return strconv.Itoa(rng.Intn(2000) - 100)
	}
	return pool[rng.Intn(len(pool))]
}

// TestPlanetMenuFuzz drives thousands of random scripts through a landed
// planet's menu and checks the world after each: nothing is created or
// destroyed by moving it between ship and planet, the planet's mine and
// cloak limits hold, no count goes negative, and the planet keeps a valid
// name. A panic fails the test outright. For a long soak, vary the seed and
// count: FUZZ_SEED=7 FUZZ_ITERS=50000 go test ./pkg/consoleui -run PlanetMenuFuzz
func TestPlanetMenuFuzz(t *testing.T) {
	seed, iterations := int64(20261210), 3000
	if s, err := strconv.ParseInt(os.Getenv("FUZZ_SEED"), 10, 64); err == nil {
		seed = s
	}
	if n, err := strconv.Atoi(os.Getenv("FUZZ_ITERS")); err == nil && n > 0 {
		iterations = n
	}
	rng := rand.New(rand.NewSource(seed))
	items := []string{galwar.FIGHTERS, galwar.MINES, galwar.CLOAK, galwar.ORE, galwar.ORGANICS, galwar.EQUIPMENT}
	moved := map[string]int{} // iterations in which each item changed hands
	renamed := 0
	defer func() {
		// guard against a vacuous fuzz: the scripts must actually reach the
		// dialogs, not bounce off the menu
		for _, it := range items[:3] {
			if moved[it] < iterations/20 {
				t.Errorf("%s changed hands in only %d of %d iterations", it, moved[it], iterations)
			}
		}
		if renamed < iterations/50 {
			t.Errorf("the planet was renamed in only %d of %d iterations", renamed, iterations)
		}
		t.Logf("changed hands: %v; renamed %d of %d", moved, renamed, iterations)
	}()
	for iter := 0; iter < iterations; iter++ {
		u := displayUniverse(t)
		p, pl := colony(t, u, "Fuzz", "fz@x.com")
		p.SetQuantity(galwar.HOLDS, 100)
		for _, it := range items[:3] {
			pl.SetQuantity(it, rng.Intn(40))
			p.SetQuantity(it, rng.Intn(60))
		}
		if rng.Intn(5) == 0 { // a planet over its limits (they were lowered)
			pl.SetQuantity(galwar.CLOAK, 35)
			pl.SetQuantity(galwar.MINES, 1200)
		}
		for _, it := range items[3:] {
			pl.SetQuantity(it, rng.Intn(50))
			p.SetQuantity(it, rng.Intn(20))
		}
		startPlanetCloaks, startPlanetMines := pl.GetQuantity(galwar.CLOAK), pl.GetQuantity(galwar.MINES)
		startName := pl.Name
		total, startOnPlanet := map[string]int{}, map[string]int{}
		for _, it := range items {
			total[it] = pl.GetQuantity(it) + p.GetQuantity(it)
			startOnPlanet[it] = pl.GetQuantity(it)
		}

		// mostly command-then-answer pairs, so the dialogs are reached with a
		// number in hand, with free noise in between
		script := make([]string, 0, 81)
		for i := rng.Intn(40); i >= 0; i-- {
			if rng.Intn(3) == 0 {
				script = append(script, fuzzToken(rng))
				continue
			}
			key := []string{"f", "m", "z", "z", "n", "1", "t"}[rng.Intn(7)]
			answer := fuzzToken(rng)
			if key != "n" && rng.Intn(2) == 0 {
				answer = strconv.Itoa(rng.Intn(120) - 10)
			}
			script = append(script, key, answer)
		}
		script = append(script, "l")

		ui, _ := session(t, u, p, script...)
		ui.ExecuteLand()

		fail := func(format string, args ...any) {
			t.Helper()
			t.Fatalf("iteration %d, script %q: "+format, append([]any{iter, script}, args...)...)
		}
		for _, it := range items {
			if pl.GetQuantity(it) < 0 || p.GetQuantity(it) < 0 {
				fail("negative %s: planet %d ship %d", it, pl.GetQuantity(it), p.GetQuantity(it))
			}
			// cargo ("t") goes to the planet and "1/2/3" comes back: still conserved
			if got := pl.GetQuantity(it) + p.GetQuantity(it); got != total[it] {
				fail("%s not conserved: %d -> %d", it, total[it], got)
			}
		}
		if c := pl.GetQuantity(galwar.CLOAK); c > max(30, startPlanetCloaks) {
			fail("planet holds %d cloaks (limit 30, started %d)", c, startPlanetCloaks)
		}
		if m := pl.GetQuantity(galwar.MINES); m > max(1000, startPlanetMines) {
			fail("planet holds %d mines (limit 1000, started %d)", m, startPlanetMines)
		}
		if p.GetFreeHolds() < 0 {
			fail("ship cargo overflows its holds: %d free", p.GetFreeHolds())
		}
		if pl.Name != strings.TrimSpace(pl.Name) || moderation.CheckPlanetName(pl.Name) != nil {
			fail("planet has an invalid name %q", pl.Name)
		}
		if strings.EqualFold(pl.Name, "Cabal Stronghold") || strings.EqualFold(pl.Name, "Renegade Nest") {
			fail("planet took a reserved name %q", pl.Name)
		}
		for _, it := range items {
			if pl.GetQuantity(it) != startOnPlanet[it] {
				moved[it]++
			}
		}
		if pl.Name != startName {
			renamed++
		}
	}
}
