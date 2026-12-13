package galwar

import (
	"strings"
	"testing"
	"time"
)

func factionUniverse(t *testing.T) *UniverseType {
	t.Helper()
	u := NewUniverse()
	u.Generate(100)
	u.SeedDefaultConfig()
	return u
}

// makeActivePlayer registers a player, marks them seen now, and sets their
// value via a money grant.
func makeActivePlayer(t *testing.T, u *UniverseType, name, email string, value int, now time.Time) *Player {
	t.Helper()
	p, err := u.RegisterPlayer(name, email, "")
	if err != nil {
		t.Fatalf("register %s: %v", name, err)
	}
	p.Money = value
	u.TouchLastSeen(p, now.Unix())
	return p
}

func TestCabalDormantForNewbieWorld(t *testing.T) {
	u := factionUniverse(t)
	now := time.Now()
	// five players, but all newbie-value (below the wake bar)
	for i := 0; i < 5; i++ {
		makeActivePlayer(t, u, "Newbie"+string(rune('A'+i)), "n"+string(rune('a'+i))+"@x.com", 67100, now)
	}
	_, leader, quiet := u.factionMetrics(now)
	cabal, _ := u.updateFactionStates(5, leader, quiet)
	if cabal {
		t.Errorf("Cabal woke for a newbie-only world (leader value %d)", leader)
	}
}

func TestCabalWakesForStrongLeader(t *testing.T) {
	u := factionUniverse(t)
	cabal, _ := u.updateFactionStates(3, 600000, false)
	if !cabal {
		t.Errorf("Cabal did not wake for a strong leader in a populated world")
	}
	if u.ConfigInt("cabal_active", 0) != 1 {
		t.Errorf("Cabal active state not persisted")
	}
}

func TestCabalHysteresis(t *testing.T) {
	u := factionUniverse(t)
	// wake it
	if cabal, _ := u.updateFactionStates(4, 600000, false); !cabal {
		t.Fatalf("Cabal did not wake")
	}
	// leader shrinks into the hysteresis band (below wake 536k, above sleep 268k):
	// it must STAY awake
	if cabal, _ := u.updateFactionStates(4, 400000, false); !cabal {
		t.Errorf("Cabal slept inside the hysteresis band (400000)")
	}
	// leader drops below the sleep threshold: now it sleeps
	if cabal, _ := u.updateFactionStates(4, 200000, false); cabal {
		t.Errorf("Cabal stayed awake below the sleep threshold (200000)")
	}
}

func TestCabalSleepsWhenQuietOrEmpty(t *testing.T) {
	u := factionUniverse(t)
	u.updateFactionStates(4, 600000, false) // awake
	if cabal, _ := u.updateFactionStates(4, 600000, true); cabal {
		t.Errorf("Cabal stayed awake in a quiet world")
	}
	u.updateFactionStates(4, 600000, false) // awake again
	if cabal, _ := u.updateFactionStates(0, 600000, false); cabal {
		t.Errorf("Cabal stayed awake with no active players")
	}
}

// One active player is enough for the Cabal (the 3-player minimum is gone):
// it wakes for a lone warlord and stays awake while they play.
func TestCabalWakesForOnePlayer(t *testing.T) {
	u := factionUniverse(t)
	if cabal, _ := u.updateFactionStates(1, 600000, false); !cabal {
		t.Fatal("Cabal didn't wake for a single worthy player")
	}
	if cabal, _ := u.updateFactionStates(1, 600000, false); !cabal {
		t.Error("Cabal went back to sleep with one worthy player still active")
	}
	// a stale cabal_min_players left in an old world's settings is ignored
	u.SetConfig("cabal_min_players", "3")
	u.SetConfig("cabal_active", "0")
	if cabal, _ := u.updateFactionStates(1, 600000, false); !cabal {
		t.Error("an old cabal_min_players setting still held the Cabal back")
	}

	// end to end: one rich player, a real night
	u = factionUniverse(t)
	now := time.Now()
	makeActivePlayer(t, u, "Loner", "lone@x.com", 1_000_000, now)
	u.runFactionAI(now)
	if u.ConfigInt("cabal_active", 0) != 1 {
		t.Error("a night with one worthy player left the Cabal asleep")
	}
}

func TestRenegadesWakeOnLowerBar(t *testing.T) {
	u := factionUniverse(t)
	// two players, both newbie-value: too weak for the Cabal, but the
	// Renegades stir (population + live game only, no leader bar)
	cabal, ren := u.updateFactionStates(2, 67100, false)
	if cabal {
		t.Errorf("Cabal woke for a newbie world")
	}
	if !ren {
		t.Errorf("Renegades did not wake with 2 active players")
	}
}

