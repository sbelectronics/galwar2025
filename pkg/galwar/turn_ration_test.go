package galwar

import (
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"gopkg.in/yaml.v2"
)

func rationUniverse(t *testing.T) (*UniverseType, *Player, *Commodity) {
	t.Helper()
	u := NewUniverse()
	u.Generate(100)
	u.SeedDefaultConfig()
	p := u.NewPlayer("Buyer", "b@example.com")
	u.TouchLastSeen(p, Now().Unix())
	p.AdjustMoney(100_000_000)
	return u, p, &Commodity{Name: TURNS, SellPrice: 1500, Sell: true}
}

// Sol sells each trader at most turn_buy_limit turns a day; a refused
// purchase changes nothing; nightly maintenance opens a new day's ration.
func TestTurnRation(t *testing.T) {
	u, p, turns := rationUniverse(t)
	start := p.GetQuantity(TURNS)

	if err := u.TradeBuyNoLimit(turns, p, 60); err != nil {
		t.Fatalf("buying 60: %v", err)
	}
	if p.TurnsBought != 60 || u.TurnBuyRoom(p) != 40 {
		t.Fatalf("after 60: bought %d, room %d; want 60, 40", p.TurnsBought, u.TurnBuyRoom(p))
	}
	money := p.GetMoney()
	if err := u.TradeBuyNoLimit(turns, p, 41); err == nil {
		t.Fatalf("bought past the ration")
	}
	if p.GetMoney() != money || p.GetQuantity(TURNS) != start+60 || p.TurnsBought != 60 {
		t.Fatalf("refused purchase changed state")
	}
	if got := u.SolAffordableAt(p, turns, 1); got != 40 {
		t.Errorf("SolAffordableAt = %d; want the 40 left in the ration", got)
	}
	if err := u.TradeBuyNoLimit(turns, p, 40); err != nil {
		t.Fatalf("buying the last 40: %v", err)
	}
	if err := u.TradeBuyNoLimit(turns, p, 1); err == nil {
		t.Fatalf("bought a turn with the ration spent")
	}
	// other goods aren't rationed, and don't count against the ration
	if err := u.TradeBuyNoLimit(&Commodity{Name: FIGHTERS, SellPrice: 98, Sell: true}, p, 500); err != nil {
		t.Errorf("fighter purchase blocked by the turn ration: %v", err)
	}
	if p.TurnsBought != 100 {
		t.Errorf("TurnsBought = %d after buying fighters; want 100", p.TurnsBought)
	}

	// dying doesn't refill today's ration (the ship is reset, the trader isn't)
	u.resetToStartingShip(p, 100)
	if u.TurnBuyRoom(p) != 0 {
		t.Errorf("reconstruction refilled the ration")
	}

	// tomorrow it does
	u.RunDailyMaintenance(Now().Add(24 * time.Hour))
	if p.TurnsBought != 0 || u.TurnBuyRoom(p) != 100 {
		t.Errorf("after maintenance: bought %d, room %d; want 0, 100", p.TurnsBought, u.TurnBuyRoom(p))
	}
}

// The limit is a tunable: any positive value is the ration, 0 removes it.
func TestTurnRationConfig(t *testing.T) {
	u, p, turns := rationUniverse(t)
	u.SetConfig("turn_buy_limit", "10")
	if err := u.TradeBuyNoLimit(turns, p, 11); err == nil {
		t.Errorf("limit 10 allowed 11")
	}
	if err := u.TradeBuyNoLimit(turns, p, 10); err != nil {
		t.Errorf("limit 10 refused 10: %v", err)
	}
	// lowering the limit below what's already bought leaves no room, not negative room
	u.SetConfig("turn_buy_limit", "5")
	if got := u.TurnBuyRoom(p); got != 0 {
		t.Errorf("room = %d after lowering the limit below purchases; want 0", got)
	}
	u.SetConfig("turn_buy_limit", "0")
	if err := u.TradeBuyNoLimit(turns, p, 5000); err != nil {
		t.Errorf("limit 0 (unlimited) refused a purchase: %v", err)
	}
	// a universe saved before the key existed gets the default
	delete(u.Config, "turn_buy_limit")
	p.TurnsBought = 0
	if got := u.TurnBuyRoom(p); got != 100 {
		t.Errorf("default room = %d; want 100", got)
	}
}

