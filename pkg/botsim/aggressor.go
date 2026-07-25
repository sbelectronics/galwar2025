package botsim

import (
	"math/rand"
	"strconv"

	"github.com/sbelectronics/galwar/pkg/galwar"
)

// invasionCooldownDays is how long the Aggressor leaves a planet alone after a
// failed invasion, so it stops hurling fighters at a fortress it can't crack
// (the re-pair rule, applied to conquest).
const invasionCooldownDays = 4

// Aggressor trades to build a war fleet and seizes opportunities: it invades a
// foreign colony it can take in its current sector, garrisons what it captures
// so it isn't immediately retaken, and remembers the fortresses that beat it so
// it doesn't waste a week besieging them. It also snaps up weak ships and sector
// forces it stumbles across (PLAN-BOTS.md 3.4).
type Aggressor struct {
	*Trader
	shipMargin     float64     // required fighter advantage over a ship
	forceMargin    float64     // required advantage over a sector battlegroup
	planetMargin   float64     // required advantage over a planet garrison
	unknownGuess   int         // assumed garrison of a planet it can't scan
	retreatFrac    int         // retreat to repair below this % of a healthy fighter count
	healthyFtr     int         // reference fighter count for the retreat threshold
	planetGarrison int         // fighters to leave defending a captured colony
	scannerReserve int         // credits to bank before buying a Planetary Scanner
	lastInvaded    int         // sector of the last invasion, to judge success next turn
	coolPlanets    map[int]int // planet sector -> day it's worth attacking again
}

// NewAggressor builds an Aggressor brain.
func NewAggressor(name string, rng *rand.Rand) *Aggressor {
	t := NewTrader(name, "aggressor", rng)
	t.fighterGoalRatio = 1.5 // a war footing: more fighters than cargo holds
	t.fighterFloor = 100
	return &Aggressor{
		Trader: t, shipMargin: 1.5, forceMargin: 1.3, planetMargin: 1.5,
		unknownGuess: 500, healthyFtr: 200, retreatFrac: 40,
		planetGarrison: 800, scannerReserve: 5000, coolPlanets: map[int]int{},
	}
}

// Plan hunts a fight, then a planet, before falling back to trading.
func (a *Aggressor) Plan(v *View) Action {
	if !v.Self.HasTurns() {
		return pass()
	}
	if sr, ok := a.insureEmwarp(v); ok {
		return sr
	}
	a.reviewLastInvasion(v) // did our last assault take the planet, or should we cool it?

	// prioritize a Planetary Scanner: it's what lets the Aggressor pick winnable
	// invasions instead of bleeding fighters against fortresses blind. Until it
	// owns one, hold back reinvestment so the credits accumulate for it.
	haveScanner := v.Self.Devices[galwar.PLANETSCANNER] > 0
	if haveScanner {
		a.reinvestReserve = 15000
	} else {
		a.reinvestReserve = v.Prices.Scanner + a.scannerReserve
	}

	// too weak to fight: fall back to the Trader (restock/retreat/trade/rebuild)
	if v.Self.Fighters < a.healthyFtr*a.retreatFrac/100 {
		return a.Trader.Plan(v)
	}

	if !haveScanner {
		if act, ok := a.buyScanner(v); ok {
			return act
		}
	}
	// standing on a colony we hold: reinforce it so it isn't retaken
	if act, ok := a.holdPlanet(v); ok {
		return act
	}
	// snap up a weak ship or planet right here (opportunistic capture), skipping
	// any planet a recent failure cooled
	if v.Self.Sector > 10 {
		if act, ok := a.attackShip(v); ok {
			return act
		}
	}
	if act, ok := a.invade(v); ok {
		return act
	}
	if act, ok := a.chargeForce(v); ok {
		return act
	}
	// with a scanner in hand, march on the nearest colony we've scanned and know
	// we can take (no speculative marches on fortresses we can't read)
	if haveScanner {
		if act, ok := a.huntPlanet(v); ok {
			return act
		}
	}
	return a.Trader.Plan(v)
}