func TestFactionMetrics(t *testing.T) {
	u := factionUniverse(t)
	now := time.Now()
	makeActivePlayer(t, u, "Rich One", "r@x.com", 1000000, now)
	makeActivePlayer(t, u, "Poor One", "p@x.com", 5000, now)
	// a dormant player (last seen 10 days ago) doesn't count as active
	old := makeActivePlayer(t, u, "Gone One", "g@x.com", 9000000, now)
	u.TouchLastSeen(old, now.Add(-10*24*time.Hour).Unix())
	// a dead player doesn't count
	dead := makeActivePlayer(t, u, "Dead One", "d@x.com", 9000000, now)
	u.KillPlayer(dead, now.Unix())

	active, leader, quiet := u.factionMetrics(now)
	if active != 2 {
		t.Errorf("active count = %d; want 2 (dormant and dead excluded)", active)
	}
	if leader < 1000000 {
		t.Errorf("leader value = %d; want >= 1000000 (Rich One)", leader)
	}
	if quiet {
		t.Errorf("world marked quiet despite fresh logins")
	}
}

func TestGateFactionPlanetProportional(t *testing.T) {
	u := factionUniverse(t)
	cabal := u.EnsureNPC("cabal")

	// scale to 35% of a 1,000,000 leader = 350,000
	fortress := u.gateFactionPlanet(cabal, 350000, cabalStrongholdName, 15000)
	if fortress == nil {
		t.Fatalf("no stronghold created")
	}
	fighters := fortress.GetQuantity(FIGHTERS)
	// 350000 / 98 ~= 3571 fighters, well under the 15000 cap
	if fighters < 3000 || fighters > 4000 {
		t.Errorf("stronghold fighters = %d; want ~3571 (proportional to a modest leader)", fighters)
	}

	// the maxFighters argument still bounds the top-up
	u.gateFactionPlanet(cabal, 100000000, cabalStrongholdName, 15000)
	if got := u.factionStronghold(cabal, cabalStrongholdName).GetQuantity(FIGHTERS); got != 15000 {
		t.Errorf("stronghold not held to maxFighters: %d", got)
	}
}

// The Cabal's ceiling is 35% of the leader's value in fighters, as the
// original's GatePlanet scaled it - no flat 15,000 - with a safety stop.
func TestCabalCeilingScalesWithLeader(t *testing.T) {
	u := factionUniverse(t)
	for _, tc := range []struct{ leader, want int }{
		{1_000_000, 3571},
		{5_000_000, 17857},
		{100_000_000, 357142},
		{0, 0},
	} {
		if got := u.cabalFighterCeiling(tc.leader); got != tc.want {
			t.Errorf("ceiling for leader %d = %d; want %d", tc.leader, got, tc.want)
		}
	}
	// the safety stop
	if got := u.cabalFighterCeiling(100_000_000_000); got != 5_000_000 {
		t.Errorf("ceiling for a 100B leader = %d; want the 5,000,000 stop", got)
	}
	u.SetConfig("cabal_fighter_limit", "0")
	if got := u.cabalFighterCeiling(100_000_000_000); got != 357_142_857 {
		t.Errorf("unlimited ceiling = %d", got)
	}
}

// Only stronghold fighters count toward the gate: stockpiles and inherited
// planets (value that fights no one) don't stop the top-up.
func TestGateCountsOnlyStrongholdFighters(t *testing.T) {
	u := factionUniverse(t)
	cabal := u.EnsureNPC("cabal")
	fortress := u.gateFactionPlanet(cabal, 350000, cabalStrongholdName, 1_000_000)
	fortress.SetQuantity(EQUIPMENT, 50_000_000) // a never-harvested hoard
	u.NewPlanet(cabal.Id, 41, "Inherited").SetQuantity(FIGHTERS, 90_000)
	fortress.SetQuantity(FIGHTERS, 100)

	u.gateFactionPlanet(cabal, 350000, cabalStrongholdName, 1_000_000)
	if got := fortress.GetQuantity(FIGHTERS); got != 3571 {
		t.Errorf("stronghold topped up to %d; want 3571 despite the hoard", got)
	}
}

