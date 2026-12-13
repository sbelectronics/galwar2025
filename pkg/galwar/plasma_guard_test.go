package galwar

import (
	"database/sql"
	"math/rand"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Plasma guardrails: no cut may strand a sector, the Federation's border ring
// can't be cut, a daily allowance, an audit/news trail, and the nightly
// Auto-Relinker as a backstop.

// plasmaWorld is a generated galaxy with a rich trader who has endless
// plasma devices and turns.
func plasmaWorld(t *testing.T, sectors int) (*UniverseType, *Player) {
	t.Helper()
	u := NewUniverse()
	u.Generate(sectors)
	u.SeedDefaultConfig()
	p, err := u.RegisterPlayer("Rewirer", "r@example.com", "")
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	p.SetQuantity(PLASMA, 1_000_000)
	p.SetQuantity(TURNS, 1_000_000)
	return u, p
}

// unreachable lists the sectors that can't be reached from sector 1.
func unreachable(u *UniverseType) []int {
	seen := make([]bool, len(u.Sectors))
	seen[1] = true
	queue := []int{1}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, w := range u.Sectors[cur].Warps {
			if !seen[w] {
				seen[w] = true
				queue = append(queue, w)
			}
		}
	}
	var out []int
	for s := 1; s < len(u.Sectors); s++ {
		if !seen[s] {
			out = append(out, s)
		}
	}
	return out
}

// noWayBack lists the sectors from which sector 1 can't be reached - a
// trader there is trapped even if the sector can be seen from Sol.
func noWayBack(u *UniverseType) []int {
	seen := make([]bool, len(u.Sectors))
	seen[1] = true
	queue := []int{1}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for s := 1; s < len(u.Sectors); s++ {
			if !seen[s] && u.Sectors[s].HasWarp(cur) {
				seen[s] = true
				queue = append(queue, s)
			}
		}
	}
	var out []int
	for s := 1; s < len(u.Sectors); s++ {
		if !seen[s] {
			out = append(out, s)
		}
	}
	return out
}

// oneWay lists the warps with no return warp, as "from->to" pairs.
func oneWay(u *UniverseType) map[[2]int]bool {
	out := map[[2]int]bool{}
	for s := range u.Sectors {
		for _, w := range u.Sectors[s].Warps {
			if !u.Sectors[w].HasWarp(s) {
				out[[2]int{s, w}] = true
			}
		}
	}
	return out
}

// interiorSector finds a sector outside the core and its border ring.
func interiorSector(t *testing.T, u *UniverseType, from int) int {
	t.Helper()
	for s := from; s < len(u.Sectors); s++ {
		if s > 10 && !u.fedBorder(s) {
			return s
		}
	}
	t.Fatal("no interior sector")
	return 0
}

func warpCount(u *UniverseType) int {
	n := 0
	for i := range u.Sectors {
		n += len(u.Sectors[i].Warps)
	}
	return n
}

// The trap: cutting every exit from a trader's sector. All but the last cut
// go through (the sector still hangs on by one warp); the last is refused,
// and a refusal costs nothing.
func TestPlasmaCannotTrapASector(t *testing.T) {
	u, p := plasmaWorld(t, 1000)
	u.SetConfig("plasma_per_day", "0")
	victim := interiorSector(t, u, 100)
	// give the victim's sector a few exits, none into the border ring
	for len(u.Sectors[victim].Warps) < 4 {
		n := interiorSector(t, u, 200+len(u.Sectors[victim].Warps)*7)
		u.Sectors[victim].AddWarp(n)
		u.Sectors[n].AddWarp(victim)
	}
	if len(unreachable(u)) != 0 {
		t.Fatal("test setup: galaxy not connected")
	}
	p.MoveTo(victim)
	exits := append([]int{}, u.Sectors[victim].Warps...)
	refused := 0
	for _, w := range exits {
		if u.fedBorder(w) {
			continue
		}
		plasma, turns, used, audits := p.GetQuantity(PLASMA), p.GetQuantity(TURNS), p.PlasmaUsed, len(u.Audit)
		if _, err := u.UsePlasma(p, PlasmaRemove, w); err != nil {
			refused++
			if !strings.Contains(err.Error(), "strand") {
				t.Errorf("cut %d->%d refused for the wrong reason: %v", victim, w, err)
			}
			if p.GetQuantity(PLASMA) != plasma || p.GetQuantity(TURNS) != turns || p.PlasmaUsed != used || len(u.Audit) != audits {
				t.Errorf("a refused cut charged the trader or left a trail")
			}
		}
	}
	if refused == 0 {
		t.Errorf("every exit from sector %d was cut", victim)
	}
	if len(u.Sectors[victim].Warps) == 0 {
		t.Errorf("sector %d was left with no warps", victim)
	}
	if lost := unreachable(u); len(lost) != 0 {
		t.Errorf("cuts stranded sectors %v", lost)
	}
}

