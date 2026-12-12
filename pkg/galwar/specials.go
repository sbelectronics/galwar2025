package galwar

import (
	"fmt"
	"math"
	"math/rand"
)

// Special stockpile items (Sol-sold, carry any number): Plasma devices rewire
// warps, Pulsar bombs wreck a planet's production, and Emergency Warp saves
// you from a combat death. Unlike the original's 15-slot equipped devices,
// these are plain commodities you accumulate and consume - the model the
// original used for plasma and pulsar all along, extended to Emergency Warp.

// PlasmaAction selects what UsePlasma does.
type PlasmaAction int

const (
	PlasmaAdd PlasmaAction = iota
	PlasmaRemove
)

// UsePlasma adds or removes a two-way warp between the player's current
// sector and a target, faithful to the plasma device (GWMISC.PAS:91-168) but
// simplified to add/remove (no mid-warp rerouting). Sectors 1-10 are
// protected and a sector can hold at most max_warps links. Costs 1 plasma and
// 1 turn.
//
// Guardrails, deliberate deviations: the original's only defence against a
// rich player rewiring the galaxy into islands was the nightly Auto-Relinker,
// a sysop toggle that shipped switched off. Here:
//   - a cut that would leave the two sectors unconnected is refused, so no
//     sector can ever be stranded (or a trader trapped);
//   - warps touching the Federation's border ring (the sectors linked
//     directly to 1-10) can't be cut, so the core can't be choked down to a
//     single fortified corridor;
//   - each trader may use plasma_per_day devices a day (default 10);
//   - every use is audited for the sysop, and owners of planets and defense
//     forces at either end hear about it in their news.
func (u *UniverseType) UsePlasma(p *Player, action PlasmaAction, target int) ([]string, error) {
	if p.IsDead() {
		return nil, NewGameError(ErrDead, "You are dead.")
	}
	if p.GetQuantity(PLASMA) < 1 {
		return nil, NewGameError(ErrNotEnoughQuantity, "You have no plasma devices!")
	}
	src := p.Sector
	if src <= 10 {
		return nil, NewGameError(ErrFedRestricted, "Sectors 1 through 10 cannot be plasma-linked.")
	}
	if target < 1 || target >= len(u.Sectors) {
		return nil, NewGameError(ErrNotFound, "There is no such sector!")
	}
	if target <= 10 {
		return nil, NewGameError(ErrFedRestricted, "Sectors 1 through 10 cannot be plasma-linked.")
	}
	if target == src {
		return nil, NewGameError(ErrUnknown, "You can't link a sector to itself.")
	}

	switch action {
	case PlasmaAdd:
		if u.Sectors[src].HasWarp(target) {
			return nil, NewGameError(ErrAlreadyExists, "There is already a warp to that sector.")
		}
		maxWarps := u.ConfigInt("max_warps", 8)
		if len(u.Sectors[src].Warps) >= maxWarps {
			return nil, NewGameError(ErrNotEnoughQuantity, "This sector already has the maximum number of warps.")
		}
		if len(u.Sectors[target].Warps) >= maxWarps {
			return nil, NewGameError(ErrNotEnoughQuantity, "That sector already has the maximum number of warps.")
		}
		if err := u.checkPlasmaRation(p); err != nil {
			return nil, err
		}
		if err := u.spendTurn(p); err != nil {
			return nil, err
		}
		u.Sectors[src].AddWarp(target)
		u.Sectors[target].AddWarp(src)
		u.notePlasma(p, "added", src, target)
		return []string{fmt.Sprintf("High plasma activity detected. A warp now links sectors %d and %d.", src, target)}, nil

	case PlasmaRemove:
		if !u.Sectors[src].HasWarp(target) {
			return nil, NewGameError(ErrNotFound, "There is no warp to that sector.")
		}
		if u.fedBorder(src) || u.fedBorder(target) {
			return nil, NewGameError(ErrFedRestricted, "The Federation guards the warps around its core; they cannot be severed.")
		}
		if !u.connectedWithout(src, target) {
			return nil, NewGameError(ErrFedRestricted, "Severing that warp would strand sectors from the rest of the galaxy. The Federation forbids it.")
		}
		if err := u.checkPlasmaRation(p); err != nil {
			return nil, err
		}
		if err := u.spendTurn(p); err != nil {
			return nil, err
		}
		u.Sectors[src].RemoveWarp(target)
		u.Sectors[target].RemoveWarp(src)
		u.notePlasma(p, "severed", src, target)
		return []string{fmt.Sprintf("High plasma activity detected. The warp between sectors %d and %d is severed.", src, target)}, nil
	}
	return nil, NewGameError(ErrUnknown, "Unknown plasma action.")
}