// Ceilings are enforced every night, asleep or awake, so a dormant faction's
// stronghold can't stockpile its own production.
func TestStrongholdCeilingWhileAsleep(t *testing.T) {
	u := factionUniverse(t)
	now := time.Now()
	leaderP := makeActivePlayer(t, u, "Leader", "l@x.com", 1_000_000, now)
	// a quiet world - last login 4 days ago, past faction_quiet_days (3) but
	// short of dormancy (5) - keeps the Cabal asleep while the leader counts
	leaderP.LastSeen = now.Add(-4 * 24 * time.Hour).Unix()
	cabal := u.EnsureNPC("cabal")
	fortress := u.gateFactionPlanet(cabal, 350000, cabalStrongholdName, 1_000_000)
	fortress.SetQuantity(FIGHTERS, 2_000_000)
	ren := u.EnsureNPC("renegades")
	nest := u.gateFactionPlanet(ren, 134000, renegadeNestName, 15000)
	nest.SetQuantity(FIGHTERS, 900_000)

	u.runFactionAI(now)
	if u.ConfigInt("cabal_active", 0) != 0 {
		t.Fatalf("Cabal woke; this test needs it asleep")
	}
	leader := u.PlayerValue(u.topActivePlayer(now))
	if got, want := fortress.GetQuantity(FIGHTERS), u.cabalFighterCeiling(leader); got != want {
		t.Errorf("sleeping Cabal stronghold = %d; want trimmed to %d", got, want)
	}
	if got := nest.GetQuantity(FIGHTERS); got != 15000 {
		t.Errorf("Renegade nest = %d; want trimmed to 15000", got)
	}
}

// The leader strike is a random 0..15% of the stronghold, as in do_cabal.
func TestCabalLeaderStrikeForce(t *testing.T) {
	u := factionUniverse(t)
	cabal := u.EnsureNPC("cabal")
	fortress := u.gateFactionPlanet(cabal, 98*100_000, cabalStrongholdName, 1_000_000)
	seenLow, seenHigh := false, false
	for i := 0; i < 2000; i++ {
		f := u.cabalLeaderStrikeForce(fortress)
		if f < 0 || f > 15_000 {
			t.Fatalf("strike force %d outside 0..15000", f)
		}
		seenLow = seenLow || f < 5_000
		seenHigh = seenHigh || f > 10_000
	}
	if !seenLow || !seenHigh {
		t.Errorf("strike force not spread over the range (low %v, high %v)", seenLow, seenHigh)
	}
	fortress.SetQuantity(FIGHTERS, 3)
	if f := u.cabalLeaderStrikeForce(fortress); f != 0 {
		t.Errorf("a near-empty stronghold sent %d", f)
	}
}

func TestFactionStrikeKills(t *testing.T) {
	u := factionUniverse(t)
	now := time.Now()
	cabal := u.EnsureNPC("cabal")
	fortress := u.gateFactionPlanet(cabal, 5000000, cabalStrongholdName, 15000) // big
	victim := makeActivePlayer(t, u, "Marked One", "m@x.com", 500000, now)
	victim.MoveTo(40)
	victim.SetQuantity(FIGHTERS, 100)

	if !u.factionStrike(cabal, fortress, victim, fortress.GetQuantity(FIGHTERS), now.Unix()) {
		t.Fatalf("overwhelming faction strike did not kill the victim")
	}
	if !victim.IsDead() {
		t.Errorf("victim not dead after faction strike")
	}
	joined := strings.Join(u.TakeNews(victim.Id), "\n")
	if !strings.Contains(joined, "destroyed by The Cabal's fleet") {
		t.Errorf("victim not notified of the faction kill: %q", joined)
	}
}

func TestFactionMayhemSparesNewbies(t *testing.T) {
	u := factionUniverse(t)
	now := time.Now()
	cabal := u.EnsureNPC("cabal")
	fortress := u.gateFactionPlanet(cabal, 5000000, cabalStrongholdName, 15000)

	newbie := makeActivePlayer(t, u, "Fresh Meat", "f@x.com", 5000, now) // below floor
	newbie.MoveTo(40)
	newbie.SetQuantity(FIGHTERS, 200)
	rich := makeActivePlayer(t, u, "Fat Cat", "fc@x.com", 900000, now) // above floor
	rich.MoveTo(41)
	rich.SetQuantity(FIGHTERS, 5000)

	// hammer mayhem many times; the newbie must never be touched
	for i := 0; i < 20; i++ {
		u.factionMayhem(cabal, fortress, now, 3, nil)
		if newbie.GetQuantity(FIGHTERS) != 200 || newbie.IsDead() {
			t.Fatalf("mayhem attacked a below-floor newbie (round %d)", i)
		}
	}
}