// reviewLastInvasion rests the planet we just assaulted for a while, win or
// lose. A win means we hold it (garrison it and move on to the next target); a
// loss means it beat us (don't charge back in). Either way, cooling it stops the
// aggressor from thrashing on one colony and spreads its conquest across the map.
func (a *Aggressor) reviewLastInvasion(v *View) {
	if a.lastInvaded == 0 {
		return
	}
	a.coolPlanets[a.lastInvaded] = v.Day + invasionCooldownDays
	a.lastInvaded = 0
}

// canTake reports whether we out-gun a planet's garrison by the required margin,
// using the scanned figure when known and a conservative guess otherwise.
func (a *Aggressor) canTake(knownDefense bool, garrison, myFighters int) bool {
	est := a.unknownGuess
	if knownDefense {
		est = garrison
	}
	return float64(myFighters) >= a.planetMargin*float64(est)
}

// invade attacks a foreign planet in the current sector when it looks takeable
// and isn't on cooldown from a recent failure.
func (a *Aggressor) invade(v *View) (Action, bool) {
	for _, pl := range v.Here.Planets {
		if pl.Mine || pl.Sector <= 10 || isFactionOwner(pl.OwnerName) {
			continue
		}
		if a.coolPlanets[pl.Sector] > v.Day {
			continue // it beat us recently; leave it be
		}
		if !a.canTake(pl.KnownDefense, pl.Fighters, v.Self.Fighters) {
			continue
		}
		a.lastInvaded = pl.Sector
		commit := v.Self.Fighters * 8 / 10
		return act("invade", "l", "y", strconv.Itoa(commit)).
			withDetail(map[string]any{"planet": pl.Name, "owner": pl.OwnerName,
				"my_fighters": v.Self.Fighters, "known_defense": pl.KnownDefense}), true
	}
	return Action{}, false
}

// buyScanner routes to the Amazing Devices shop and buys a Planetary Scanner
// once the Aggressor has banked enough (reinvestment is held back until then).
// Bounded so it never loops buying zero; falls through to trading if it can't
// reach the shop or pay.
func (a *Aggressor) buyScanner(v *View) (Action, bool) {
	if v.Self.Money < v.Prices.Scanner+a.scannerReserve {
		return Action{}, false // still saving up
	}
	shop := v.Mem.NearestServicePort(v.Self.Sector, galwar.AmazingDevices)
	if shop == 0 {
		return Action{}, false
	}
	if v.Self.Sector != shop {
		return a.moveToward(v, shop), true
	}
	port, ok := v.Here.Port()
	if !ok || port.Kind != galwar.AmazingDevices {
		return Action{}, false
	}
	idx := port.MenuIndex(galwar.PLANETSCANNER)
	if idx == 0 {
		return Action{}, false
	}
	a.lastDockMoney = -1
	return act("buy_device", "p", strconv.Itoa(idx), "1", "q").
		withDetail(map[string]any{"device": galwar.PLANETSCANNER}), true
}

// huntPlanet marches on the nearest remembered colony the Aggressor has scanned
// and knows it can take - a deliberate campaign of conquest rather than waiting
// to stumble on one. It only targets scanner-known planets, so it never bleeds
// fighters marching blind into a fortress.
func (a *Aggressor) huntPlanet(v *View) (Action, bool) {
	cur := v.Self.Sector
	best, bestDist := 0, 1<<30
	for _, pl := range v.Mem.ForeignPlanets() {
		if pl.Sector <= 10 || pl.Mine || isFactionOwner(pl.OwnerName) {
			continue
		}
		if !pl.KnownDefense || a.coolPlanets[pl.Sector] > v.Day {
			continue // unscanned, or recently taken/lost/repelled us
		}
		if !a.canTake(true, pl.Garrison, v.Self.Fighters) {
			continue
		}
		route := v.Mem.SafeRoute(cur, pl.Sector, v.Day)
		if route == nil {
			continue // not reachable over the known-safe map yet
		}
		if d := len(route) - 1; d < bestDist {
			best, bestDist = pl.Sector, d
		}
	}
	if best == 0 {
		return Action{}, false
	}
	a.job, a.dest = "", 0 // drop the trade goal; we're on campaign
	return a.moveToward(v, best), true
}