// unlimitedPlasma is PlasmaRoom's answer when there is no daily limit.
const unlimitedPlasma = math.MaxInt32

// PlasmaRoom is how many more plasma devices the player may use before the
// next nightly maintenance (config plasma_per_day, default 10; 0 or less
// means no limit). The count belongs to the trader, not the ship: dying
// doesn't reset it.
func (u *UniverseType) PlasmaRoom(p *Player) int {
	limit := u.ConfigInt("plasma_per_day", 10)
	if limit <= 0 {
		return unlimitedPlasma
	}
	return max(limit-p.PlasmaUsed, 0)
}

func (u *UniverseType) checkPlasmaRation(p *Player) error {
	if u.PlasmaRoom(p) < 1 {
		return NewGameError(ErrNotEnoughQuantity, fmt.Sprintf(
			"The plasma conduits need to recharge: a trader may use %d plasma devices a day. Try again tomorrow.",
			u.ConfigInt("plasma_per_day", 10)))
	}
	return nil
}

// notePlasma charges a completed plasma use - the device and a use of the
// day's allowance - and records it: an audit entry for the sysop, and news
// for whoever holds a planet or defense force at either end (the original
// logged every use to the news file, "High plasma activity detected").
func (u *UniverseType) notePlasma(p *Player, verb string, src, target int) {
	p.AdjustQuantity(PLASMA, -1)
	p.PlasmaUsed++
	now := Now().Unix()
	u.AddAudit(now, p.GetName(), "plasma", fmt.Sprintf("%s the warp %d<->%d", verb, src, target))
	u.Report(now, "High plasma activity detected.") // anonymous, as in the original (GWMISC.PAS:165)
	told := map[PlayerId]bool{p.Id: true}
	tell := func(owner PlayerId, what string, sec int) {
		if told[owner] {
			return
		}
		if q := u.Players.GetById(owner); q == nil || q.IsNPC() {
			return
		}
		told[owner] = true
		u.AddNews(owner, now, fmt.Sprintf("High plasma activity near your %s in sector %d: %s %s the warp between sectors %d and %d.",
			what, sec, p.GetName(), verb, src, target))
	}
	for _, sec := range []int{src, target} {
		for _, pl := range u.Planets.Planets {
			if pl.Sector == sec {
				tell(pl.Owner, "planet", sec)
			}
		}
		for _, bg := range u.Battlegroups.Battlegroups {
			if bg.Sector == sec {
				tell(bg.Owner, "defense force", sec)
			}
		}
	}
	u.MarkDirty()
}

// fedBorder reports whether sec is in the Federation's border ring: outside
// the core (sectors 1-10) but linked directly to it in either direction.
func (u *UniverseType) fedBorder(sec int) bool {
	if sec <= 10 || sec >= len(u.Sectors) {
		return false
	}
	for _, w := range u.Sectors[sec].Warps {
		if w >= 1 && w <= 10 {
			return true
		}
	}
	for f := 1; f <= 10 && f < len(u.Sectors); f++ {
		if u.Sectors[f].HasWarp(sec) {
			return true
		}
	}
	return false
}

