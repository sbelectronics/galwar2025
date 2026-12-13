package galwar

import (
	"fmt"
	"math/rand"
	"time"
)

// Cabal side fights. The original's Cabal attacked every player and planet in
// every sector its fleets passed through, with the whole fleet
// (move_cabal -> cabal_attack_player / cabal_attack_planet,
// MAINT2.PAS:129-189, 319-339). Ours does too, but measured: against each
// ship or planet it meets it sends a squadron of cabal_collateral_pct (2%) of
// the owner's net worth, in fighters, drawn from the passing fleet. Survivors
// rejoin the fleet, so every side fight weakens the strike.
//
// The rule a player learns: keep fighters worth at least that share of your
// net worth on your ship, and on each of your planets. Do that and a passing
// Cabal fleet costs you a slice; don't, and it can destroy your ship or take
// your planet.
//
// Who is spared, as from all Cabal strikes: players worth less than the
// Cabal's floor (factionFloor: 4x a starter ship, 268,400 by default) and
// their planets, dormant players and their planets, and planets owned by a
// faction. No player's ship is struck more than once a
// night (nightStruck). The Renegades don't fight side battles.
//
// Cloaks: the Cabal are good at spotting things. A ship or planet it meets
// gets a cloak roll - 10% per Cloaking Device, as planetary cloaks work, but
// capped at cabal_cloak_max_pct (75%) rather than 95%. The strike's own
// target is always found, cloaked or not: the Cabal hunts it on purpose.

// cabalSideFights attacks the ships and planets in sector, other than the
// strike's target, with squadrons from fleet. A no-op for any faction but the
// Cabal.
func (u *UniverseType) cabalSideFights(faction *Player, sector int, target *Player, fleet *int, now int64) {
	if faction.GoogleSub != "npc:cabal" {
		return
	}
	pct := u.ConfigInt("cabal_collateral_pct", 2)
	if pct <= 0 {
		return
	}
	floor := u.factionFloor(faction)
	at := time.Unix(now, 0)
	worthy := func(p *Player) bool {
		return p != nil && !p.IsNPC() && !p.IsDead() && !u.IsDormant(p, at) && u.PlayerValue(p) >= floor
	}
	squadron := func(owner *Player) int {
		return min(u.PlayerValue(owner)*pct/100/max(u.ConfigInt("cost_of_fighter", 98), 1), *fleet)
	}

	// ships first, then planets, as move_cabal took them
	for _, obj := range u.GetObjectsInSector(sector, TYPE_PLAYER) {
		p, ok := obj.(*Player)
		if !ok || p == target || !p.EverMoved || !worthy(p) || u.nightStruck[p.Id] {
			continue
		}
		if *fleet <= 0 {
			return
		}
		if u.cabalFooledBy(p.GetQuantity(CLOAK)) {
			u.AddNews(p.Id, now, fmt.Sprintf("A Cabal fleet passed through sector %d without spotting you - your cloak held!", sector))
			continue
		}
		if s := squadron(p); s > 0 {
			u.cabalAttackShip(faction, p, s, fleet, now)
		}
	}
	for _, obj := range u.GetObjectsInSector(sector, TYPE_PLANET) {
		pl, ok := obj.(*Planet)
		if !ok {
			continue
		}
		owner := u.Players.GetById(pl.Owner)
		if !worthy(owner) {
			continue // faction planets, and newcomers' or dormant players'
		}
		if *fleet <= 0 {
			return
		}
		if s := squadron(owner); s > 0 {
			u.cabalAttackPlanet(faction, pl, owner, s, fleet, now)
		}
	}
}

// CabalCloakChance is the percent chance that cloaks cloaking devices hide a
// ship or planet from a passing Cabal fleet: 10% per device, capped at
// cabal_cloak_max_pct (75%; the Cabal are good at spotting things).
func (u *UniverseType) CabalCloakChance(cloaks int) int {
	return max(min(cloaks*10, u.ConfigInt("cabal_cloak_max_pct", 75)), 0)
}

