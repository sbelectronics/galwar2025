package galwar

import (
	"io"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"
)

// TestPlanetCloakRolloutRehearsal previews what planetary cloaks will do to a
// real world in its first nights. It is skipped unless GALWAR_TEST_DB names a
// copy of a world database:
//
//	GALWAR_TEST_DB=/path/to/galwar-backup.db go test ./pkg/galwar -run TestPlanetCloakRolloutRehearsal -v
//
// The file is never opened in place: a temp copy is loaded, and only the
// nightly cloak production is fast-forwarded (no trading, compounding, or
// faction moves), so the numbers isolate this feature. It reports how many
// planets cloak and how fast, and how player values, the Federation tax, and
// the Cabal's ceiling move. It fails only if the world won't load or the
// production rule misbehaves (more than the limit, or a negative count).
func TestPlanetCloakRolloutRehearsal(t *testing.T) {
	src := os.Getenv("GALWAR_TEST_DB")
	if src == "" {
		t.Skip("set GALWAR_TEST_DB to a copy of a world database to preview planetary cloaks on it")
	}
	path := filepath.Join(t.TempDir(), "rehearsal.db")
	in, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	out, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
	in.Close()
	out.Close()

	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	u := NewUniverse()
	if ok, err := store.LoadUniverse(u); err != nil || !ok {
		t.Fatalf("load: ok=%v err=%v", ok, err)
	}

	// judge activity as of the world's own last login, not today's clock, so
	// an old backup isn't read as everyone dormant
	var last int64
	for _, p := range u.Players.Players {
		if !p.IsNPC() && p.LastSeen > last {
			last = p.LastSeen
		}
	}
	now := time.Unix(last, 0)
	maxCloaks := u.ConfigInt("planet_max_cloaks", 30)

	type snap struct {
		value map[PlayerId]int
		tax   map[PlayerId]float64
		cabal int
	}
	measure := func() snap {
		s := snap{value: map[PlayerId]int{}, tax: map[PlayerId]float64{}}
		for _, p := range u.Players.Players {
			if p.IsNPC() || p.IsDead() {
				continue
			}
			s.value[p.Id] = u.PlayerValue(p)
			s.tax[p.Id] = u.FedTaxFactor(p, now)
		}
		_, leader, _ := u.factionMetrics(now)
		s.cabal = u.cabalFighterCeiling(leader)
		return s
	}

	// the planets as they stand
	producing, already, playerOwned := 0, 0, 0
	nightsToMax := map[string]int{}
	for _, pl := range u.Planets.Planets {
		if owner := u.Players.GetById(pl.Owner); owner != nil && !owner.IsNPC() {
			playerOwned++
		}
		if pl.GetQuantity(CLOAK) > 0 {
			already++
		}
		ore, org, eqp := pl.GetCommodity(ORE), pl.GetCommodity(ORGANICS), pl.GetCommodity(EQUIPMENT)
		if ore == nil || org == nil || eqp == nil {
			continue
		}
		if rate := productionIndex(ore, org, eqp) / cloakUnits; rate > 0 {
			producing++
			nightsToMax[pl.Name] = (maxCloaks - pl.GetQuantity(CLOAK) + rate - 1) / rate
		}
	}
	t.Logf("%d planets (%d player-owned); %d already hold cloaks; %d will make cloaks nightly", len(u.Planets.Planets), playerOwned, already, producing)

	before := measure()
	for night := 1; night <= 7; night++ {
		for _, pl := range u.Planets.Planets {
			growPlanetCloaks(pl, maxCloaks)
			if q := pl.GetQuantity(CLOAK); q < 0 || q > maxCloaks {
				t.Fatalf("night %d: %s holds %d cloaks (limit %d)", night, pl.Name, q, maxCloaks)
			}
		}
		if night != 1 && night != 3 && night != 7 {
			continue
		}
		hidden := map[int]int{} // chance -> planets
		for _, pl := range u.Planets.Planets {
			if c := pl.CloakChance(); c > 0 {
				hidden[c]++
			}
		}
		chances := make([]int, 0, len(hidden))
		for c := range hidden {
			chances = append(chances, c)
		}
		sort.Sort(sort.Reverse(sort.IntSlice(chances)))
		var parts []string
		for _, c := range chances {
			parts = append(parts, itoa(hidden[c])+" at "+itoa(c)+"%")
		}
		t.Logf("after night %d: cloaked planets %v", night, parts)
	}
	after := measure()

	type row struct {
		name                string
		before, after       int
		taxBefore, taxAfter float64
	}
	var rows []row
	for _, p := range u.Players.Players {
		if v, ok := before.value[p.Id]; ok {
			rows = append(rows, row{p.Name, v, after.value[p.Id], before.tax[p.Id], after.tax[p.Id]})
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].after > rows[j].after })
	t.Logf("top traders after a week of cloak production (value, Federation price factor):")
	for i, r := range rows {
		if i == 10 {
			break
		}
		t.Logf("  %-20s value %12d -> %12d (%+6.1f%%)   price x%.2f -> x%.2f",
			r.name, r.before, r.after, 100*float64(r.after-r.before)/float64(max(r.before, 1)), r.taxBefore, r.taxAfter)
	}
	t.Logf("Cabal stronghold ceiling: %d -> %d fighters", before.cabal, after.cabal)
}