// connectedWithout reports whether a and b can still reach each other, both
// ways, once the warps between them are gone. Removing an edge can only
// split the galaxy if its two ends end up apart, so this is the whole test
// for "would this cut strand anyone".
func (u *UniverseType) connectedWithout(a, b int) bool {
	reaches := func(from, to int) bool {
		seen := make([]bool, len(u.Sectors))
		seen[from] = true
		queue := []int{from}
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			for _, w := range u.Sectors[cur].Warps {
				if (cur == a && w == b) || (cur == b && w == a) {
					continue
				}
				if w < 1 || w >= len(u.Sectors) || seen[w] {
					continue
				}
				if w == to {
					return true
				}
				seen[w] = true
				queue = append(queue, w)
			}
		}
		return false
	}
	return reaches(a, b) && reaches(b, a)
}

// UsePulsar drops pulsar bombs on the player's own planet in the current
// sector, faithful to PulsarBomb (PLANET.PAS:243-325): each bomb destroys up
// to 1000 of each commodity's production, capping the stockpile at 10x the
// new rate. If all three production rates reach zero the planet is destroyed.
// Costs the bombs and 1 turn. You must own the planet; bombing someone
// else's takes a Pulsar Tube (UsePulsarTube).
func (u *UniverseType) UsePulsar(p *Player, bombs int) ([]string, error) {
	if p.IsDead() {
		return nil, NewGameError(ErrDead, "You are dead.")
	}
	if bombs < 1 {
		return nil, NewGameError(ErrNegativeQuantity, "You must drop at least one bomb.")
	}
	planet, err := u.Planets.GetPlanet(p, p.Sector, MUST_EXIST)
	if err != nil {
		return nil, err // no planet here, or you don't own it
	}
	if p.GetQuantity(PULSAR) < bombs {
		return nil, NewGameError(ErrNotEnoughQuantity, "You don't have that many pulsar bombs.")
	}
	if err := u.spendTurn(p); err != nil {
		return nil, err
	}
	p.AdjustQuantity(PULSAR, -bombs)
	report := u.bombPlanet(planet, bombs, 1000*bombs)
	u.MarkDirty()
	return report, nil
}

// UsePulsarTube is the orbital strike: with a Pulsar Tube device you can bomb
// any planet in your sector (owned or not) at 500 production per bomb - the
// original Pulsar Tube's rate (DEVICE.PAS:884). Consumes the bombs and 1 turn;
// notifies an enemy owner. This is the [B] Use Device action.
func (u *UniverseType) UsePulsarTube(p *Player, bombs int) ([]string, error) {
	if p.IsDead() {
		return nil, NewGameError(ErrDead, "You are dead.")
	}
	if p.GetQuantity(PULSARTUBE) < 1 {
		return nil, NewGameError(ErrNotEnoughQuantity, "You don't have a Pulsar Tube.")
	}
	if bombs < 1 {
		return nil, NewGameError(ErrNegativeQuantity, "You must launch at least one bomb.")
	}
	var planet *Planet
	for _, pl := range u.Planets.Planets {
		if pl.Sector == p.Sector {
			planet = pl
			break
		}
	}
	if planet == nil {
		return nil, NewGameError(ErrNotFound, "There is no planet in this sector.")
	}
	if p.GetQuantity(PULSAR) < bombs {
		return nil, NewGameError(ErrNotEnoughQuantity, "You don't have that many pulsar bombs.")
	}
	if err := u.spendTurn(p); err != nil {
		return nil, err
	}
	owner := planet.Owner
	name := planet.Name
	p.AdjustQuantity(PULSAR, -bombs)
	report := u.bombPlanet(planet, bombs, 500*bombs)
	if owner != p.Id {
		u.AddNews(owner, Now().Unix(), fmt.Sprintf("Your planet %s in sector %d was pulsar-bombed from orbit by %s!", name, p.Sector, p.GetName()))
	}
	u.MarkDirty()
	return report, nil
}