// The wall: cutting the Federation core off from the galaxy by severing
// every warp out of its border ring. Every such cut is refused, so the
// core keeps all its entrances.
func TestPlasmaCannotWallOffTheCore(t *testing.T) {
	u, p := plasmaWorld(t, 1000)
	u.SetConfig("plasma_per_day", "0")
	before := warpCount(u)
	tried := 0
	for s := 11; s < len(u.Sectors); s++ {
		if !u.fedBorder(s) {
			continue
		}
		p.MoveTo(s)
		for _, w := range append([]int{}, u.Sectors[s].Warps...) {
			if w <= 10 {
				continue
			}
			tried++
			_, err := u.UsePlasma(p, PlasmaRemove, w)
			if err == nil || !strings.Contains(err.Error(), "Federation guards") {
				t.Errorf("cut %d->%d out of the border ring: err=%v", s, w, err)
			}
		}
		// and from the far side
		for _, w := range append([]int{}, u.Sectors[s].Warps...) {
			if w <= 10 || u.fedBorder(w) {
				continue
			}
			p.MoveTo(w)
			if _, err := u.UsePlasma(p, PlasmaRemove, s); err == nil {
				t.Errorf("cut %d->%d into the border ring from outside", w, s)
			}
		}
	}
	if tried == 0 {
		t.Fatal("test setup: no border-ring warps to try")
	}
	if warpCount(u) != before {
		t.Errorf("the border ring lost warps")
	}
	// adding warps to the ring is still allowed
	ring := 0
	for s := 11; s < len(u.Sectors) && ring == 0; s++ {
		if u.fedBorder(s) && len(u.Sectors[s].Warps) < 8 {
			ring = s
		}
	}
	if ring != 0 {
		far := interiorSector(t, u, 500)
		for u.Sectors[far].HasWarp(ring) || len(u.Sectors[far].Warps) >= 8 {
			far = interiorSector(t, u, far+1)
		}
		p.MoveTo(far)
		if _, err := u.UsePlasma(p, PlasmaAdd, ring); err != nil {
			t.Errorf("adding a warp into the border ring: %v", err)
		}
	}
}

// Fuzz: a trader with unlimited plasma hacks at random warps all over a
// galaxy. Whatever goes through, every sector stays reachable from Sol and
// the warp map stays two-way.
func TestPlasmaRandomRewiringNeverSplitsTheGalaxy(t *testing.T) {
	for seed := int64(1); seed <= 5; seed++ {
		rand.Seed(seed)
		u, p := plasmaWorld(t, 600)
		u.SetConfig("plasma_per_day", "0")
		startOneWay := oneWay(u)
		if trapped := noWayBack(u); len(trapped) != 0 {
			t.Fatalf("seed %d: generation left no way back from %v", seed, trapped)
		}
		cuts, adds := 0, 0
		for i := 0; i < 4000; i++ {
			src := 11 + rand.Intn(len(u.Sectors)-11)
			p.MoveTo(src)
			if rand.Intn(4) == 0 {
				if _, err := u.UsePlasma(p, PlasmaAdd, 11+rand.Intn(len(u.Sectors)-11)); err == nil {
					adds++
				}
				continue
			}
			ws := u.Sectors[src].Warps
			if len(ws) == 0 {
				t.Fatalf("seed %d: sector %d has no warps", seed, src)
			}
			if _, err := u.UsePlasma(p, PlasmaRemove, ws[rand.Intn(len(ws))]); err == nil {
				cuts++
			}
		}
		if lost := unreachable(u); len(lost) != 0 {
			t.Fatalf("seed %d: %d cuts, %d adds stranded %v", seed, cuts, adds, lost)
		}
		if trapped := noWayBack(u); len(trapped) != 0 {
			t.Fatalf("seed %d: no way back to Sol from %v", seed, trapped)
		}
		// generation can leave a stray one-way warp; plasma must never add one
		for w := range oneWay(u) {
			if !startOneWay[w] {
				t.Fatalf("seed %d: plasma left a new one-way warp %d->%d", seed, w[0], w[1])
			}
		}
		if cuts < 200 {
			t.Errorf("seed %d: only %d cuts went through; the fuzz isn't exercising cuts", seed, cuts)
		}
		t.Logf("seed %d: %d cuts and %d adds, galaxy still whole", seed, cuts, adds)
	}
}

