package galwar

import "fmt"

// Federation space (sectors 1-10) protection. The original 1986 game did not
// forbid combat here; instead the Federation stationed fighter garrisons in the
// core sectors every night (MAINT2.PAS move_feds) and let those fighters deter
// aggression. This restores that model: combat in fed space is allowed, but the
// Federation patrol retaliates against anyone who starts a fight there, and it
// re-deploys its garrisons every maintenance. A hard no-combat rule just taught
// everyone to idle in sector 1 where they could never be touched; a garrison
// makes the core dangerous to attack in without making it a perfect bunker.

// FederationPlayer returns the Federation NPC record, or nil if it doesn't
// exist yet.
func (u *UniverseType) FederationPlayer() *Player {
	return u.Players.GetBySub("npc:federation")
}

// IsFederationOwned reports whether an id belongs to the Federation. Used to
// treat Federation garrisons as protective (not hostile) to passing ships.
func (u *UniverseType) IsFederationOwned(owner PlayerId) bool {
	fed := u.FederationPlayer()
	return fed != nil && owner == fed.Id
}

// federationGarrison returns the Federation's defense force in a sector, or nil.
func (u *UniverseType) federationGarrison(sector int) *Battlegroup {
	fed := u.FederationPlayer()
	if fed == nil {
		return nil
	}
	for _, bg := range u.Battlegroups.Battlegroups {
		if bg.Sector == sector && bg.Owner == fed.Id {
			return bg
		}
	}
	return nil
}

// deployFederationGarrisons tops up the Federation's patrol fighters in the fed
// core (sectors 1-10) to their target strength, replacing whatever a night of
// combat wore down. Sector 1 (Sol, the Federation HQ) holds the heaviest
// garrison. Run each nightly maintenance pass so the core is always patrolled
// (generation deliberately leaves the map pristine - see init.go). Only the
// Federation may hold forces in 1-10 (players are
// barred by AdjustBattlegroup), so there is never a rival battlegroup to clash
// with here.
func (u *UniverseType) deployFederationGarrisons() {
	fed := u.EnsureNPC("federation")
	hq := u.ConfigInt("fed_garrison_hq", 5000)
	core := u.ConfigInt("fed_garrison_core", 2000)
	maxSec := len(u.Sectors) - 1
	for s := 1; s <= 10 && s <= maxSec; s++ {
		target := core
		if s == 1 {
			target = hq
		}
		bg, err := u.GetBattlegroup(fed, s, true)
		if err != nil || bg == nil {
			continue // a rival force is here (shouldn't happen in 1-10); skip
		}
		if bg.GetQuantity(FIGHTERS) < target {
			bg.SetQuantity(FIGHTERS, target)
		}
	}
	u.MarkDirty()
}

// federationRetaliation is the Federation patrol's response to an assault in its
// space: after a player attacks in a garrisoned sector, the garrison's fighters
// engage the aggressor. The attacker can win the duel and still be mauled - or
// destroyed - by the patrol, which is the whole deterrent. The garrison takes
// losses too and is rebuilt at the next maintenance. Appends its narration to
// report and may kill the attacker.
func (u *UniverseType) federationRetaliation(attacker *Player, sector int, now int64, report []string) []string {
	if attacker.IsDead() {
		return report
	}
	garrison := u.federationGarrison(sector)
	if garrison == nil {
		return report
	}
	gf := garrison.GetQuantity(FIGHTERS)
	if gf <= 0 {
		return report
	}
	aLoss, dLoss := attrition(attacker.GetQuantity(FIGHTERS), gf)
	attacker.AdjustQuantity(FIGHTERS, -aLoss)
	garrison.AdjustQuantity(FIGHTERS, -dLoss)
	report = append(report, fmt.Sprintf("A Federation patrol retaliates for the assault! You lose %d fighters (%d remain); %d Federation fighters destroyed.",
		aLoss, attacker.GetQuantity(FIGHTERS), dLoss))

	if attacker.GetQuantity(FIGHTERS) <= 0 {
		if u.tryEmWarp(attacker, now) {
			report = append(report, "Your Emergency Warp fires - you flee Federation space before the patrol finishes you!")
		} else {
			report = append(report, "The Federation patrol destroys your ship! The Traders Guild will reconstruct you tomorrow.")
			u.KillPlayer(attacker, now)
		}
	}
	if !garrison.HasInventory() {
		u.Battlegroups.RemoveBattlegroup(garrison)
	}
	return report
}