// bombPlanet applies damage (bombs' worth of production) to each of the
// planet's ore, organics, and equipment (capping stock at 10x the new rate),
// destroying the planet if all three production rates reach zero. Shared by
// the owned-planet bomb and the orbital Pulsar Tube; both make the paper, as
// in the original (PulsarBomb, PLANET.PAS:314; PulsarLaunch, DEVICE.PAS:954).
func (u *UniverseType) bombPlanet(planet *Planet, bombs, damage int) []string {
	now := Now().Unix()
	report := []string{fmt.Sprintf("Pulsar bombardment of %s:", planet.Name)}
	u.Report(now, "%s hit by %d pulsar bombs!", planet.Name, bombs)
	lost, dead := wreckProduction(planet, damage)
	for i, name := range planetGoods {
		report = append(report, fmt.Sprintf("  %s production destroyed: %d", name, lost[i]))
	}
	if dead {
		u.Report(now, "%s destroyed!", planet.Name)
		report = append(report, fmt.Sprintf("%s's structure collapses - the planet is destroyed!", planet.Name))
		u.Planets.RemovePlanet(planet)
	}
	return report
}

// planetGoods are the commodities a planet produces.
var planetGoods = [3]string{ORE, ORGANICS, EQUIPMENT}

// wreckProduction destroys up to dam of each commodity's production rate and
// trims the stockpile to 10x the new rate (damageplanet, PLANET.PAS:327-363).
// Returns the production lost per planetGoods entry and whether all three
// rates are now zero - a dead planet, which the caller removes.
func wreckProduction(planet *Planet, dam int) (lost [3]int, dead bool) {
	dead = true
	for i, name := range planetGoods {
		c := planet.GetCommodity(name)
		if c == nil {
			continue
		}
		lost[i] = min(c.Prod, dam)
		c.Prod -= lost[i]
		c.Quantity = min(c.Quantity, c.Prod*10)
		if c.Prod > 0 {
			dead = false
		}
	}
	return lost, dead
}

// IsCloaked reports whether a player is hidden by a cloaking device. Binary:
// one or many cloaks give the same effect.
func (p *Player) IsCloaked() bool {
	return p.GetQuantity(CLOAK) >= 1
}

// HasAntiCloak reports whether a player can see through cloaks. Binary.
func (p *Player) HasAntiCloak() bool {
	return p.GetQuantity(ANTICLOAK) >= 1
}

// HasFusionCell reports whether a player can bank unused turns overnight. Binary.
func (p *Player) HasFusionCell() bool {
	return p.GetQuantity(FUSIONCELL) >= 1
}

// HasPlanetScanner reports whether a player can read a planet's defenses before
// invading. Binary.
func (p *Player) HasPlanetScanner() bool {
	return p.GetQuantity(PLANETSCANNER) >= 1
}

// absorbMine consumes one Mine Deflector to negate a mine detonation, returning
// true if one was available. Each deflector stops exactly one blast.
func (u *UniverseType) absorbMine(p *Player) bool {
	if p.GetQuantity(MINEDEFLECTOR) < 1 {
		return false
	}
	p.AdjustQuantity(MINEDEFLECTOR, -1)
	return true
}

// tryEmWarp fires an Emergency Warp if the player carries one: consume it,
// fling them to a random sector, and return true (they cheated death).
// Faithful to CheckEmWarp (TWLIB1.PAS:1604-1621).
func (u *UniverseType) tryEmWarp(p *Player, now int64) bool {
	if p.GetQuantity(EMWARP) < 1 {
		return false
	}
	numsec := len(u.Sectors) - 1
	if numsec < 1 {
		return false
	}
	p.AdjustQuantity(EMWARP, -1)
	// warp to a random OTHER sector - landing back where you started is no
	// escape at all (the original could self-select; we don't)
	dest := 1 + rand.Intn(numsec)
	for numsec > 1 && dest == p.Sector {
		dest = 1 + rand.Intn(numsec)
	}
	p.MoveTo(dest)
	u.AddNews(p.Id, now, "Your Emergency Warp device energized and flung you clear of destruction!")
	return true
}
