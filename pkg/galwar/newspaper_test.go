package galwar

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The galactic newspaper: the original's log.gw, in its words and its order.

// paperDay is a fixed Thursday for the daytime heading.
var paperDay = time.Date(2026, 12, 10, 15, 0, 0, 0, time.UTC)

// fixClock pins the engine clock for the rest of the test.
func fixClock(t *testing.T, at time.Time) {
	t.Helper()
	old := Now
	Now = func() time.Time { return at }
	t.Cleanup(func() { Now = old })
}

func paperWorld(t *testing.T) *UniverseType {
	t.Helper()
	fixClock(t, paperDay)
	u := NewUniverse()
	u.Generate(100)
	u.SeedDefaultConfig()
	return u
}

// trader registers a visible, active trader parked in a sector.
func trader(t *testing.T, u *UniverseType, name string, sector, fighters int) *Player {
	t.Helper()
	p, err := u.RegisterPlayer(name, strings.ToLower(name)+"@x.com", "")
	if err != nil {
		t.Fatalf("register %s: %v", name, err)
	}
	p.EverMoved = true
	u.TouchLastSeen(p, Now().Unix())
	p.MoveTo(sector)
	p.SetQuantity(FIGHTERS, fighters)
	p.SetQuantity(TURNS, 1000)
	return p
}

// garrison stations another player's sector defense force.
func garrison(t *testing.T, u *UniverseType, owner *Player, sector, fighters, mines int) *Battlegroup {
	t.Helper()
	bg, err := u.GetBattlegroup(owner, sector, true)
	if err != nil {
		t.Fatalf("garrison: %v", err)
	}
	bg.SetQuantity(FIGHTERS, fighters)
	bg.SetQuantity(MINES, mines)
	return bg
}

// neighbor returns a sector outside the Federation core linked from s.
func neighbor(t *testing.T, u *UniverseType, s int) int {
	t.Helper()
	for _, w := range u.Sectors[s].Warps {
		if w > 10 {
			return w
		}
	}
	t.Fatalf("sector %d has no neighbor outside the core", s)
	return 0
}

// outerSector returns a sector > 10 with a neighbor > 10.
func outerSector(t *testing.T, u *UniverseType) int {
	t.Helper()
	for s := 11; s < len(u.Sectors); s++ {
		for _, w := range u.Sectors[s].Warps {
			if w > 10 {
				return s
			}
		}
	}
	t.Fatal("no outer sector pair")
	return 0
}

func paperLines(u *UniverseType) []string {
	var out []string
	for _, l := range u.Newspaper() {
		out = append(out, l.Text)
	}
	return out
}

// event is a paper detail line as written: indented four spaces.
func event(s string) string { return paperIndent + s }

// inOrder checks each want appears, in order, as a line containing it; a want
// starting with "=" must match a whole line exactly.
func inOrder(t *testing.T, lines []string, wants ...string) {
	t.Helper()
	i := 0
	for _, w := range wants {
		found := false
		for ; i < len(lines); i++ {
			if strings.HasPrefix(w, "=") && lines[i] == w[1:] || !strings.HasPrefix(w, "=") && strings.Contains(lines[i], w) {
				found = true
				i++
				break
			}
		}
		if !found {
			t.Fatalf("paper lacks %q (in order). Paper:\n%s", w, strings.Join(lines, "\n"))
		}
	}
}

func count(lines []string, sub string) int {
	n := 0
	for _, l := range lines {
		if strings.Contains(l, sub) {
			n++
		}
	}
	return n
}

// headings returns just the section headings.
func headings(u *UniverseType) []string {
	var out []string
	for _, l := range u.Newspaper() {
		if l.IsHeading() {
			out = append(out, l.Text)
		}
	}
	return out
}

// --- format -----------------------------------------------------------------

