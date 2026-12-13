package galwar

import (
	"strings"
	"testing"
	"time"
)

// Cabal side fights: on the way to its target, and in the target's own
// sector, a Cabal fleet attacks the ships and planets it meets with a
// squadron of cabal_collateral_pct (2%) of the owner's net worth.
//
// The world is a chain 1-2-...-30 with the stronghold at 25 and the target at
// 12, so the route is 25, 24, ..., 12 and anything parked in 13-24 is passed.

const sideTarget, sideStronghold = 12, 25

func sideWorld(t *testing.T) (*UniverseType, *Player, *Planet, *Player) {
	t.Helper()
	u, cabal, fortress := fedSpaceWorld(t, 30, sideStronghold, 1000000)
	target := sittingDuck(t, u, "Quarry", sideTarget, 1000000)
	return u, cabal, fortress, target
}

func squadronFor(u *UniverseType, owner *Player) int {
	return u.PlayerValue(owner) * 2 / 100 / 98
}

func strike(u *UniverseType, cabal *Player, fortress *Planet, target *Player) {
	u.factionStrike(cabal, fortress, target, 100000, time.Now().Unix())
}

// A well-defended ship on the route loses a slice. Each fight is a coin flip
// per fighter, so the loss averages the squadron's size and can run past it,
// but never near the ship's whole escort.
func TestCabalSideFightShipSurvives(t *testing.T) {
	u, cabal, fortress, target := sideWorld(t)
	p := sittingDuck(t, u, "Passerby", 20, 100000)
	squad := squadronFor(u, p)

	strike(u, cabal, fortress, target)
	lost := 100000 - p.GetQuantity(FIGHTERS)
	if p.IsDead() || lost <= 0 || lost > 3*squad {
		t.Errorf("lost %d fighters (dead=%v); want about the %d-ship squadron", lost, p.IsDead(), squad)
	}
	news := strings.Join(u.TakeNews(p.Id), "\n")
	if !strings.Contains(news, "A Cabal squadron passing through sector 20 attacked you") {
		t.Errorf("news: %q", news)
	}
	if !strings.Contains(strings.Join(paperLines(u), "\n"), "cabal fighters attacked Passerby!") {
		t.Error("the paper doesn't report the side fight")
	}
}

// A ship with less than the squadron in fighters is destroyed - unless an
// Emergency Warp saves it.
func TestCabalSideFightUnderDefended(t *testing.T) {
	u, cabal, fortress, target := sideWorld(t)
	p := sittingDuck(t, u, "Thin", 20, 10)
	strike(u, cabal, fortress, target)
	if !p.IsDead() {
		t.Errorf("a 10-fighter ship worth %d survived a %d-ship squadron", u.PlayerValue(p), squadronFor(u, p))
	}

	u, cabal, fortress, target = sideWorld(t)
	p = sittingDuck(t, u, "Lucky", 20, 10)
	p.SetQuantity(EMWARP, 1)
	strike(u, cabal, fortress, target)
	if p.IsDead() || p.GetQuantity(EMWARP) != 0 {
		t.Errorf("the Emergency Warp didn't save the ship: dead=%v warps=%d", p.IsDead(), p.GetQuantity(EMWARP))
	}
}

// Others in the target's own sector are attacked too, after the target.
func TestCabalSideFightAtDestination(t *testing.T) {
	u, cabal, fortress, target := sideWorld(t)
	target.SetQuantity(FIGHTERS, 1000) // so the fleet outlasts the target
	p := sittingDuck(t, u, "Neighbor", sideTarget, 100000)
	strike(u, cabal, fortress, target)
	if p.GetQuantity(FIGHTERS) == 100000 {
		t.Error("a bystander in the target's sector wasn't attacked")
	}
	if !target.IsDead() {
		t.Error("the target itself wasn't struck")
	}
}

// A target stronger than the whole fleet doesn't shield its neighbors: the
// squadrons go out before the main body engages.
func TestCabalSideFightBeforeStrongTarget(t *testing.T) {
	u, cabal, fortress, target := sideWorld(t) // target: 1,000,000 fighters
	p := sittingDuck(t, u, "Docked", sideTarget, 100)
	strike(u, cabal, fortress, target) // a 100,000-ship fleet
	if !p.IsDead() {
		t.Errorf("a 100-fighter ship beside a strong target wasn't attacked: %d fighters", p.GetQuantity(FIGHTERS))
	}
	if target.GetQuantity(FIGHTERS) == 1000000 {
		t.Error("the main strike didn't follow")
	}
}

