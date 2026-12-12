package galwar

import (
	"fmt"
	"log"
	"math"
	"sync"
	"time"
)

// Daily maintenance - the descendant of the original's nightly MAINT run.
// The daemon checks periodically (and immediately at startup) whether the
// UTC date has changed since the last run; missed days collapse into one
// run, like a BBS whose sysop ran maintenance on the first call of the day.

// bil caps commodity stockpiles, as in the original (GLOBALS.PAS: bil=1.5e9).
const bil = 1500000000

type MaintenanceDaemon struct {
	Interval time.Duration

	u        *UniverseType
	quit     chan struct{}
	done     chan struct{}
	started  bool
	stopOnce sync.Once
}

func NewMaintenanceDaemon(u *UniverseType) *MaintenanceDaemon {
	return &MaintenanceDaemon{
		Interval: time.Minute,
		u:        u,
		quit:     make(chan struct{}),
		done:     make(chan struct{}),
	}
}

// Start and Stop are idempotent: a second Start is a no-op, Stop without
// Start returns immediately, and a second Stop just waits again.
func (m *MaintenanceDaemon) Start() {
	if m.started {
		return
	}
	m.started = true
	go m.run()
}

func (m *MaintenanceDaemon) Stop() {
	if !m.started {
		return
	}
	m.stopOnce.Do(func() { close(m.quit) })
	<-m.done
}

func (m *MaintenanceDaemon) run() {
	defer close(m.done)
	m.check()
	t := time.NewTicker(m.Interval)
	defer t.Stop()
	for {
		select {
		case <-m.quit:
			return
		case <-t.C:
			m.check()
		}
	}
}

// check runs the maintenance pass if one is due. A panic inside the pass must
// not take the server down (Do re-raises it here, on this goroutine, where
// nothing else would catch it) - and must not be retried either: the pass is
// not idempotent, so re-running a half-finished one every minute would hand
// out turns and grow planets all day. Instead the day is marked done and the
// failure logged; the next pass is tomorrow's.
func (m *MaintenanceDaemon) check() {
	now := Now()
	defer func() {
		if r := recover(); r != nil {
			log.Printf("BUG: daily maintenance panicked and was abandoned for today: %v", r)
			m.u.Do(func() {
				m.u.SetConfig("last_maint", now.UTC().Format("2006-01-02"))
			})
		}
	}()
	m.u.Do(func() {
		m.u.RunDailyMaintenance(now)
	})
}