// plasma_per_day: ten uses a day by default, refusals free, a new allowance
// each night, the count survives death, and 0 means no limit.
func TestPlasmaDailyAllowance(t *testing.T) {
	saved := Now
	defer func() { Now = saved }()
	day := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	Now = func() time.Time { return day }

	u, p := plasmaWorld(t, 300)
	u.SetConfig("cabal_wake_value", "999999999999") // a lone rich trader would wake the Cabal
	u.RunDailyMaintenance(Now())                    // establish today
	p.SetQuantity(PLASMA, 100)
	p.SetQuantity(TURNS, 1000)
	src := interiorSector(t, u, 50)
	p.MoveTo(src)
	nextTarget := src
	use := func() error {
		for {
			nextTarget = interiorSector(t, u, nextTarget+1)
			if !u.Sectors[src].HasWarp(nextTarget) && len(u.Sectors[nextTarget].Warps) < 8 {
				break
			}
		}
		if len(u.Sectors[src].Warps) >= 8 {
			// make room with a cut that is always safe (just-added links
			// have the rest of the map behind them)
			for _, w := range u.Sectors[src].Warps {
				if u.connectedWithout(src, w) && !u.fedBorder(w) {
					u.Sectors[src].RemoveWarp(w)
					u.Sectors[w].RemoveWarp(src)
					break
				}
			}
		}
		_, err := u.UsePlasma(p, PlasmaAdd, nextTarget)
		return err
	}
	for i := 0; i < 10; i++ {
		if err := use(); err != nil {
			t.Fatalf("use %d of 10: %v", i+1, err)
		}
	}
	if p.PlasmaUsed != 10 || u.PlasmaRoom(p) != 0 {
		t.Fatalf("after 10 uses: PlasmaUsed=%d room=%d", p.PlasmaUsed, u.PlasmaRoom(p))
	}
	plasma, turns := p.GetQuantity(PLASMA), p.GetQuantity(TURNS)
	err := use()
	if err == nil || !strings.Contains(err.Error(), "10 plasma devices a day") {
		t.Fatalf("the 11th use: %v", err)
	}
	if p.GetQuantity(PLASMA) != plasma || p.GetQuantity(TURNS) != turns {
		t.Errorf("a refused 11th use charged the trader")
	}

	// dying doesn't refill it
	u.KillPlayer(p, Now().Unix())
	p.DiedAt = 0
	p.MoveTo(src)
	if u.PlasmaRoom(p) != 0 {
		t.Errorf("death reset the plasma allowance")
	}

	// the night does
	day = day.Add(24 * time.Hour)
	if !u.RunDailyMaintenance(Now()) {
		t.Fatal("maintenance didn't run")
	}
	if p.PlasmaUsed != 0 || u.PlasmaRoom(p) != 10 {
		t.Errorf("after maintenance: PlasmaUsed=%d room=%d", p.PlasmaUsed, u.PlasmaRoom(p))
	}

	// the sysop can change or lift the limit
	u.SetConfig("plasma_per_day", "2")
	p.PlasmaUsed = 2
	if err := use(); err == nil {
		t.Errorf("plasma_per_day=2 allowed a third use")
	}
	u.SetConfig("plasma_per_day", "0")
	p.PlasmaUsed = 500
	if err := use(); err != nil {
		t.Errorf("plasma_per_day=0 still limited: %v", err)
	}
}