// Who is spared: newcomers below the floor, dormant players, anyone already
// struck tonight, and everyone when the setting is 0. (Cloaks give a chance,
// not immunity: TestCabalCloakOdds.)
func TestCabalSideFightSpares(t *testing.T) {
	cases := []struct {
		name  string
		setup func(u *UniverseType, p *Player)
	}{
		{"newcomer", func(u *UniverseType, p *Player) { p.Money = 0 }},
		{"dormant", func(u *UniverseType, p *Player) { p.LastSeen = time.Now().Add(-10 * 24 * time.Hour).Unix() }},
		{"struck tonight", func(u *UniverseType, p *Player) { u.nightStruck = map[PlayerId]bool{p.Id: true} }},
		{"turned off", func(u *UniverseType, p *Player) { u.SetConfig("cabal_collateral_pct", "0") }},
	}
	for _, c := range cases {
		u, cabal, fortress, target := sideWorld(t)
		p := sittingDuck(t, u, "Spared", 20, 100)
		c.setup(u, p)
		strike(u, cabal, fortress, target)
		if p.IsDead() || p.GetQuantity(FIGHTERS) != 100 {
			t.Errorf("%s: attacked (dead=%v, fighters=%d)", c.name, p.IsDead(), p.GetQuantity(FIGHTERS))
		}
	}
}

// An Emergency Warp can fling a ship onto the fleet's remaining route; it is
// not attacked a second time.
func TestCabalSideFightWarpedShipNotHitTwice(t *testing.T) {
	for i := 0; i < 200; i++ {
		u, cabal, fortress, target := sideWorld(t)
		p := sittingDuck(t, u, "Lucky", 20, 10)
		p.SetQuantity(EMWARP, 1)
		strike(u, cabal, fortress, target)
		if p.IsDead() {
			t.Fatalf("run %d: warped to sector %d and destroyed by the same fleet", i, p.Sector)
		}
		if u.nightStruck != nil {
			t.Fatal("a strike outside the nightly pass left its struck set behind")
		}
	}
}

// Against the Cabal a cloak hides 10% per device, capped at 75%.
func TestCabalCloakChance(t *testing.T) {
	u := linearUniverse(t, 5)
	for cloaks, want := range map[int]int{0: 0, 1: 10, 3: 30, 7: 70, 8: 75, 30: 75, -1: 0} {
		if got := u.CabalCloakChance(cloaks); got != want {
			t.Errorf("%d cloaks: %d%%, want %d%%", cloaks, got, want)
		}
	}
	u.SetConfig("cabal_cloak_max_pct", "50")
	if got := u.CabalCloakChance(30); got != 50 {
		t.Errorf("with the cap set to 50: %d%%", got)
	}
}

// A cloaked ship or planet the Cabal passes is hidden about as often as its
// cloaks promise - and a fully cloaked one still gets spotted a quarter of the
// time. 400 looks: at 75% that is 300 +/- ~9, so 250..350 is far outside
// chance.
func TestCabalCloakOdds(t *testing.T) {
	hiddenShips, hiddenPlanets := 0, 0
	for i := 0; i < 400; i++ {
		u, cabal, fortress, target := sideWorld(t)
		p := sittingDuck(t, u, "Shadow", 20, 1000000)
		p.SetQuantity(CLOAK, 30)
		owner := sittingDuck(t, u, "Veiled", 3, 0)
		pl := u.NewPlanet(owner.Id, 21, "Mirage")
		pl.SetQuantity(FIGHTERS, 1000000)
		pl.SetQuantity(CLOAK, 30) // 95% against players, 75% against the Cabal
		strike(u, cabal, fortress, target)
		if p.GetQuantity(FIGHTERS) == 1000000 {
			hiddenShips++
			if i == 0 || hiddenShips == 1 {
				if news := strings.Join(u.TakeNews(p.Id), "\n"); !strings.Contains(news, "without spotting you - your cloak held") {
					t.Errorf("hidden ship not told: %q", news)
				}
			}
		}
		if pl.GetQuantity(FIGHTERS) == 1000000 {
			hiddenPlanets++
		}
	}
	for what, n := range map[string]int{"ships": hiddenShips, "planets": hiddenPlanets} {
		if n < 250 || n > 350 {
			t.Errorf("fully cloaked %s were hidden %d times in 400; want about 300 (75%%)", what, n)
		}
	}
}