// RunDailyMaintenance performs the nightly pass if the UTC date has changed
// since the last run. Returns whether it ran. Must run on the universe actor.
func (u *UniverseType) RunDailyMaintenance(now time.Time) bool {
	today := now.UTC().Format("2006-01-02")
	if u.ConfigString("last_maint", "") == today {
		return false
	}
	unix := now.Unix()

	// trim_log (MAINT1.PAS:461): cut the paper to its last newspaper_lines
	// before tonight's sections are written, so the morning paper is the
	// tail of yesterday plus the night's report
	u.trimPaper()
	defer u.closeSection()

	// update_users (MAINT1.PAS:230-249): turns reset to the daily allowance,
	// not accumulated - turns bought yesterday don't survive the night.
	// Exception: a Fusion Cell (M15) banks the day's unused turns, up to a
	// full day's allowance, to be drawn once tomorrow's allowance runs out.
	turnsPerDay := u.ConfigInt("turns_per_day", 250)
	for _, p := range u.Players.Players {
		if p.HasFusionCell() {
			p.BankedTurns += p.GetQuantity(TURNS)
			if p.BankedTurns > turnsPerDay {
				p.BankedTurns = turnsPerDay
			}
		} else {
			p.BankedTurns = 0 // the cell is the reserve; without it there is none
		}
		p.SetQuantity(TURNS, turnsPerDay)
		p.TurnsBought = 0 // a new day's ration at Sol (turn_buy_limit)
		p.PlasmaUsed = 0  // and of plasma devices (plasma_per_day)
	}

	// the Auto-Relinker (CheckWarps, MAINT1.PAS:536): rejoin any sector cut
	// off from sector 1. UsePlasma refuses stranding cuts, so this is a
	// backstop - for worlds damaged before that rule, and anything else that
	// ever splits the map. Unlike the original it is always on and checks
	// every sector, not a random 3/4 of them.
	u.relinkStrandedSectors(unix)

	// update_ports: the real-time restock (commodity.Restock) subsumes the
	// original's nightly +2*prod; this sweep just keeps long-idle ports from
	// accruing unboundedly stale clocks.
	for _, p := range u.Ports.Ports {
		p.Restock(unix)
	}

	// increase_planets (MAINT1.PAS:161-227); a dormant owner's planets keep
	// producing at their frozen rate but stop compounding (Tier-1 dormancy)
	maxMines := u.ConfigInt("planet_max_mines", 1000)
	maxProd := u.ConfigInt("planet_max_prod", 20000)
	maxCloaks := u.ConfigInt("planet_max_cloaks", 30)
	for _, p := range u.Planets.Planets {
		owner := u.Players.GetById(p.Owner)
		frozen := owner != nil && u.IsDormant(owner, now)
		growPlanet(p, maxMines, maxProd, frozen)
		growPlanetCloaks(p, maxCloaks)
	}

	// Tier-2 dormancy: forfeit the assets of the long-absent and reset them
	// to a starter ship (idempotent via the Expired flag)
	// to the paper, only if a repossessed trader held planets: the revolts,
	// in kill_player's words, without naming the absent trader
	expired := 0
	u.openSection("Abandoned planets revolt:")
	for _, p := range u.Players.Players {
		if u.IsExpired(p, now) {
			u.ExpirePlayer(p, unix)
			expired++
		}
	}
	u.closeSection()

	// Interstel pays nightly interest on bank accounts (bank.go); dormant
	// players' accounts coast
	u.creditBankInterest(now)

	// NPC faction AI: wake/sleep the factions by how utilized the world is,
	// then let the active ones take their turn
	u.runFactionAI(now)

	// re-station the Federation patrol in the fed core (sectors 1-10),
	// replacing fighters worn down by combat overnight (MAINT2.PAS move_feds)
	u.deployFederationGarrisons()

	// DisplayExpectedRegen (MAINT2.PAS:1339), the last word in the paper
	u.reportFactionStrengths(unix)

	// drop delivered news older than a week (the original's trim_message
	// used 3 days; we're a little more generous)
	u.trimNews(now.Add(-7 * 24 * time.Hour).Unix())

	u.SetConfig("last_maint", today) // also marks dirty
	log.Printf("daily maintenance for %s: %d players reset to %d turns, %d ports restocked, %d planets grown, %d expired",
		today, len(u.Players.Players), turnsPerDay, len(u.Ports.Ports), len(u.Planets.Planets), expired)
	return true
}

// relinkStrandedSectors runs the nightly Auto-Relinker and reports what it
// did: the server log and audit trail for the sysop, the paper's "Sector
// Re-builders at work." (CheckWarps, MAINT2.PAS:1175-1194), and news for
// traders, planet owners, and defense-force owners in each rejoined sector.
func (u *UniverseType) relinkStrandedSectors(now int64) int {
	links := u.repairConnectivity()
	u.openSection("Sector Re-builders at work.")
	defer u.closeSection()
	for _, l := range links {
		s, t := l[0], l[1]
		u.Report(now, "Linked sector #%d to sector #%d", s, t)
		log.Printf("auto-relinker: sector %d was cut off; linked it to sector %d", s, t)
		u.AddAudit(now, "maintenance", "relink", fmt.Sprintf("sector %d was cut off; linked it to sector %d", s, t))
		msg := fmt.Sprintf("Sector re-builders were at work overnight: sector %d, cut off from the galaxy, now has a warp to sector %d.", s, t)
		told := map[PlayerId]bool{}
		tell := func(id PlayerId) {
			if told[id] {
				return
			}
			told[id] = true
			if q := u.Players.GetById(id); q != nil && !q.IsNPC() {
				u.AddNews(id, now, msg)
			}
		}
		for _, p := range u.Players.Players {
			if p.Sector == s {
				tell(p.Id)
			}
		}
		for _, pl := range u.Planets.Planets {
			if pl.Sector == s {
				tell(pl.Owner)
			}
		}
		for _, bg := range u.Battlegroups.Battlegroups {
			if bg.Sector == s {
				tell(bg.Owner)
			}
		}
	}
	if len(links) > 0 {
		u.MarkDirty()
	}
	return len(links)
}