// Every use is audited, and owners of planets and defense forces at either
// end hear about it; the user and NPC factions get no news.
func TestPlasmaLeavesATrail(t *testing.T) {
	u, p := plasmaWorld(t, 300)
	src := interiorSector(t, u, 50)
	dst := interiorSector(t, u, 120)
	for u.Sectors[src].HasWarp(dst) || len(u.Sectors[dst].Warps) >= 8 {
		dst = interiorSector(t, u, dst+1)
	}
	for len(u.Sectors[src].Warps) >= 8 {
		w := u.Sectors[src].Warps[0]
		u.Sectors[src].RemoveWarp(w)
		u.Sectors[w].RemoveWarp(src)
	}
	owner, err := u.RegisterPlayer("Settler", "s@example.com", "")
	if err != nil {
		t.Fatal(err)
	}
	owner.SetQuantity(GENESIS, 1)
	if err := u.UseGenesisDevice(owner, dst, "Quiet Acres"); err != nil {
		t.Fatalf("genesis: %v", err)
	}
	guard, err := u.RegisterPlayer("Picket", "k@example.com", "")
	if err != nil {
		t.Fatal(err)
	}
	guard.SetQuantity(FIGHTERS, 50)
	if err := u.AdjustBattlegroup(guard, src, FIGHTERS, 50); err != nil {
		t.Fatalf("battlegroup: %v", err)
	}
	u.TakeNews(owner.Id)
	u.TakeNews(guard.Id)
	u.TakeNews(p.Id)

	p.MoveTo(src)
	if _, err := u.UsePlasma(p, PlasmaAdd, dst); err != nil {
		t.Fatalf("add: %v", err)
	}
	last := u.Audit[len(u.Audit)-1]
	if last.Actor != "Rewirer" || last.Action != "plasma" || !strings.Contains(last.Detail, "added") {
		t.Errorf("audit entry = %+v", last)
	}
	for _, who := range []*Player{owner, guard} {
		news := strings.Join(u.TakeNews(who.Id), "\n")
		if !strings.Contains(news, "Rewirer added the warp") {
			t.Errorf("%s's news = %q", who.Name, news)
		}
	}
	if news := u.TakeNews(p.Id); len(news) != 0 {
		t.Errorf("the trader was told about their own plasma use: %q", news)
	}

	// a cut is reported the same way (the new link has the rest of the map
	// behind it on both sides, so cutting it strands nothing)
	if _, err := u.UsePlasma(p, PlasmaRemove, dst); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if last := u.Audit[len(u.Audit)-1]; !strings.Contains(last.Detail, "severed") {
		t.Errorf("audit entry = %+v", last)
	}
	if news := strings.Join(u.TakeNews(owner.Id), "\n"); !strings.Contains(news, "severed the warp") {
		t.Errorf("planet owner's news = %q", news)
	}
}

// The nightly Auto-Relinker rejoins sectors cut off from the galaxy (as a
// world damaged before these rules might be), tells the people there, and
// never links into the Federation core.
func TestNightlyRelinkerRejoinsStrandedSectors(t *testing.T) {
	saved := Now
	defer func() { Now = saved }()
	day := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	Now = func() time.Time { return day }

	u, p := plasmaWorld(t, 400)
	u.RunDailyMaintenance(Now())
	if len(unreachable(u)) != 0 {
		t.Fatal("test setup: galaxy not connected")
	}

	// a quiet night changes nothing
	before := warpCount(u)
	audits := len(u.Audit)
	day = day.Add(24 * time.Hour)
	u.RunDailyMaintenance(Now())
	if warpCount(u) != before {
		t.Errorf("the relinker rewired a whole galaxy")
	}
	for _, a := range u.Audit[audits:] {
		if a.Action == "relink" {
			t.Errorf("relink audited on a quiet night: %+v", a)
		}
	}

	// strand two islands by hand: a lone sector with a trader in it, and a
	// two-sector pocket
	lone := interiorSector(t, u, 100)
	a := interiorSector(t, u, 200)
	b := interiorSector(t, u, a+1)
	for _, s := range []int{lone, a, b} {
		clearWarps(u, s)
	}
	u.Sectors[a].AddWarp(b)
	u.Sectors[b].AddWarp(a)
	p.MoveTo(lone)
	u.TakeNews(p.Id)
	if got := len(unreachable(u)); got != 3 {
		t.Fatalf("test setup: %d sectors stranded; want 3", got)
	}

	day = day.Add(24 * time.Hour)
	audits = len(u.Audit)
	u.RunDailyMaintenance(Now())
	if lost := unreachable(u); len(lost) != 0 {
		t.Fatalf("still stranded after maintenance: %v", lost)
	}
	relinks := 0
	for _, e := range u.Audit[audits:] {
		if e.Action == "relink" {
			relinks++
		}
	}
	if relinks != 2 {
		t.Errorf("%d relinks audited; want 2 (one per island)", relinks)
	}
	for _, s := range []int{lone, a, b} {
		for _, w := range u.Sectors[s].Warps {
			if w <= 10 {
				t.Errorf("the relinker linked sector %d into the Federation core (%d)", s, w)
			}
		}
	}
	if news := strings.Join(u.TakeNews(p.Id), "\n"); !strings.Contains(news, "re-builders") {
		t.Errorf("the stranded trader wasn't told: %q", news)
	}
}