// The Cabal always finds the ship it is hunting, however cloaked.
func TestCabalSeesItsTarget(t *testing.T) {
	for i := 0; i < 50; i++ {
		u, cabal, fortress, _ := sideWorld(t)
		target := sittingDuck(t, u, "Ghostly", sideTarget, 1000000)
		target.SetQuantity(CLOAK, 30)
		strike(u, cabal, fortress, target)
		if target.GetQuantity(FIGHTERS) == 1000000 {
			t.Fatalf("run %d: the Cabal missed a cloaked target it was hunting", i)
		}
	}
	// and its hunt and raids pick cloaked players
	u, cabal, fortress := fedSpaceWorld(t, 20, 15, 100000)
	p := sittingDuck(t, u, "Cloaked", 5, 1000)
	p.SetQuantity(CLOAK, 30)
	if top := u.topActivePlayer(time.Now()); top != p {
		t.Errorf("the leader hunt skipped a cloaked leader: %v", top)
	}
	if hit := u.factionMayhem(cabal, fortress, time.Now(), 1, nil); hit != 1 {
		t.Error("a raid skipped a cloaked player")
	}
}

// Each ship is struck at most once a night: a side fight marks it.
func TestCabalSideFightMarksStruck(t *testing.T) {
	u, cabal, fortress, target := sideWorld(t)
	p := sittingDuck(t, u, "Marked", 20, 100000)
	u.nightStruck = map[PlayerId]bool{}
	strike(u, cabal, fortress, target)
	if !u.nightStruck[p.Id] {
		t.Error("the side fight didn't mark the ship as struck tonight")
	}
	before := p.GetQuantity(FIGHTERS)
	strike(u, cabal, fortress, target)
	if p.GetQuantity(FIGHTERS) != before {
		t.Error("the same ship was struck twice in one night")
	}
}

// A planet is attacked with a squadron sized to its OWNER's net worth, so a
// rich player's lightly held planet falls - and becomes the Cabal's.
func TestCabalSideFightTakesPlanet(t *testing.T) {
	u, cabal, fortress, target := sideWorld(t)
	owner := sittingDuck(t, u, "Magnate", 3, 0) // far from the route
	owner.Money = 50000000
	pl := u.NewPlanet(owner.Id, 20, "Outpost")
	pl.SetQuantity(FIGHTERS, 100)
	pl.SetQuantity(MINES, 2)

	strike(u, cabal, fortress, target)
	if pl.Owner != cabal.Id {
		t.Fatalf("a 100-fighter planet held against a %d-ship squadron", squadronFor(u, owner))
	}
	if pl.GetQuantity(FIGHTERS) < 1 || pl.GetQuantity(MINES) != 0 {
		t.Errorf("captured planet: %d fighters, %d mines; want a Cabal garrison and no mines", pl.GetQuantity(FIGHTERS), pl.GetQuantity(MINES))
	}
	if news := strings.Join(u.TakeNews(owner.Id), "\n"); !strings.Contains(news, "took the planet") {
		t.Errorf("owner not told: %q", news)
	}
	if paper := strings.Join(paperLines(u), "\n"); !strings.Contains(paper, "The Cabal defeated Magnate's defenses and took planet Outpost.") {
		t.Errorf("paper:\n%s", paper)
	}
}

// A planet defended past the squadron holds, losing at most the squadron.
func TestCabalSideFightPlanetHolds(t *testing.T) {
	u, cabal, fortress, target := sideWorld(t)
	owner := sittingDuck(t, u, "Builder", 3, 0)
	pl := u.NewPlanet(owner.Id, 20, "Bastion")
	pl.SetQuantity(FIGHTERS, 1000000)
	squad := squadronFor(u, owner)

	strike(u, cabal, fortress, target)
	lost := 1000000 - pl.GetQuantity(FIGHTERS)
	if pl.Owner != owner.Id || lost <= 0 || lost > 3*squad {
		t.Errorf("owner kept=%v, lost %d; want held, about the %d-ship squadron lost", pl.Owner == owner.Id, lost, squad)
	}
	if news := strings.Join(u.TakeNews(owner.Id), "\n"); !strings.Contains(news, "the planet held") {
		t.Errorf("owner not told: %q", news)
	}
}