// holdPlanet reinforces a captured colony the Aggressor is standing on, leaving
// fighters to defend it - but only genuine surplus above the ship's own escort
// goal, so it never strips itself to garrison a rock.
func (a *Aggressor) holdPlanet(v *View) (Action, bool) {
	spare := v.Self.Fighters - a.fighterGoal(v)
	if spare <= 0 {
		return Action{}, false
	}
	for _, pl := range v.Here.Planets {
		if !pl.Mine || !pl.KnownDefense {
			continue
		}
		if pl.Fighters >= a.planetGarrison {
			continue
		}
		leave := pl.Fighters + spare
		if leave > a.planetGarrison {
			leave = a.planetGarrison
		}
		return act("planet_transfer", "l", "f", strconv.Itoa(leave), "l").
			withDetail(map[string]any{"sector": pl.Sector, "garrison": leave}), true
	}
	return Action{}, false
}

// attackShip attacks the weakest beatable enemy ship in the current sector.
func (a *Aggressor) attackShip(v *View) (Action, bool) {
	best, bestIdx := -1, -1
	for i, sh := range v.Here.Ships {
		if sh.Value < v.Prices.TargetFloor { // don't farm newbies (mirrors the faction floor)
			continue
		}
		est := estFighters(sh.Value, v.Prices.Fighter)
		if float64(v.Self.Fighters) < a.shipMargin*float64(est) {
			continue
		}
		if best == -1 || sh.Value < best { // prefer the softest qualifying target
			best, bestIdx = sh.Value, i
		}
	}
	if bestIdx < 0 {
		return Action{}, false
	}
	// [A] dialog: pick target (1-based, same visible order), confirm, commit all
	return act("attack", "a", strconv.Itoa(bestIdx+1), "y", strconv.Itoa(v.Self.Fighters)).
		withDetail(map[string]any{"target": v.Here.Ships[bestIdx].Name, "my_fighters": v.Self.Fighters,
			"est_enemy": estFighters(best, v.Prices.Fighter)}), true
}

// chargeForce moves into an adjacent sector holding a known, weaker hostile
// battlegroup - the move itself triggers the fight (MovePlayer's conflict).
func (a *Aggressor) chargeForce(v *View) (Action, bool) {
	for _, w := range v.Here.Warps {
		sv, ok := v.Scan[w]
		if !ok || w <= 10 {
			continue
		}
		for _, bg := range sv.Battlegroups {
			if bg.Mine || bg.Protector || bg.Fighters <= 0 {
				continue
			}
			if float64(v.Self.Fighters) < a.forceMargin*float64(bg.Fighters) {
				continue
			}
			a.job, a.dest = "", 0 // abandon the trade goal; we're hunting
			return act("attack", "m", strconv.Itoa(w)).
				withDetail(map[string]any{"charge_sector": w, "enemy_fighters": bg.Fighters,
					"my_fighters": v.Self.Fighters}), true
		}
	}
	return Action{}, false
}

// estFighters converts a public net-worth estimate into a guess of a ship's
// fighter strength. Fighters are only a fraction of a player's value (which also
// counts cargo, holds, and bank), so this deliberately underestimates - the
// Aggressor will sometimes bite off more than it can chew, which is the point.
func estFighters(value, costFighter int) int {
	if costFighter <= 0 {
		costFighter = 98
	}
	return value / costFighter / 3
}

// isFactionOwner reports whether a name looks like one of the NPC factions,
// whose strongholds an Aggressor should leave alone.
func isFactionOwner(name string) bool {
	switch name {
	case "The Federation", "The Cabal", "The Renegades", "Federation", "Cabal", "Renegades":
		return true
	}
	return false
}