// Generated galaxies are always whole (the relinker at generation).
func TestGeneratedGalaxyIsConnected(t *testing.T) {
	for _, n := range []int{20, 100, 1000, 2000} {
		for seed := int64(1); seed <= 3; seed++ {
			rand.Seed(seed)
			u := NewUniverse()
			u.Generate(n)
			if lost := unreachable(u); len(lost) != 0 {
				t.Errorf("Generate(%d) seed %d stranded %v", n, seed, lost)
			}
		}
	}
}

// Opening a version-8 database (the build before plasma limits) migrates it
// to the current version and loses nothing: the world loads exactly as the
// same world saved without any migration, every trader starts with a full
// plasma allowance, and it saves and loads again.
func TestSchemaV8MigrationPreservesWorld(t *testing.T) {
	u := makeTestUniverse(t)
	p := u.Players.GetByEmail("t@example.com")
	p.BankBalance = 98765
	p.TurnsBought = 40 // the v8 column must come through untouched
	p.SetQuantity(PLASMA, 12)
	u.EnsureNPC("cabal")
	u.AddNews(p.Id, 1000, "old news")

	save := func(name string) string {
		path := filepath.Join(t.TempDir(), name)
		store, err := OpenStore(path)
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close()
		if err := store.SaveUniverse(u.Snapshot()); err != nil {
			t.Fatal(err)
		}
		return path
	}
	control, err := OpenStore(save("control.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer control.Close()
	uc := NewUniverse()
	if ok, err := control.LoadUniverse(uc); err != nil || !ok {
		t.Fatalf("control load: ok=%v err=%v", ok, err)
	}
	want := worldYAML(t, uc)

	path := save("v8.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	for _, ddl := range []string{
		`ALTER TABLE players DROP COLUMN plasma_used`,
		`UPDATE meta SET value='8' WHERE key='schema_version'`,
	} {
		if _, err := db.Exec(ddl); err != nil {
			t.Fatalf("rewinding to v8 (%s): %v", ddl, err)
		}
	}
	db.Close()

	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("opening the v8 database: %v", err)
	}
	defer store.Close()
	var version string
	if err := store.db.QueryRow(`SELECT value FROM meta WHERE key='schema_version'`).Scan(&version); err != nil || version != "9" {
		t.Fatalf("schema version after migration = %q (err %v); want 9", version, err)
	}
	u2 := NewUniverse()
	if ok, err := store.LoadUniverse(u2); err != nil || !ok {
		t.Fatalf("load after migration: ok=%v err=%v", ok, err)
	}
	for _, q := range u2.Players.Players {
		if q.PlasmaUsed != 0 {
			t.Errorf("%s migrated with PlasmaUsed %d; want 0", q.Name, q.PlasmaUsed)
		}
	}
	if q := u2.Players.GetByEmail("t@example.com"); q.TurnsBought != 40 || q.GetQuantity(PLASMA) != 12 {
		t.Errorf("migrated trader: TurnsBought=%d plasma=%d", q.TurnsBought, q.GetQuantity(PLASMA))
	}
	if got := worldYAML(t, u2); got != want {
		t.Errorf("the world changed across the v8->v9 migration")
	}
	if err := store.SaveUniverse(u2.Snapshot()); err != nil {
		t.Fatalf("save after migration: %v", err)
	}
	u3 := NewUniverse()
	if ok, err := store.LoadUniverse(u3); err != nil || !ok {
		t.Fatalf("reload: ok=%v err=%v", ok, err)
	}
	if got := worldYAML(t, u3); got != want {
		t.Errorf("the world changed on the first v9 save")
	}
}

// PlasmaUsed is saved and loaded with the trader.
func TestPlasmaUsedPersists(t *testing.T) {
	u := makeTestUniverse(t)
	p := u.Players.GetByEmail("t@example.com")
	p.PlasmaUsed = 7
	path := filepath.Join(t.TempDir(), "w.db")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.SaveUniverse(u.Snapshot()); err != nil {
		t.Fatal(err)
	}
	u2 := NewUniverse()
	if ok, err := store.LoadUniverse(u2); err != nil || !ok {
		t.Fatalf("load: ok=%v err=%v", ok, err)
	}
	if got := u2.Players.GetByEmail("t@example.com").PlasmaUsed; got != 7 {
		t.Errorf("PlasmaUsed after reload = %d; want 7", got)
	}
}

// A generated galaxy has no trap sectors either: from everywhere there is a
// way back to Sol.
func TestGeneratedGalaxyHasAWayBack(t *testing.T) {
	for _, n := range []int{20, 100, 1000, 2000} {
		for seed := int64(1); seed <= 10; seed++ {
			rand.Seed(seed)
			u := NewUniverse()
			u.Generate(n)
			if trapped := noWayBack(u); len(trapped) != 0 {
				t.Errorf("Generate(%d) seed %d: no way back to Sol from %v", n, seed, trapped)
			}
		}
	}
}

// Around a one-way warp, "still connected" has to hold both ways. Here b's
// only way out is its warp to a; a can still reach b the long way round
// (a->c->b, one-way), so a one-direction check would allow the cut and leave
// b a trap with no exit.
func TestPlasmaCutChecksTheWayBack(t *testing.T) {
	u, p := plasmaWorld(t, 300)
	a := interiorSector(t, u, 100)
	b := interiorSector(t, u, a+1)
	c := interiorSector(t, u, b+1)
	m := interiorSector(t, u, c+1)
	for _, s := range []int{a, b, c} {
		clearWarps(u, s)
	}
	link := func(x, y int) { u.Sectors[x].AddWarp(y) }
	link(a, m)
	link(m, a)
	link(a, b)
	link(b, a)
	link(a, c) // one-way
	link(c, b) // one-way
	if len(unreachable(u)) != 0 || len(noWayBack(u)) != 0 {
		t.Fatal("test setup: galaxy not whole")
	}
	p.MoveTo(a)
	if _, err := u.UsePlasma(p, PlasmaRemove, b); err == nil {
		t.Errorf("cut %d<->%d allowed; sector %d has no way back: %v", a, b, b, noWayBack(u))
	}
	p.MoveTo(b)
	if _, err := u.UsePlasma(p, PlasmaRemove, a); err == nil {
		t.Errorf("cut %d<->%d allowed from the trapped side", b, a)
	}
}

// The relinker doesn't link a stranded sector into the Federation core while
// anything outside the core is reachable, even in a galaxy so small that the
// core is half of what it could pick. (When every sector outside the core is
// stranded - the cleared sector was the only bridge - the core is all there
// is, and linking to it is right.)
func TestRelinkerAvoidsTheCore(t *testing.T) {
	rand.Seed(7)
	u := NewUniverse()
	u.Generate(25)
	u.SeedDefaultConfig()
	coreOnly := 0
	for i := 0; i < 300; i++ {
		s := 11 + rand.Intn(len(u.Sectors)-11)
		clearWarps(u, s)
		outsideReachable := len(unreachable(u)) < len(u.Sectors)-11
		links := u.repairConnectivity()
		for j, l := range links {
			if l[1] <= 10 && (j > 0 || outsideReachable) {
				t.Fatalf("round %d: relinked sector %d into the core (sector %d) with sectors outside it reachable", i, l[0], l[1])
			}
			if l[1] <= 10 {
				coreOnly++
			}
		}
		if lost := unreachable(u); len(lost) != 0 {
			t.Fatalf("round %d: still stranded %v", i, lost)
		}
	}
	t.Logf("%d of 300 rounds stranded everything outside the core (core link allowed)", coreOnly)
}