// A cloaked planet can trick the Cabal; faction planets and newcomers'
// planets are left alone.
func TestCabalSideFightPlanetSpares(t *testing.T) {
	tricked := 0
	for i := 0; i < 30; i++ {
		u, cabal, fortress, target := sideWorld(t)
		owner := sittingDuck(t, u, "Veiled", 3, 0)
		pl := u.NewPlanet(owner.Id, 20, "Mirage")
		pl.SetQuantity(FIGHTERS, 1000000)
		pl.SetQuantity(CLOAK, 5) // 50%: all-or-none in 30 tries is ~1 in 500 million
		strike(u, cabal, fortress, target)
		if pl.GetQuantity(FIGHTERS) == 1000000 {
			tricked++
			if news := strings.Join(u.TakeNews(owner.Id), "\n"); !strings.Contains(news, "tricked by Mirage's cloak") {
				t.Fatalf("tricked, but the owner wasn't told: %q", news)
			}
		}
	}
	if tricked == 0 || tricked == 30 {
		t.Errorf("a 50%% cloak tricked the Cabal %d times in 30", tricked)
	}

	u, cabal, fortress, target := sideWorld(t)
	ren := u.EnsureNPC("renegades")
	nest := u.NewPlanet(ren.Id, 20, renegadeNestName)
	nest.SetQuantity(FIGHTERS, 10)
	newbie := sittingDuck(t, u, "Newbie", 3, 0)
	newbie.Money = 0
	small := u.NewPlanet(newbie.Id, 21, "Starter")
	small.SetQuantity(FIGHTERS, 10)
	strike(u, cabal, fortress, target)
	if nest.Owner != ren.Id || nest.GetQuantity(FIGHTERS) != 10 {
		t.Error("the Cabal attacked a faction's planet")
	}
	if small.Owner != newbie.Id || small.GetQuantity(FIGHTERS) != 10 {
		t.Error("the Cabal attacked a newcomer's planet")
	}
}

// The Renegades strike only their target.
func TestRenegadesNoSideFights(t *testing.T) {
	u := linearUniverse(t, 30)
	ren := u.EnsureNPC("renegades")
	nest := u.NewPlanet(ren.Id, sideStronghold, renegadeNestName)
	nest.SetQuantity(FIGHTERS, 1000000)
	target := sittingDuck(t, u, "Quarry", sideTarget, 1000000)
	p := sittingDuck(t, u, "Passerby", 20, 100)
	u.factionStrike(ren, nest, target, 100000, time.Now().Unix())
	if p.GetQuantity(FIGHTERS) != 100 || p.IsDead() {
		t.Error("a Renegade fleet fought a side battle")
	}
}

// Side fights come out of the strike: a fleet that spends itself on the way
// never reaches the target.
func TestCabalSideFightWeakensStrike(t *testing.T) {
	u, cabal, fortress, target := sideWorld(t)
	owner := sittingDuck(t, u, "Wall", 3, 0)
	owner.Money = 500000000 // squadron ~ 100,000: the whole fleet
	pl := u.NewPlanet(owner.Id, 20, "Rampart")
	pl.SetQuantity(FIGHTERS, 5000000)
	u.factionStrike(cabal, fortress, target, 20000, time.Now().Unix())
	if target.GetQuantity(FIGHTERS) != 1000000 {
		t.Errorf("the strike reached the target after spending itself on a side fight: %d", target.GetQuantity(FIGHTERS))
	}
}

// worth sets a player's net worth exactly, through their credits.
func worth(u *UniverseType, p *Player, w int) {
	p.Money += w - u.PlayerValue(p)
}