// cabalFooledBy rolls cloaks against one look by the Cabal.
func (u *UniverseType) cabalFooledBy(cloaks int) bool {
	chance := u.CabalCloakChance(cloaks)
	return chance > 0 && rand.Intn(100) < chance
}

// cabalAttackShip is cabal_attack_player with a squadron: fight the ship's
// fighters; if they're gone, an Emergency Warp saves the ship, else it dies.
func (u *UniverseType) cabalAttackShip(faction, p *Player, squadron int, fleet *int, now int64) {
	if u.nightStruck != nil {
		u.nightStruck[p.Id] = true
	}
	sector := p.Sector
	*fleet -= squadron
	u.Report(now, "%d %s fighters attacked %s!", squadron, factionTroops(faction), p.GetName())
	aLoss, dLoss := attrition(squadron, p.GetQuantity(FIGHTERS))
	squadron -= aLoss
	p.AdjustQuantity(FIGHTERS, -dLoss)
	switch {
	case p.GetQuantity(FIGHTERS) > 0:
		u.AddNews(p.Id, now, fmt.Sprintf("A Cabal squadron passing through sector %d attacked you: you lost %d fighters (%d remain).", sector, dLoss, p.GetQuantity(FIGHTERS)))
	case u.tryEmWarp(p, now):
		u.AddNews(p.Id, now, fmt.Sprintf("A Cabal squadron passing through sector %d attacked you - your Emergency Warp saved you!", sector))
	default:
		u.AddNews(p.Id, now, fmt.Sprintf("You were destroyed by a Cabal squadron passing through sector %d!", sector))
		u.KillPlayer(p, now)
	}
	*fleet += squadron // survivors rejoin
	u.MarkDirty()
}

// cabalAttackPlanet is cabal_attack_planet with a squadron (MAINT2.PAS:143-
// 189): a cloak may trick it; otherwise it fights the planet's fighters, then
// its mines, and if any of the squadron is left the planet is the Cabal's,
// garrisoned with a fifth of the survivors.
func (u *UniverseType) cabalAttackPlanet(faction *Player, pl *Planet, owner *Player, squadron int, fleet *int, now int64) {
	if u.cabalFooledBy(pl.GetQuantity(CLOAK)) {
		u.AddNews(owner.Id, now, fmt.Sprintf("The Cabal were tricked by %s's cloak!", pl.Name))
		return
	}
	*fleet -= squadron
	u.Report(now, "The Cabal attacked planet %s", pl.Name)
	defenders := pl.GetQuantity(FIGHTERS)
	if defenders > 0 {
		aLoss, dLoss := attrition(squadron, defenders)
		squadron -= aLoss
		pl.AdjustQuantity(FIGHTERS, -dLoss)
	}
	minesBlown, minesLost := 0, 0
	if squadron > 0 && pl.GetQuantity(FIGHTERS) <= 0 {
		for pl.GetQuantity(MINES) > 0 && squadron > 0 {
			hit := min(rand.Intn(200)+300, squadron)
			squadron -= hit
			minesLost += hit
			minesBlown++
			pl.AdjustQuantity(MINES, -1)
		}
	}
	lost := defenders - pl.GetQuantity(FIGHTERS)
	if squadron > 0 && pl.GetQuantity(FIGHTERS) <= 0 {
		garrison := max(squadron/5, 1)
		squadron -= garrison
		pl.SetQuantity(FIGHTERS, garrison)
		pl.Owner = faction.Id
		u.Report(now, "The Cabal defeated %s's defenses and took planet %s.", owner.GetName(), pl.Name)
		u.AddNews(owner.Id, now, fmt.Sprintf("The Cabal defeated your defenses on %s in sector %d and took the planet!", pl.Name, pl.Sector))
	} else {
		msg := fmt.Sprintf("The Cabal attacked %s in sector %d: you lost %d fighters", pl.Name, pl.Sector, lost)
		if minesBlown > 0 {
			msg += fmt.Sprintf(" and %d mines", minesBlown)
		}
		u.AddNews(owner.Id, now, msg+", and the planet held.")
	}
	*fleet += max(squadron, 0) // survivors rejoin
	u.MarkDirty()
}