// growPlanet applies one day of planetary production, faithful to
// increase_planets (MAINT1.PAS:161-227):
//   - stockpiles grow by their production rates (capped)
//   - production compounds when the stockpile exceeds 10x the rate
//   - fighter/mine production derives from the weighted commodity index
//     t = ore/4 + org/2 + eqp; fighters = t/5, mines = t/1000
//
// Deviation, deliberate: each commodity's production rate is hard-capped at
// maxProd (config planet_max_prod; <= 0 disables). The original's compounding
// works out to ~10%/day growth with no ceiling short of the 1.5e9 stockpile
// cap - survivable only because universes were reset. In a persistent world
// it runs away, so production levels off at the cap and stockpiles then grow
// linearly. A rate already above the cap is clamped down before it accrues.
//
// When frozen (a dormant owner), stockpiles still accrue at the current rate
// but the rate itself stops compounding - the planet coasts instead of
// snowballing while unattended. Derived fighter/mine production is always
// recalculated from the (possibly frozen) rates, so a clamped or damaged
// planet's weapon output follows its commodity output.
func growPlanet(p *Planet, maxMines, maxProd int, frozen bool) {
	ore := p.GetCommodity(ORE)
	org := p.GetCommodity(ORGANICS)
	eqp := p.GetCommodity(EQUIPMENT)
	fighters := p.GetCommodity(FIGHTERS)
	mines := p.GetCommodity(MINES)

	if ore == nil || org == nil || eqp == nil {
		return // not a producing planet; nothing to grow
	}

	capProd := func(c *Commodity) bool {
		if maxProd > 0 && c.Prod > maxProd {
			c.Prod = maxProd
			return true
		}
		return false
	}
	// a planet over the cap (grown before the cap existed, or the cap was
	// lowered) is clamped before today's accrual, weapons included
	clamped := false
	for _, c := range []*Commodity{ore, org, eqp} {
		clamped = capProd(c) || clamped
	}
	if clamped {
		setWeaponProd(fighters, mines, ore, org, eqp)
	}

	for _, c := range []*Commodity{ore, org, eqp} {
		c.Quantity = min(c.Quantity+c.Prod, bil)
	}
	if fighters != nil {
		fighters.Quantity = min(fighters.Quantity+fighters.Prod, bil)
	}
	if mines != nil {
		mines.Quantity = min(mines.Quantity+mines.Prod, maxMines)
	}

	if !frozen {
		for _, c := range []*Commodity{ore, org, eqp} {
			if c.Quantity > c.Prod*10 {
				c.Prod += (c.Quantity - c.Prod*10) / 10
			}
			capProd(c)
		}
	}

	setWeaponProd(fighters, mines, ore, org, eqp)
}

// setWeaponProd derives fighter and mine production from the commodity rates:
// t = ore/4 + org/2 + eqp; fighters = t/5, mines = t/1000 (MAINT1.PAS:201-207).
func setWeaponProd(fighters, mines, ore, org, eqp *Commodity) {
	t := productionIndex(ore, org, eqp)
	if fighters != nil {
		fighters.Prod = t / 5
	}
	if mines != nil {
		mines.Prod = t / 1000
	}
}

// productionIndex is the original's weighted commodity index
// t = ore/4 + org/2 + eqp (oreprodconst/orgprodconst/eqpprodconst).
func productionIndex(ore, org, eqp *Commodity) int {
	return int(math.Round(float64(ore.Prod)/4 + float64(org.Prod)/2 + float64(eqp.Prod)))
}

// cloakUnits is the production index per cloaking device a planet makes each
// night (the original's cloakunits, GLOBALS.PAS:269).
const cloakUnits = 3000

// growPlanetCloaks is the cloak half of increase_planets (MAINT1.PAS:201-213):
// after the day's compounding, a planet turns out one cloaking device per
// cloakUnits of its production index, up to maxCloaks. The rate is kept in the
// cloak row's Prod so the planet report shows it. A planet over the limit (the
// limit was lowered) is trimmed to it, as the original trimmed both cloaks and
// mines (MAINT1.PAS:210-213, 218).
func growPlanetCloaks(p *Planet, maxCloaks int) {
	ore, org, eqp := p.GetCommodity(ORE), p.GetCommodity(ORGANICS), p.GetCommodity(EQUIPMENT)
	if ore == nil || org == nil || eqp == nil {
		return
	}
	rate := productionIndex(ore, org, eqp) / cloakUnits
	cloaks := p.GetCommodity(CLOAK)
	if cloaks == nil {
		if rate == 0 {
			return // nothing to record; planets from before planetary cloaks gain the row when they first produce
		}
		cloaks = &Commodity{Name: CLOAK}
		p.Inventory = append(p.Inventory, cloaks)
	}
	cloaks.Prod = rate
	cloaks.Quantity = max(min(cloaks.Quantity+rate, maxCloaks), 0)
}