// The Cabal's floor is 4 starter ships: 4 x 67,100 = 268,400 by default.
func TestCabalFloor(t *testing.T) {
	u := linearUniverse(t, 5)
	if got := u.StartingValue(); got != 67100 {
		t.Errorf("starting value %d, want 67,100", got)
	}
	// a fresh starter ship is worth exactly the starting value
	p, err := u.RegisterPlayer("Rookie", "rookie@x.com", "")
	if err != nil {
		t.Fatal(err)
	}
	if got := u.PlayerValue(p); got != u.StartingValue() {
		t.Errorf("a new ship is worth %d; StartingValue says %d", got, u.StartingValue())
	}
	cabal, ren := u.EnsureNPC("cabal"), u.EnsureNPC("renegades")
	if got := u.factionFloor(cabal); got != 268400 {
		t.Errorf("Cabal floor %d, want 268,400", got)
	}
	if got := u.factionFloor(ren); got != 200000 {
		t.Errorf("Renegade floor %d, want faction_target_floor's 200,000", got)
	}
	// it follows the settings: the multiple, the kit, and a higher general floor
	u.SetConfig("cabal_min_value_x", "10")
	if got := u.factionFloor(cabal); got != 671000 {
		t.Errorf("at 10x: %d", got)
	}
	u.SetConfig("starting_credits", "45000")
	if got := u.factionFloor(cabal); got != 771000 {
		t.Errorf("with a bigger kit: %d", got)
	}
	u.SetConfig("faction_target_floor", "900000")
	if got := u.factionFloor(cabal); got != 900000 {
		t.Errorf("a higher general floor should win: %d", got)
	}
}

// Under the floor, a bystander and their planets are left alone; just over
// it, they are fair game.
func TestCabalFloorSparesBystanders(t *testing.T) {
	for _, c := range []struct {
		worth    int
		attacked bool
	}{{268399, false}, {268400, true}} {
		u, cabal, fortress, target := sideWorld(t)
		p := sittingDuck(t, u, "Settler", 20, 10)
		// same sector as the ship: ships are taken first, so a captured planet
		// can't drop the owner under the floor before the ship is reached
		pl := u.NewPlanet(p.Id, 20, "Homestead")
		pl.SetQuantity(FIGHTERS, 1)
		worth(u, p, c.worth)
		strike(u, cabal, fortress, target)
		shipHit := p.IsDead() || p.GetQuantity(FIGHTERS) != 10
		planetHit := pl.Owner != p.Id || pl.GetQuantity(FIGHTERS) != 1
		if shipHit != c.attacked || planetHit != c.attacked {
			t.Errorf("worth %d: ship attacked=%v, planet attacked=%v; want %v", c.worth, shipHit, planetHit, c.attacked)
		}
	}
}

// The floor holds for the Cabal's hunt and raids too; the Renegades keep
// the general 200,000 floor.
func TestCabalFloorSparesTargets(t *testing.T) {
	u, cabal, fortress := fedSpaceWorld(t, 20, 15, 100000)
	p := sittingDuck(t, u, "Climber", 5, 1000)
	worth(u, p, 250000) // over 200,000, under 268,400
	if hit := u.factionMayhem(cabal, fortress, time.Now(), 1, nil); hit != 0 {
		t.Error("a Cabal raid struck a player under its floor")
	}
	ren := u.EnsureNPC("renegades")
	nest := u.NewPlanet(ren.Id, 15, renegadeNestName)
	nest.SetQuantity(FIGHTERS, 100000)
	if hit := u.factionMayhem(ren, nest, time.Now(), 1, nil); hit != 1 {
		t.Error("the Renegades should still raid a player over their 200,000 floor")
	}

	// the nightly leader hunt and raids skip players under the Cabal's floor
	// (the Renegades kept asleep: they'd rightly raid these players)
	u, _, _ = fedSpaceWorld(t, 20, 15, 100000)
	for i, name := range []string{"Alpha", "Beta", "Gamma"} {
		q := sittingDuck(t, u, name, 5+i, 1000)
		worth(u, q, 250000+i)
	}
	u.SetConfig("cabal_wake_value", "200000")
	u.SetConfig("cabal_sleep_value", "100000")
	u.SetConfig("cabal_active", "1")
	u.SetConfig("ren_min_players", "99")
	u.runFactionAI(time.Now())
	if u.ConfigInt("cabal_active", 0) != 1 {
		t.Fatal("the Cabal didn't wake for the test")
	}
	for _, q := range u.Players.Players {
		if !q.IsNPC() && (q.IsDead() || q.GetQuantity(FIGHTERS) != 1000) {
			t.Errorf("%s, under the Cabal's floor, was struck", q.Name)
		}
	}
}