func TestFactionMayhemHonorsStruckSet(t *testing.T) {
	u := factionUniverse(t)
	now := time.Now()
	cabal := u.EnsureNPC("cabal")
	fortress := u.gateFactionPlanet(cabal, 5000000, cabalStrongholdName, 15000)

	// two worthy targets in open space; one is already marked struck this cycle
	marked := makeActivePlayer(t, u, "Marked Man", "m@x.com", 900000, now)
	marked.MoveTo(40)
	marked.SetQuantity(FIGHTERS, 3000)
	other := makeActivePlayer(t, u, "Open Season", "o@x.com", 900000, now)
	other.MoveTo(41)
	other.SetQuantity(FIGHTERS, 3000)

	struck := map[PlayerId]bool{marked.Id: true}
	for i := 0; i < 20; i++ {
		u.factionMayhem(cabal, fortress, now, 3, struck)
		if marked.GetQuantity(FIGHTERS) != 3000 || marked.IsDead() {
			t.Fatalf("mayhem struck a player already in the struck set (round %d)", i)
		}
	}
}

// A mayhem raid sends 25-50% of the target's own fighters (at least 100), so
// a defended player loses part of their escort but survives.
func TestFactionRaidIsSurvivable(t *testing.T) {
	u := factionUniverse(t)
	now := time.Now()
	cabal := u.EnsureNPC("cabal")
	fortress := u.gateFactionPlanet(cabal, 98*1_000_000, cabalStrongholdName, 1_000_000)
	mid := makeActivePlayer(t, u, "Mid", "m@x.com", 900000, now)
	mid.MoveTo(40)

	mid.SetQuantity(FIGHTERS, 4000)
	for i := 0; i < 500; i++ {
		if f := u.raidForce(mid); f < 1000 || f > 2000 {
			t.Fatalf("raid force %d outside 25-50%% of 4000", f)
		}
	}
	mid.SetQuantity(FIGHTERS, 0)
	if f := u.raidForce(mid); f != 100 {
		t.Errorf("raid on an undefended ship sent %d; want the 100 minimum", f)
	}

	deaths := 0
	for i := 0; i < 200; i++ {
		mid.SetQuantity(FIGHTERS, 4000)
		u.factionMayhem(cabal, fortress, now, 1, nil)
		if mid.IsDead() {
			deaths++
			mid.DiedAt = 0
			mid.MoveTo(40)
		} else if got := mid.GetQuantity(FIGHTERS); got == 4000 {
			t.Fatalf("raid %d did no damage", i)
		}
	}
	if deaths > 0 {
		t.Errorf("a 4,000-fighter player died in %d of 200 raids; want none", deaths)
	}
}

func TestFedCounterCabalErodes(t *testing.T) {
	u := factionUniverse(t)
	cabal := u.EnsureNPC("cabal")
	fortress := u.gateFactionPlanet(cabal, 1500000, cabalStrongholdName, 15000)
	before := fortress.GetQuantity(FIGHTERS)
	u.fedCounterCabal(Now().Unix())
	after := fortress.GetQuantity(FIGHTERS)
	if after >= before {
		t.Errorf("Federation did not erode the Cabal: %d -> %d", before, after)
	}
}

func TestRunFactionAIIntegration(t *testing.T) {
	u := factionUniverse(t)
	now := time.Now()
	// a populated world with a genuine leader
	makeActivePlayer(t, u, "Warlord Prime", "w@x.com", 1500000, now)
	makeActivePlayer(t, u, "Second Place", "s@x.com", 400000, now)
	makeActivePlayer(t, u, "Third Place", "th@x.com", 300000, now)

	u.runFactionAI(now)

	if u.ConfigInt("cabal_active", 0) != 1 {
		t.Errorf("Cabal did not wake in a populated, high-value world")
	}
	// the Cabal now holds a stronghold planet
	cabal := u.Players.GetBySub("npc:cabal")
	if cabal == nil || u.factionStronghold(cabal, cabalStrongholdName) == nil {
		t.Errorf("Cabal has no stronghold after waking")
	}
}

// A faction can own planets it inherited from dead players; gating must build
// and pump its own named stronghold rather than the inherited world.
func TestGateIgnoresInheritedPlanet(t *testing.T) {
	u := factionUniverse(t)
	cabal := u.EnsureNPC("cabal")

	// an inherited spoil-of-war planet, owned by the Cabal but not its HQ
	inherited := u.NewPlanet(cabal.Id, 40, "Some Dead Guy's World")
	inherited.SetQuantity(FIGHTERS, 42)

	fortress := u.gateFactionPlanet(cabal, 350000, cabalStrongholdName, 15000)
	if fortress == nil {
		t.Fatalf("no stronghold created")
	}
	if fortress.Name != cabalStrongholdName {
		t.Errorf("gated the wrong planet: %q", fortress.Name)
	}
	if fortress.Sector == inherited.Sector {
		t.Errorf("stronghold reused the inherited planet")
	}
	if inherited.GetQuantity(FIGHTERS) != 42 {
		t.Errorf("inherited planet was pumped: %d fighters", inherited.GetQuantity(FIGHTERS))
	}
}