// Daytime events go under one dated heading per day, written once; events are
// indented four spaces, headings flush left.
func TestPaperDaytimeHeadings(t *testing.T) {
	u := paperWorld(t)
	u.Report(Now().Unix(), "one")
	u.Report(Now().Unix(), "two")
	fixClock(t, paperDay.Add(24*time.Hour))
	u.Report(Now().Unix(), "three")

	want := []string{
		"Trader activity, Thursday, December 10",
		event("one"),
		event("two"),
		"Trader activity, Friday, December 11",
		event("three"),
	}
	if got := paperLines(u); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("paper:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// displayLog's rule: a heading is longer than 2 and not indented
	for text, want := range map[string]bool{
		"Moving the Cabal": true, event("x"): false, "": false, "ab": false, "abc": true, " abc": false,
	} {
		if got := (&PaperLine{Text: text}).IsHeading(); got != want {
			t.Errorf("IsHeading(%q) = %v; want %v", text, got, want)
		}
	}
}

// A lazily opened section writes its heading only if an event follows; an
// event after maintenance starts a fresh trader heading even on the same day.
func TestPaperSections(t *testing.T) {
	u := paperWorld(t)
	now := Now().Unix()
	u.openSection("Quiet section")
	u.closeSection()
	if len(u.Paper) != 0 {
		t.Fatalf("an empty lazy section wrote %v", paperLines(u))
	}
	u.openSection("Busy section")
	u.Report(now, "first")
	u.Report(now, "second")
	u.closeSection()
	if got := paperLines(u); strings.Join(got, "|") != "Busy section|"+event("first")+"|"+event("second") {
		t.Fatalf("a lazy section with two events: %q", got)
	}
	u.Paper = nil
	u.Report(now, "day event")
	u.Headline(now, "Night section")
	u.Report(now, "night event")
	u.closeSection()
	u.Report(now, "later the same day")
	inOrder(t, paperLines(u),
		"=Trader activity, Thursday, December 10", "="+event("day event"),
		"=Night section", "="+event("night event"),
		"=Trader activity, Thursday, December 10", "="+event("later the same day"))
}

// --- trader events ----------------------------------------------------------

// A kill: the attack, the death, then the wreck's cargo mines going off
// against the killer, with the true totals (KillHim + checkhitmines).
func TestPaperAttackKillAndCargoMines(t *testing.T) {
	u := paperWorld(t)
	sec := outerSector(t, u)
	killer := trader(t, u, "Kirk", sec, 50000)
	victim := trader(t, u, "Khan", sec, 0)
	victim.SetQuantity(HOLDS, 0) // no salvage, so the killer's hold loss is all mines
	victim.SetQuantity(MINES, 3)
	f0, h0 := killer.GetQuantity(FIGHTERS), killer.GetQuantity(HOLDS)

	if _, err := u.AttackPlayer(killer, victim.Id, 100); err != nil {
		t.Fatal(err)
	}
	if !victim.IsDead() || killer.IsDead() {
		t.Fatalf("victim dead %v, killer dead %v", victim.IsDead(), killer.IsDead())
	}
	lost := fmt.Sprintf("Lost a total of %d fighters and %d holds!", f0-killer.GetQuantity(FIGHTERS), h0-killer.GetQuantity(HOLDS))
	lines := paperLines(u)
	inOrder(t, lines,
		"="+event("Kirk attacked Khan"),
		"="+event("Khan was destroyed!"),
		"="+event("Kirk hit mines!"),
		"="+event(lost))
	if n := count(lines, "was destroyed"); n != 1 {
		t.Errorf("%d death lines; want 1:\n%s", n, strings.Join(lines, "\n"))
	}
}

// The wreck's mines can take the killer down too: the tally, then the death.
func TestPaperCargoMinesKillTheKiller(t *testing.T) {
	u := paperWorld(t)
	sec := outerSector(t, u)
	killer := trader(t, u, "Kirk", sec, 1)
	victim := trader(t, u, "Khan", sec, 0)
	victim.SetQuantity(MINES, 50)
	if _, err := u.AttackPlayer(killer, victim.Id, 1); err != nil {
		t.Fatal(err)
	}
	if !killer.IsDead() {
		t.Fatal("killer survived 50 mines with one fighter")
	}
	lines := paperLines(u)
	inOrder(t, lines, "Kirk attacked Khan", "Khan was destroyed!", "Kirk hit mines!", "Lost a total of 1 fighters", "="+event("Kirk was destroyed!"))
	if n := count(lines, "was destroyed"); n != 2 {
		t.Errorf("%d death lines; want 2", n)
	}
}

// An attack the defender survives is still news; no death line.
func TestPaperAttackWithoutKill(t *testing.T) {
	u := paperWorld(t)
	sec := outerSector(t, u)
	a := trader(t, u, "Kirk", sec, 10)
	d := trader(t, u, "Khan", sec, 100000)
	if _, err := u.AttackPlayer(a, d.Id, 1); err != nil {
		t.Fatal(err)
	}
	lines := paperLines(u)
	inOrder(t, lines, "="+event("Kirk attacked Khan"))
	if a.IsDead() {
		inOrder(t, lines, "="+event("Kirk was destroyed!"))
	} else if count(lines, "destroyed") != 0 {
		t.Errorf("death reported with no death:\n%s", strings.Join(lines, "\n"))
	}
}

// An Emergency Warp escape is not a death, and the original didn't print it.
func TestPaperEmergencyWarpIsNotADeath(t *testing.T) {
	u := paperWorld(t)
	sec := outerSector(t, u)
	a := trader(t, u, "Kirk", sec, 5000)
	d := trader(t, u, "Khan", sec, 0)
	d.SetQuantity(EMWARP, 1)
	if _, err := u.AttackPlayer(a, d.Id, 10); err != nil {
		t.Fatal(err)
	}
	if d.IsDead() {
		t.Fatal("the emergency warp didn't fire")
	}
	if lines := paperLines(u); count(lines, "destroyed") != 0 {
		t.Errorf("escape reported as a death:\n%s", strings.Join(lines, "\n"))
	}
}

// Flying into a minefield: mine_check's three lines with the true totals.
func TestPaperSectorMines(t *testing.T) {
	u := paperWorld(t)
	src := outerSector(t, u)
	dst := neighbor(t, u, src)
	owner := trader(t, u, "Miner", src, 0)
	garrison(t, u, owner, dst, 0, 3)
	p := trader(t, u, "Kirk", src, 100000)
	f0, h0 := p.GetQuantity(FIGHTERS), p.GetQuantity(HOLDS)
	if _, err := u.MovePlayer(p, dst); err != nil {
		t.Fatal(err)
	}
	lines := paperLines(u)
	inOrder(t, lines,
		"="+event("Kirk hit sector mines !"),
		"="+event(fmt.Sprintf("Lost a total of %d fighters and %d holds!", f0-p.GetQuantity(FIGHTERS), h0-p.GetQuantity(HOLDS))))
	if count(lines, "destroyed") != 0 {
		t.Errorf("survivor reported dead")
	}

	// and fatally: the tally comes before the death
	garrison(t, u, owner, dst, 0, 3) // Kirk spent the first field
	q := trader(t, u, "Khan", src, 1)
	if _, err := u.MovePlayer(q, dst); err != nil {
		t.Fatal(err)
	}
	if !q.IsDead() {
		t.Fatal("one fighter survived three mines")
	}
	inOrder(t, paperLines(u), "Khan hit sector mines !", "Lost a total of 1 fighters", "="+event("Khan was destroyed!"))
}

// Fighting through a defense force reports only a death, as conflict did.
func TestPaperDefenseForceKill(t *testing.T) {
	u := paperWorld(t)
	src := outerSector(t, u)
	dst := neighbor(t, u, src)
	owner := trader(t, u, "Warden", src, 0)
	garrison(t, u, owner, dst, 100000, 0)
	p := trader(t, u, "Kirk", src, 1)
	if _, err := u.MovePlayer(p, dst); err != nil {
		t.Fatal(err)
	}
	if !p.IsDead() {
		t.Fatal("one fighter beat 100000")
	}
	if got := paperLines(u); len(got) != 2 || got[1] != event("Kirk was destroyed!") {
		t.Errorf("paper:\n%s", strings.Join(got, "\n"))
	}
}

// Invading a planet: the attack, the capture in the original's words, and
// the production a bloody assault wrecks.
func TestPaperInvasion(t *testing.T) {
	u := paperWorld(t)
	sec := outerSector(t, u)
	owner := trader(t, u, "Settler", sec, 0)
	owner.SetQuantity(GENESIS, 1)
	if err := u.UseGenesisDevice(owner, sec, "Ceti Alpha"); err != nil {
		t.Fatal(err)
	}
	pl := u.Planets.Planets[len(u.Planets.Planets)-1]
	pl.SetQuantity(FIGHTERS, 20000)
	pl.SetQuantity(MINES, 0)
	var before [3]int
	for i, g := range planetGoods {
		before[i] = pl.GetCommodity(g).Prod
	}
	a := trader(t, u, "Kirk", sec, 1000000)
	if _, err := u.InvadePlanet(a, 1000000); err != nil {
		t.Fatal(err)
	}
	if pl.Owner != a.Id {
		t.Fatal("a million fighters failed to take the planet")
	}
	var lost [3]int
	for i, g := range planetGoods {
		lost[i] = before[i] - pl.GetCommodity(g).Prod
	}
	lines := paperLines(u)
	inOrder(t, lines,
		"="+event("Settler made a planet: Ceti Alpha"),
		"="+event("Kirk attacked planet Ceti Alpha"),
		"="+event("Kirk defeated Settler and took the planet."),
		"="+event(fmt.Sprintf("Ceti Alpha lost : %d ore, %d org, %d eqp production!", lost[0], lost[1], lost[2])))
	if destroyed := len(u.GetObjectsInSector(sec, TYPE_PLANET)) == 0; destroyed != (count(lines, "Ceti Alpha destroyed!") == 1) {
		t.Errorf("planet destroyed %v but paper says otherwise:\n%s", destroyed, strings.Join(lines, "\n"))
	}
}

// A failed invasion that kills the invader.
func TestPaperFailedInvasion(t *testing.T) {
	u := paperWorld(t)
	sec := outerSector(t, u)
	owner := trader(t, u, "Settler", sec, 0)
	owner.SetQuantity(GENESIS, 1)
	if err := u.UseGenesisDevice(owner, sec, "Fortress"); err != nil {
		t.Fatal(err)
	}
	u.Planets.Planets[len(u.Planets.Planets)-1].SetQuantity(FIGHTERS, 100000)
	a := trader(t, u, "Kirk", sec, 1)
	if _, err := u.InvadePlanet(a, 1); err != nil {
		t.Fatal(err)
	}
	inOrder(t, paperLines(u), "Kirk attacked planet Fortress", "="+event("Kirk was destroyed!"))
	if count(paperLines(u), "took the planet") != 0 {
		t.Error("a repelled invasion reported as a capture")
	}
}

// A battle group's run through a sector: the defense force, its mines, and a
// trader in the sector - named correctly (the original named the garrison's
// owner here).
func TestPaperBattleGroup(t *testing.T) {
	u := paperWorld(t)
	src := outerSector(t, u)
	dst := neighbor(t, u, src)
	sender := trader(t, u, "Kirk", src, 200000)
	warden := trader(t, u, "Warden", src, 0)
	garrison(t, u, warden, dst, 100, 2)
	trader(t, u, "Khan", dst, 10)
	if _, err := u.LaunchBattleGroup(sender, dst, 150000); err != nil {
		t.Fatal(err)
	}
	inOrder(t, paperLines(u),
		"="+event("Kirk's battle group attacked Warden's defense force !"),
		"="+event("Kirk's battle group hit mines belonging to Warden."),
		"="+event("Kirk's battle group attacked Khan!"),
		"="+event("Khan was destroyed!"))
}

// A scout (one ship) or a small fleet doesn't set mines off or fight ships.
func TestPaperScoutMakesNoNoise(t *testing.T) {
	u := paperWorld(t)
	src := outerSector(t, u)
	dst := neighbor(t, u, src)
	sender := trader(t, u, "Kirk", src, 10)
	warden := trader(t, u, "Warden", src, 0)
	garrison(t, u, warden, dst, 0, 5)
	trader(t, u, "Khan", dst, 10)
	if _, err := u.LaunchBattleGroup(sender, dst, 1); err != nil {
		t.Fatal(err)
	}
	if lines := paperLines(u); len(lines) != 0 {
		t.Errorf("a scout made the paper:\n%s", strings.Join(lines, "\n"))
	}
}

func TestPaperGenesisAndPulsar(t *testing.T) {
	u := paperWorld(t)
	sec := outerSector(t, u)
	p := trader(t, u, "Kirk", sec, 0)
	p.SetQuantity(GENESIS, 1)
	if err := u.UseGenesisDevice(p, sec, "Genesis Planet"); err != nil {
		t.Fatal(err)
	}
	for _, g := range planetGoods {
		u.Planets.Planets[len(u.Planets.Planets)-1].GetCommodity(g).Prod = 5000 // survives 2 bombs
	}
	p.SetQuantity(PULSAR, 1000)
	if _, err := u.UsePulsar(p, 2); err != nil {
		t.Fatal(err)
	}
	// enough to finish it
	if _, err := u.UsePulsar(p, 900); err != nil {
		t.Fatal(err)
	}
	inOrder(t, paperLines(u),
		"="+event("Kirk made a planet: Genesis Planet"),
		"="+event("Genesis Planet hit by 2 pulsar bombs!"),
		"="+event("Genesis Planet hit by 900 pulsar bombs!"),
		"="+event("Genesis Planet destroyed!"))
	if count(paperLines(u), "destroyed!") != 1 {
		t.Error("planet destruction reported more than once")
	}
}

// The orbital Pulsar Tube makes the paper too (PulsarLaunch).
func TestPaperPulsarTube(t *testing.T) {
	u := paperWorld(t)
	sec := outerSector(t, u)
	owner := trader(t, u, "Settler", sec, 0)
	owner.SetQuantity(GENESIS, 1)
	if err := u.UseGenesisDevice(owner, sec, "Target"); err != nil {
		t.Fatal(err)
	}
	p := trader(t, u, "Kirk", sec, 0)
	p.SetQuantity(PULSARTUBE, 1)
	p.SetQuantity(PULSAR, 3)
	if _, err := u.UsePulsarTube(p, 3); err != nil {
		t.Fatal(err)
	}
	inOrder(t, paperLines(u), "="+event("Target hit by 3 pulsar bombs!"))
}

// Plasma use is reported anonymously, as the original did.
func TestPaperPlasmaIsAnonymous(t *testing.T) {
	u, p := plasmaWorld(t, 200)
	fixClock(t, paperDay)
	var src, dst int
	for s := 11; s < len(u.Sectors) && dst == 0; s++ {
		if len(u.Sectors[s].Warps) >= 8 {
			continue
		}
		for d := 11; d < len(u.Sectors); d++ {
			if d != s && !u.Sectors[s].HasWarp(d) && len(u.Sectors[d].Warps) < 8 {
				src, dst = s, d
				break
			}
		}
	}
	p.MoveTo(src)
	if _, err := u.UsePlasma(p, PlasmaAdd, dst); err != nil {
		t.Fatal(err)
	}
	lines := paperLines(u)
	inOrder(t, lines, "="+event("High plasma activity detected."))
	if count(lines, p.GetName()) != 0 {
		t.Errorf("the paper names the plasma user:\n%s", strings.Join(lines, "\n"))
	}
	// a refused use is not news
	n := len(u.Paper)
	if _, err := u.UsePlasma(p, PlasmaAdd, 5); err == nil {
		t.Fatal("linked into the core")
	}
	if len(u.Paper) != n {
		t.Error("a refused plasma use made the paper")
	}
}

// The Federation patrol's retaliation in fed space, in the original's words.
func TestPaperFederationRetaliation(t *testing.T) {
	u := paperWorld(t)
	u.deployFederationGarrisons()
	a := trader(t, u, "Kirk", 3, 100000)
	d := trader(t, u, "Khan", 3, 0) // a sure kill, so the patrol always answers
	gf := u.federationGarrison(3).GetQuantity(FIGHTERS)
	if _, err := u.AttackPlayer(a, d.Id, 1); err != nil {
		t.Fatal(err)
	}
	inOrder(t, paperLines(u), "Kirk attacked Khan", "Khan was destroyed!", "="+event(fmt.Sprintf("%d Federation fighters attacked Kirk!", gf)))
}

// Every death is reported exactly once - a death the event didn't narrate
// itself gets its line from KillPlayer - and a reconstructed trader's next
// death is reported again. Planets revolt in kill_player's words.
func TestPaperDeathAndRevolt(t *testing.T) {
	u := paperWorld(t)
	sec := outerSector(t, u)
	p := trader(t, u, "Kirk", sec, 10)
	p.SetQuantity(GENESIS, 1)
	if err := u.UseGenesisDevice(p, sec, "Homeworld"); err != nil {
		t.Fatal(err)
	}
	u.KillPlayer(p, Now().Unix())
	u.KillPlayer(p, Now().Unix()) // already dead: nothing
	heir := u.Players.GetById(u.Planets.Planets[len(u.Planets.Planets)-1].Owner).GetName()
	inOrder(t, paperLines(u), "="+event("Kirk was destroyed!"), "="+event("Planet Homeworld revolted to "+heir))

	if _, ok := u.ReconstructIfDue(p, paperDay.Add(24*time.Hour)); !ok {
		t.Fatal("not reconstructed")
	}
	u.KillPlayer(p, Now().Unix())
	if n := count(paperLines(u), "Kirk was destroyed!"); n != 2 {
		t.Errorf("%d death lines over two deaths; want 2", n)
	}
	if len(u.deathReported) != 0 {
		t.Errorf("death bookkeeping leaked: %v", u.deathReported)
	}
}

// --- the night --------------------------------------------------------------

// factionNight is a world where the Cabal and the Renegades wake: a rich
// leader and three worthy traders, all out in the galaxy.
func factionNight(t *testing.T) (*UniverseType, []*Player) {
	t.Helper()
	u := paperWorld(t)
	var ps []*Player
	for i, name := range []string{"Leader", "Alpha", "Bravo", "Charlie"} {
		p := trader(t, u, name, 40+i*10, 5000)
		p.Money = 2000000
		if i == 0 {
			p.Money = 5000000
		}
		ps = append(ps, p)
	}
	return u, ps
}

// A night with both hostile factions awake: the original's sections, in its
// order, ending with the strengths report - whose numbers are the true ones.
func TestPaperFactionNight(t *testing.T) {
	u, _ := factionNight(t)
	night := paperDay.Add(10 * time.Hour) // 01:00 the next day
	fixClock(t, night)
	if !u.RunDailyMaintenance(night) {
		t.Fatal("maintenance didn't run")
	}
	if u.ConfigInt("cabal_active", 0) != 1 || u.ConfigInt("ren_active", 0) != 1 {
		t.Fatalf("factions didn't wake: cabal %d ren %d", u.ConfigInt("cabal_active", 0), u.ConfigInt("ren_active", 0))
	}
	lines := paperLines(u)
	inOrder(t, lines,
		"=Moving the Cabal",
		"="+event("The Cabal gate in a planet from dimension Y!"),
		"cabal fighters attacked",
		"=Moving the Federation",
		"="+event("The Federation attacked planet Cabal Stronghold"),
		"=Moving the Renegades",
		"="+event("The Renegades gate in a planet from dimension Y!"),
		"renegade fighters attacked",
		"=Calculating Cabal/Fed/Renegade strengths:")

	// the strengths are the world's
	sum := func(kind string) (f, prod int) {
		npc := u.Players.GetBySub("npc:" + kind)
		for _, pl := range u.Planets.Planets {
			if pl.Owner == npc.Id {
				f += pl.GetQuantity(FIGHTERS)
				prod += pl.GetCommodity(FIGHTERS).Prod
			}
		}
		for _, bg := range u.Battlegroups.Battlegroups {
			if bg.Owner == npc.Id {
				f += bg.GetQuantity(FIGHTERS)
			}
		}
		return
	}
	ff, fp := sum("federation")
	cf, cp := sum("cabal")
	rf, rp := sum("renegades")
	tail := lines[len(lines)-4:]
	want := []string{
		"Calculating Cabal/Fed/Renegade strengths:",
		event(fmt.Sprintf("Federation Fighters = %d, daily production = %d", ff, fp)),
		event(fmt.Sprintf("Cabal Fighters = %d, daily production = %d", cf, cp)),
		event(fmt.Sprintf("Renegade Fighters = %d, daily production = %d", rf, rp)),
	}
	if strings.Join(tail, "\n") != strings.Join(want, "\n") {
		t.Errorf("strengths report:\n%s\nwant:\n%s", strings.Join(tail, "\n"), strings.Join(want, "\n"))
	}
	if ff == 0 || cf == 0 {
		// (the Renegades can legitimately spend their whole nest on a raid)
		t.Errorf("the Federation's garrisons or the Cabal's stronghold report no fighters: fed %d cabal %d", ff, cf)
	}
	if u.paperSection != "" {
		t.Errorf("maintenance left the section %q open", u.paperSection)
	}
}

// The night the factions go back to sleep, each says so once, in the
// original's words; after that a sleeping faction isn't mentioned.
func TestPaperFactionsGoToSleep(t *testing.T) {
	u, ps := factionNight(t)
	night := paperDay.Add(10 * time.Hour)
	u.RunDailyMaintenance(night)

	// four quiet days later (everyone gone): the factions sleep
	quiet := night.Add(4 * 24 * time.Hour)
	fixClock(t, quiet)
	for _, p := range ps {
		u.TouchLastSeen(p, night.Unix())
	}
	u.Paper = nil
	u.RunDailyMaintenance(quiet)
	inOrder(t, paperLines(u),
		"=Moving the Cabal", "="+event("All cabal are inactive"),
		"=Moving the Federation", "="+event("All federation are inactive"),
		"=Moving the Renegades", "="+event("All renegades are inactive"),
		"=Calculating Cabal/Fed/Renegade strengths:")

	u.Paper = nil
	next := quiet.Add(24 * time.Hour)
	fixClock(t, next)
	u.RunDailyMaintenance(next)
	if lines := paperLines(u); count(lines, "Moving the") != 0 {
		t.Errorf("sleeping factions in the paper:\n%s", strings.Join(lines, "\n"))
	}
	// the strengths report runs every night regardless (DisplayExpectedRegen)
	if hs := headings(u); len(hs) != 1 || hs[0] != "Calculating Cabal/Fed/Renegade strengths:" {
		t.Errorf("quiet night headings: %v", hs)
	}
}

// The Federation stands down when the last hostile faction does - here the
// Renegades alone were loose.
func TestPaperFederationStandsDownWithTheRenegades(t *testing.T) {
	u := paperWorld(t)
	u.SetConfig("ren_active", "1")
	u.RunDailyMaintenance(paperDay.Add(10 * time.Hour)) // nobody around: quiet
	inOrder(t, paperLines(u),
		"=Moving the Federation", "="+event("All federation are inactive"),
		"=Moving the Renegades", "="+event("All renegades are inactive"))
	if count(paperLines(u), "cabal") != 0 {
		t.Errorf("a Cabal that was never awake went to sleep:\n%s", strings.Join(paperLines(u), "\n"))
	}
}

// A faction strike through a defended sector uses the original's faction
// wording for the defense force and the mines.
func TestPaperFactionStrikeThroughDefenses(t *testing.T) {
	u := paperWorld(t)
	cabal := u.EnsureNPC("cabal")
	fortress := u.gateFactionPlanet(cabal, 5000000, cabalStrongholdName, 15000)
	fortress.SetQuantity(FIGHTERS, 300000)
	victim := trader(t, u, "Khan", neighbor(t, u, fortress.Sector), 10)
	warden := trader(t, u, "Warden", 50, 0)
	garrison(t, u, warden, victim.Sector, 100, 2)
	u.Paper = nil
	home := victim.Sector

	u.factionStrike(cabal, fortress, victim, 200000, Now().Unix())
	inOrder(t, paperLines(u),
		"="+event("200000 cabal fighters attacked Warden's defense force."),
		"="+event(fmt.Sprintf("The Cabal hit mines in sector %d", home)),
		"cabal fighters attacked Khan!",
		"="+event("Khan was destroyed!"))
}

// The re-builders: a heading only on a night something was relinked, and one
// line per link, matching the warps actually added.
func TestPaperSectorRebuilders(t *testing.T) {
	u := paperWorld(t)
	night := paperDay.Add(10 * time.Hour)
	u.RunDailyMaintenance(night)
	if count(paperLines(u), "Re-builders") != 0 {
		t.Fatal("re-builders reported on a night with nothing to relink")
	}

	// strand a sector
	s := 77
	for _, w := range append([]int{}, u.Sectors[s].Warps...) {
		u.Sectors[s].RemoveWarp(w)
		u.Sectors[w].RemoveWarp(s)
	}
	for f := range u.Sectors {
		u.Sectors[f].RemoveWarp(s)
	}
	u.Paper = nil
	next := night.Add(24 * time.Hour)
	u.RunDailyMaintenance(next)
	if len(u.Sectors[s].Warps) != 1 {
		t.Fatalf("sector %d has warps %v after the relinker", s, u.Sectors[s].Warps)
	}
	inOrder(t, paperLines(u),
		"=Sector Re-builders at work.",
		"="+event(fmt.Sprintf("Linked sector #%d to sector #%d", s, u.Sectors[s].Warps[0])))
}

// Repossessed planets revolt in the paper without naming the absent trader.
func TestPaperExpiryRevolts(t *testing.T) {
	u := paperWorld(t)
	sec := outerSector(t, u)
	ghost := trader(t, u, "Ghost", sec, 0)
	ghost.SetQuantity(GENESIS, 1)
	if err := u.UseGenesisDevice(ghost, sec, "Homestead"); err != nil {
		t.Fatal(err)
	}
	u.TouchLastSeen(ghost, paperDay.Add(-31*24*time.Hour).Unix())
	u.Paper = nil
	u.RunDailyMaintenance(paperDay.Add(10 * time.Hour))
	if !ghost.Expired {
		t.Fatal("not expired")
	}
	lines := paperLines(u)
	inOrder(t, lines, "=Abandoned planets revolt:", "Planet Homestead revolted to The ")
	if count(lines, "Ghost") != 0 {
		t.Errorf("the paper names the absent trader:\n%s", strings.Join(lines, "\n"))
	}
}

// --- trimming ---------------------------------------------------------------

// trim_log: maintenance first cuts the paper to its last 75 lines, keeping
// the heading of a section it cut into, then writes the night.
func TestPaperNightlyTrim(t *testing.T) {
	u := paperWorld(t)
	for i := 0; i < 200; i++ {
		u.Report(Now().Unix(), "event %d", i)
	}
	u.RunDailyMaintenance(paperDay.Add(10 * time.Hour))
	lines := paperLines(u)
	if lines[0] != "Trader activity, Thursday, December 10" || lines[1] != event("event 125") {
		t.Fatalf("trimmed paper starts %q, %q", lines[0], lines[1])
	}
	if lines[75] != event("event 199") || lines[76] != "Calculating Cabal/Fed/Renegade strengths:" {
		t.Errorf("night doesn't follow the trimmed day: %q, %q", lines[75], lines[76])
	}
}

func TestPaperTrimSettings(t *testing.T) {
	u := paperWorld(t)
	for i := 0; i < 100; i++ {
		u.Report(Now().Unix(), "event %d", i)
	}
	u.SetConfig("newspaper_lines", "0") // keep everything
	u.trimPaper()
	if len(u.Paper) != 101 {
		t.Errorf("newspaper_lines=0 trimmed to %d", len(u.Paper))
	}
	u.SetConfig("newspaper_lines", "10")
	u.trimPaper()
	if len(u.Paper) != 11 || !u.Paper[0].IsHeading() || u.Paper[10].Text != event("event 99") {
		t.Errorf("trimmed to 10: %v", paperLines(u))
	}

	// a cut landing exactly on a heading keeps no extra line
	p := []*PaperLine{{Text: "Head A"}, {Text: event("a")}, {Text: "Head B"}, {Text: event("b")}}
	if got := trimPaperTo(p, 2); len(got) != 2 || got[0].Text != "Head B" {
		t.Errorf("cut on a heading: %v", got)
	}
	// a cut into a section brings its heading along
	if got := trimPaperTo(p, 1); len(got) != 2 || got[0].Text != "Head B" || got[1].Text != event("b") {
		t.Errorf("cut into a section: %v", got)
	}
	// no heading anywhere above: nothing to bring
	q := []*PaperLine{{Text: event("x")}, {Text: event("y")}}
	if got := trimPaperTo(q, 1); len(got) != 1 || got[0].Text != event("y") {
		t.Errorf("headless cut: %v", got)
	}
}

// Between nightly trims the paper is still bounded.
func TestPaperDaytimeCap(t *testing.T) {
	u := paperWorld(t)
	for i := 0; i < maxPaperLines+500; i++ {
		u.Report(Now().Unix(), "event %d", i)
	}
	if len(u.Paper) > maxPaperLines+1 {
		t.Errorf("paper grew to %d lines", len(u.Paper))
	}
	if !u.Paper[0].IsHeading() || u.Paper[len(u.Paper)-1].Text != event(fmt.Sprintf("event %d", maxPaperLines+499)) {
		t.Errorf("cap kept the wrong lines: first %q last %q", u.Paper[0].Text, u.Paper[len(u.Paper)-1].Text)
	}
}

// --- persistence and moderation --------------------------------------------

func samplePaper(u *UniverseType) {
	u.Report(Now().Unix(), "Kirk attacked Khan")
	u.Report(Now().Unix(), "Khan was destroyed!")
	u.Headline(Now().Unix(), "Moving the Cabal")
	u.Report(Now().Unix(), "All cabal are inactive")
	u.closeSection()
}

func TestPaperPersistsInTheStore(t *testing.T) {
	u := paperWorld(t)
	samplePaper(u)
	path := filepath.Join(t.TempDir(), "w.db")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.SaveUniverse(u.Snapshot()); err != nil {
		t.Fatal(err)
	}
	// a second save replaces, never appends
	if err := store.SaveUniverse(u.Snapshot()); err != nil {
		t.Fatal(err)
	}
	u2 := NewUniverse()
	if ok, err := store.LoadUniverse(u2); err != nil || !ok {
		t.Fatalf("load: %v %v", ok, err)
	}
	if a, b := u.Newspaper(), u2.Newspaper(); fmt.Sprint(a) != fmt.Sprint(b) {
		t.Errorf("paper after reload:\n%v\nwant\n%v", b, a)
	}
}

func TestPaperPersistsInYAML(t *testing.T) {
	u := paperWorld(t)
	samplePaper(u)
	fn := filepath.Join(t.TempDir(), "u.yaml")
	u.SetFilename(fn)
	if err := u.Save(); err != nil {
		t.Fatal(err)
	}
	u2 := NewUniverse()
	u2.SetFilename(fn)
	if err := u2.Load(); err != nil {
		t.Fatal(err)
	}
	if a, b := u.Newspaper(), u2.Newspaper(); fmt.Sprint(a) != fmt.Sprint(b) {
		t.Errorf("paper after YAML reload:\n%v\nwant\n%v", b, a)
	}
}

// A database from before the paper - the live v9 world - opens unchanged:
// same schema version (no migration, so the previous build can still open
// it), the table appears, and the world is all there.
func TestPaperOnAnExistingDatabase(t *testing.T) {
	u := makeTestUniverse(t)
	path := filepath.Join(t.TempDir(), "w.db")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveUniverse(u.Snapshot()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`DROP TABLE newspaper`); err != nil {
		t.Fatal(err)
	}
	store.Close()

	store, err = OpenStore(path)
	if err != nil {
		t.Fatalf("reopen a pre-newspaper database: %v", err)
	}
	defer store.Close()
	var version string
	if err := store.db.QueryRow(`SELECT value FROM meta WHERE key='schema_version'`).Scan(&version); err != nil || version != "9" {
		t.Errorf("schema version %q (%v); the paper must not need a migration", version, err)
	}
	u2 := NewUniverse()
	if ok, err := store.LoadUniverse(u2); err != nil || !ok {
		t.Fatalf("load: %v %v", ok, err)
	}
	if len(u2.Paper) != 0 || len(u2.Players.Players) != len(u.Players.Players) || len(u2.Planets.Planets) != len(u.Planets.Planets) {
		t.Errorf("world after reopen: paper %d, players %d/%d, planets %d/%d",
			len(u2.Paper), len(u2.Players.Players), len(u.Players.Players), len(u2.Planets.Planets), len(u.Planets.Planets))
	}
	samplePaper(u2)
	if err := store.SaveUniverse(u2.Snapshot()); err != nil {
		t.Fatalf("save into the new table: %v", err)
	}
}

// The persister reads a snapshot off the actor: it must be a copy.
func TestPaperSnapshotIsACopy(t *testing.T) {
	u := paperWorld(t)
	samplePaper(u)
	snap := u.Snapshot()
	u.Paper[1].Text = "changed"
	u.Paper = append(u.Paper, &PaperLine{Text: "more"})
	if snap.paper[1].Text != event("Kirk attacked Khan") || len(snap.paper) != 5 {
		t.Errorf("snapshot shares the live paper: %v", snap.paper)
	}
}

// A sysop rename takes the old handle out of the public paper - whole words
// only.
func TestPaperSysopRename(t *testing.T) {
	u := paperWorld(t)
	u.SetConfig("admins", "boss@example.com")
	admin, _ := u.RegisterPlayer("Boss", "boss@example.com", "")
	rude := trader(t, u, "Rudename", 50, 0)
	_ = rude
	u.Report(Now().Unix(), "Rudename attacked Rudenameson")
	u.Report(Now().Unix(), "Rudename was destroyed!")
	if err := u.ForceRename(admin, "Rudename", "Reformed"); err != nil {
		t.Fatal(err)
	}
	inOrder(t, paperLines(u), "="+event("Reformed attacked Rudenameson"), "="+event("Reformed was destroyed!"))
}

func TestReplaceWord(t *testing.T) {
	for _, c := range []struct{ s, old, with, want string }{
		{"Bob hit Bob", "Bob", "Rob", "Rob hit Rob"},
		{"Bobby met Bob", "Bob", "Rob", "Bobby met Rob"},
		{"Bob's battle group", "Bob", "Rob", "Rob's battle group"},
		{"xBob Bob_ Bob1", "Bob", "Rob", "xBob Bob_ Bob1"},
		{"Zoë attacked Zoëy", "Zoë", "Zed", "Zed attacked Zoëy"},
		{"no match", "Bob", "Rob", "no match"},
		{"Bob", "Bob", "Rob", "Rob"},
	} {
		if got := replaceWord(c.s, c.old, c.with); got != c.want {
			t.Errorf("replaceWord(%q, %q, %q) = %q; want %q", c.s, c.old, c.with, got, c.want)
		}
	}
}