// The counter survives a save and load, in SQLite and in YAML.
func TestTurnsBoughtPersists(t *testing.T) {
	u := makeTestUniverse(t)
	p := u.Players.GetByEmail("t@example.com")
	p.TurnsBought = 37

	dbPath := filepath.Join(t.TempDir(), "galwar.db")
	store, err := OpenStore(dbPath)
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
	if got := u2.Players.GetById(p.Id).TurnsBought; got != 37 {
		t.Errorf("SQLite round trip: TurnsBought = %d; want 37", got)
	}

	data, err := yaml.Marshal(u)
	if err != nil {
		t.Fatal(err)
	}
	u3 := NewUniverse()
	if err := yaml.Unmarshal(data, u3); err != nil {
		t.Fatal(err)
	}
	if got := u3.Players.GetById(p.Id).TurnsBought; got != 37 {
		t.Errorf("YAML round trip: TurnsBought = %d; want 37", got)
	}
}

// worldYAML renders a whole universe as text, so "nothing changed" can be
// asserted exactly.
func worldYAML(t *testing.T, u *UniverseType) string {
	t.Helper()
	data, err := yaml.Marshal(u)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// rewindToV7 turns a current database back into a version-7 one: the
// columns v8 and v9 added are dropped and the version marker reset.
func rewindToV7(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, ddl := range []string{
		`ALTER TABLE players DROP COLUMN turns_bought`,
		`ALTER TABLE players DROP COLUMN plasma_used`,
		`UPDATE meta SET value='7' WHERE key='schema_version'`,
	} {
		if _, err := db.Exec(ddl); err != nil {
			t.Fatalf("rewinding to v7 (%s): %v", ddl, err)
		}
	}
}

// Opening a version-7 database migrates it to 8 and loses nothing: every
// player, planet, defense force, port, and setting loads exactly as saved,
// and every trader starts with a full ration.
func TestSchemaV7MigrationPreservesWorld(t *testing.T) {
	u := makeTestUniverse(t)
	p := u.Players.GetByEmail("t@example.com")
	p.BankBalance = 123456
	p.BankedTurns = 77
	p.TimesDied = 3
	p.SetQuantity(HOLDS, 9000)
	p.SetQuantity(TURNS, 4321) // a stockpile bought under the old rules is left alone
	u.EnsureNPC("cabal")
	u.AddNews(p.Id, 1000, "old news")

	// the control: the same world saved and loaded with no migration at all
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
	if pc := uc.Players.GetById(p.Id); pc.BankBalance != 123456 || pc.GetQuantity(TURNS) != 4321 || pc.GetQuantity(HOLDS) != 9000 {
		t.Fatalf("test setup: control world lost data")
	}

	path := save("v7.db")
	rewindToV7(t, path)

	store2, err := OpenStore(path)
	if err != nil {
		t.Fatalf("opening the v7 database: %v", err)
	}
	defer store2.Close()
	var version string
	if err := store2.db.QueryRow(`SELECT value FROM meta WHERE key='schema_version'`).Scan(&version); err != nil || version != schemaVersion {
		t.Fatalf("schema version after migration = %q (err %v); want %s", version, err, schemaVersion)
	}
	u2 := NewUniverse()
	if ok, err := store2.LoadUniverse(u2); err != nil || !ok {
		t.Fatalf("load after migration: ok=%v err=%v", ok, err)
	}
	for _, q := range u2.Players.Players {
		if q.TurnsBought != 0 {
			t.Errorf("%s migrated with TurnsBought %d; want 0", q.Name, q.TurnsBought)
		}
	}
	if got := worldYAML(t, u2); got != want {
		t.Errorf("the world changed across the v7->current migration (yaml %d vs %d bytes)", len(got), len(want))
	}

	// and it saves and loads again at the current version
	if err := store2.SaveUniverse(u2.Snapshot()); err != nil {
		t.Fatalf("save after migration: %v", err)
	}
	u3 := NewUniverse()
	if ok, err := store2.LoadUniverse(u3); err != nil || !ok {
		t.Fatalf("reload: ok=%v err=%v", ok, err)
	}
	if got := worldYAML(t, u3); got != want {
		t.Errorf("the world changed on the first save after migrating")
	}
}

// TestMigrateRealDatabase is a pre-deploy rehearsal against a copy of a real
// world file. It is skipped unless GALWAR_TEST_DB names one:
//
//	GALWAR_TEST_DB=/path/to/galwar-backup.db go test ./pkg/galwar -run TestMigrateRealDatabase -v
//
// The file itself is never opened - a copy in a temp dir is migrated, loaded,
// saved, and reloaded, and the before/after row counts and totals are compared.
func TestMigrateRealDatabase(t *testing.T) {
	src := os.Getenv("GALWAR_TEST_DB")
	if src == "" {
		t.Skip("set GALWAR_TEST_DB to a copy of a world database to rehearse its migration")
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

	// what the world holds, measured with plain SQL that works on any version
	// (bank_balance arrived in schema v6; an older file has no bank to count)
	bank := `(SELECT COALESCE(SUM(bank_balance),0) FROM players)`
	if probe, err := sql.Open("sqlite", "file:"+path); err == nil {
		if _, err := probe.Exec(`SELECT bank_balance FROM players LIMIT 1`); err != nil {
			bank = `0`
		}
		probe.Close()
	}
	census := `SELECT
		(SELECT COUNT(*) FROM players), (SELECT COALESCE(SUM(money),0) FROM players),
		` + bank + `,
		(SELECT COUNT(*) FROM planets), (SELECT COUNT(*) FROM battlegroups),
		(SELECT COUNT(*) FROM ports), (SELECT COUNT(*) FROM sectors), (SELECT COUNT(*) FROM warps),
		(SELECT COUNT(*) FROM commodities), (SELECT COALESCE(SUM(quantity),0) FROM commodities),
		(SELECT COALESCE(SUM(prod),0) FROM commodities), (SELECT COUNT(*) FROM config)`
	type tally [12]int64
	count := func(db *sql.DB) (c tally) {
		t.Helper()
		dest := make([]any, len(c))
		for i := range c {
			dest[i] = &c[i]
		}
		if err := db.QueryRow(census).Scan(dest...); err != nil {
			t.Fatalf("census: %v", err)
		}
		return c
	}

	raw, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	var from string
	raw.QueryRow(`SELECT value FROM meta WHERE key='schema_version'`).Scan(&from)
	before := count(raw)
	raw.Close()

	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("migrating: %v", err)
	}
	defer store.Close()
	u := NewUniverse()
	if ok, err := store.LoadUniverse(u); err != nil || !ok {
		t.Fatalf("load after migration: ok=%v err=%v", ok, err)
	}
	if got := count(store.db); got != before {
		t.Fatalf("the migration changed the world:\n before %v\n after  %v", before, got)
	}
	// The first save writes back what LoadUniverse's upgrade step added for
	// worlds older than this build (a service port, a newly sold device, a
	// setting). Those may only add; what players own must not move at all.
	if err := store.SaveUniverse(u.Snapshot()); err != nil {
		t.Fatalf("save: %v", err)
	}
	after := count(store.db)
	names := [12]string{"players", "credits aboard", "banked credits", "planets", "defense forces",
		"ports", "sectors", "warps", "inventory rows", "inventory units", "production", "settings"}
	for i, exact := range [12]bool{true, true, true, true, true, false, true, true, false, false, false, false} {
		switch {
		case after[i] == before[i]:
		case exact || after[i] < before[i]:
			t.Errorf("first save under the new build changed %s: %d -> %d", names[i], before[i], after[i])
		default:
			t.Logf("upgrade added %s: %d -> %d", names[i], before[i], after[i])
		}
	}
	u2 := NewUniverse()
	if ok, err := store.LoadUniverse(u2); err != nil || !ok {
		t.Fatalf("reload after save: ok=%v err=%v", ok, err)
	}
	for _, p := range u.Players.Players {
		if n, _ := strconv.Atoi(from); p.TurnsBought != 0 && n < 8 {
			t.Errorf("%s migrated with TurnsBought %d", p.Name, p.TurnsBought)
		}
		if p.PlasmaUsed != 0 && from != schemaVersion {
			t.Errorf("%s migrated with PlasmaUsed %d", p.Name, p.PlasmaUsed)
		}
	}
	// what the first night under this build will do to the warp map: the
	// Auto-Relinker rejoins any sector cut off from Sol (in memory only)
	if links := u2.repairConnectivity(); len(links) == 0 {
		t.Logf("warp map: every sector reachable from Sol; the first night's relinker will change nothing")
	} else {
		t.Logf("warp map: the first night's relinker will add %d warps to rejoin stranded sectors: %v", len(links), links)
	}
	t.Logf("schema v%s -> v%s: %d players (%d credits aboard, %d banked), %d planets, %d defense forces, %d ports, %d sectors - all preserved",
		from, schemaVersion, before[0], before[1], before[2], before[3], before[4], before[5], before[6])
}
