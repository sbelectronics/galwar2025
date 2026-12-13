package galwar

import (
	"fmt"
	"log"
	"math/rand"
	"time"
)

// NPC faction AI. Every nightly maintenance the factions'
// dormant/active state is re-evaluated against how utilized the game is, then
// active factions take their turn. There is no calendar activation: an
// underplayed or newbie-only world keeps the factions asleep, so nobody gets
// obliterated on "day 4".
//
// The action layer is a deliberately simplified realization of the original's
// MAINT2 machinery: we have no starbases and model faction strikes as direct
// combat resolution (like AttackPlayer) rather than moving sector-fighter
// stacks. The dormancy policy and newbie protection - the point of the design
// - are implemented in full.

// Each faction gates in and fights from one dedicated stronghold, identified by
// name so it's never confused with planets the faction has inherited from dead
// players (forfeitAssets hands those to the NPC heirs).
const (
	cabalStrongholdName = "Cabal Stronghold"
	renegadeNestName    = "Renegade Nest"
)

// factionMetrics summarizes the state of the world for the dormancy decision.
func (u *UniverseType) factionMetrics(now time.Time) (activeCount, leaderValue int, quiet bool) {
	var mostRecentLogin int64
	for _, p := range u.Players.Players {
		if p.IsNPC() || p.IsDead() {
			continue
		}
		if p.LastSeen > mostRecentLogin {
			mostRecentLogin = p.LastSeen
		}
		if u.IsDormant(p, now) {
			continue
		}
		activeCount++
		if v := u.PlayerValue(p); v > leaderValue {
			leaderValue = v
		}
	}
	quietDays := int64(u.ConfigInt("faction_quiet_days", 3))
	quiet = mostRecentLogin == 0 || now.Unix()-mostRecentLogin > quietDays*86400
	return activeCount, leaderValue, quiet
}

// topActivePlayer returns the highest-value active (non-NPC, alive,
// non-dormant) player, or nil.
func (u *UniverseType) topActivePlayer(now time.Time) *Player {
	var top *Player
	best := -1
	for _, p := range u.Players.Players {
		if p.IsNPC() || p.IsDead() || u.IsDormant(p, now) {
			continue
		}
		if v := u.PlayerValue(p); v > best {
			best = v
			top = p
		}
	}
	return top
}

func (u *UniverseType) setFactionActive(key string, active bool) {
	if active {
		u.SetConfig(key, "1")
	} else {
		u.SetConfig(key, "0")
	}
}

// updateFactionStates applies the wake/sleep triggers with hysteresis. The
// Federation's active military follows: it wakes iff the Cabal or Renegades
// are active (there is disorder to fight). Its static duties - fed-space
// safety, dead-asset inheritance - are not gated here and always apply.
func (u *UniverseType) updateFactionStates(activeCount, leaderValue int, quiet bool) (cabal, ren bool) {
	cabal = u.ConfigInt("cabal_active", 0) == 1
	ren = u.ConfigInt("ren_active", 0) == 1

	// Cabal: a worthy leader AND a live game; hysteresis band. One active
	// player is enough (decision 2026-12-11; it once took 3, cabal_min_players,
	// now retired): the leader-value bar already needs an active player, and
	// a lone warlord on a quiet server is still worth the Cabal's attention.
	if cabal {
		if activeCount < 1 || leaderValue < u.ConfigInt("cabal_sleep_value", 268000) || quiet {
			cabal = false
			log.Printf("faction AI: the Cabal goes dormant")
		}
	} else {
		if activeCount >= 1 && leaderValue >= u.ConfigInt("cabal_wake_value", 536000) && !quiet {
			cabal = true
			log.Printf("faction AI: the Cabal AWAKENS (leader value %d)", leaderValue)
		}
	}

	// Renegades: population and a live game only (ambient chaos, no leader bar)
	if ren {
		if activeCount < u.ConfigInt("ren_min_players", 2) || quiet {
			ren = false
			log.Printf("faction AI: the Renegades go dormant")
		}
	} else {
		if activeCount >= u.ConfigInt("ren_min_players", 2) && !quiet {
			ren = true
			log.Printf("faction AI: the Renegades stir")
		}
	}

	u.setFactionActive("cabal_active", cabal)
	u.setFactionActive("ren_active", ren)
	return cabal, ren
}

// runFactionAI is the nightly faction pass, called from RunDailyMaintenance.
//
// The paper gets the original's sections, in its order - "Moving the Cabal",
// "Moving the Federation", "Moving the Renegades" (do_cabal, do_feds,
// do_renegades) - for each faction active tonight. A faction that went to
// sleep tonight gets its heading and the original's "All cabal are inactive"
// line; one that stays asleep isn't mentioned.
func (u *UniverseType) runFactionAI(now time.Time) {
	activeCount, leaderValue, quiet := u.factionMetrics(now)
	wasCabal := u.ConfigInt("cabal_active", 0) == 1
	wasRen := u.ConfigInt("ren_active", 0) == 1
	cabalActive, renActive := u.updateFactionStates(activeCount, leaderValue, quiet)
	unix := now.Unix()
	defer u.closeSection()
	asleep := func(heading, line string) {
		u.Headline(unix, heading)
		u.Report(unix, "%s", line)
		u.closeSection()
	}
	events := 0

	// Stronghold fighter ceilings. The Renegade nest keeps the flat base
	// ceiling (its target value is flat too); the Cabal's scales with the
	// leader. Both are enforced every night, awake or asleep: a stronghold is
	// an ordinary producing planet, and left alone its own output would pile
	// up past any ceiling - a sleeping faction would wake with a fleet that
	// has nothing to do with the world it wakes into.
	strongholdCap := u.ConfigInt("cabal_max_planet_fighters", 15000)
	cabalCap := u.cabalFighterCeiling(leaderValue)
	u.capStronghold("cabal", cabalStrongholdName, cabalCap)
	u.capStronghold("renegades", renegadeNestName, strongholdCap)

	// no player is struck more than once per maintenance cycle: the leader hunt,
	// the Cabal's mayhem, and the Renegades' mayhem all draw from a shared set, so
	// a top player can't burn several Emergency Warps in a single night.
	struck := map[PlayerId]bool{}
	u.nightStruck = struck // Cabal side fights (collateral.go) share it
	defer func() { u.nightStruck = nil }()
	// mayhem raids per active faction per night (was 2; softened for the mid-game)
	raids := u.ConfigInt("faction_raids_per_night", 1)

	if cabalActive {
		u.Headline(unix, "Moving the Cabal")
		cabal := u.EnsureNPC("cabal")
		targetVal := leaderValue * u.ConfigInt("cabal_scale_pct", 35) / 100
		fortress := u.gateFactionPlanet(cabal, targetVal, cabalStrongholdName, cabalCap)
		// hunt the leader with a random share of the stronghold, as the
		// original's do_cabal did (random(cabal_attack_top_player% of the
		// fleet), MAINT2.PAS:511): a real threat a prepared leader survives
		floor := u.factionFloor(cabal)
		if leader := u.topActivePlayer(now); fortress != nil && leader != nil && u.PlayerValue(leader) >= floor {
			if u.factionStrike(cabal, fortress, leader, u.cabalLeaderStrikeForce(fortress), unix) {
				events++
			}
			struck[leader.Id] = true // the direct strike is the leader's one hit
		}
		// plus a little mayhem against other worthy players
		events += u.factionMayhem(cabal, fortress, now, raids, struck)
		u.closeSection()
	} else if wasCabal {
		asleep("Moving the Cabal", "All cabal are inactive")
	}

	// Federation active military: erode the Cabal while it's loose. (It only
	// touches the Cabal stronghold, so running it before the Renegades - the
	// original's order - changes nothing else.)
	if cabalActive || renActive {
		u.Headline(unix, "Moving the Federation")
		u.fedCounterCabal(unix)
		u.closeSection()
	} else if wasCabal || wasRen {
		asleep("Moving the Federation", "All federation are inactive")
	}

	if renActive {
		u.Headline(unix, "Moving the Renegades")
		ren := u.EnsureNPC("renegades")
		fortress := u.gateFactionPlanet(ren, u.ConfigInt("ren_target_value", 134000), renegadeNestName, strongholdCap)
		events += u.factionMayhem(ren, fortress, now, raids, struck)
		u.closeSection()
	} else if wasRen {
		asleep("Moving the Renegades", "All renegades are inactive")
	}

	if cabalActive || renActive {
		log.Printf("faction AI: cabal=%v renegades=%v, %d strikes resolved", cabalActive, renActive, events)
	}
}

// gateFactionPlanet is the GatePlanet equivalent (MAINT2.PAS:21-93): it tops
// the faction's named stronghold (creating one if needed) up toward
// targetValue worth of fighters, but never past maxFighters.
//
// Deviation, deliberate: the original measured the faction's whole value -
// stockpiles and every planet it owned - against the target. Here only the
// stronghold's fighters count. A stronghold is never harvested, so its
// stockpiles (and planets inherited from the dead, forfeitAssets) pile up
// value that fights no one; counting them made the gate stop firing within a
// few weeks and left the faction's real strength unrelated to the world.
func (u *UniverseType) gateFactionPlanet(faction *Player, targetValue int, name string, maxFighters int) *Planet {
	fortress := u.factionStronghold(faction, name)
	target := min(targetValue/max(u.ConfigInt("cost_of_fighter", 98), 1), maxFighters)
	existing := 0
	if fortress != nil {
		existing = fortress.GetQuantity(FIGHTERS)
	}
	want := target - existing
	if want < 1 {
		return fortress
	}
	if fortress == nil {
		sec := u.freeSectorForPlanet()
		if sec == 0 {
			return nil
		}
		fortress = u.NewPlanet(faction.Id, sec, name)
		for _, n := range []string{ORE, ORGANICS, EQUIPMENT} {
			if c := fortress.GetCommodity(n); c != nil {
				c.Prod = 1000
			}
		}
		// the original's words for a gated planet, grammar and all (MAINT2.PAS:52)
		u.Report(Now().Unix(), "%s gate in a planet from dimension Y!", faction.GetName())
	}
	fortress.AdjustQuantity(FIGHTERS, want)
	u.MarkDirty()
	return fortress
}

// cabalFighterCeiling is the most fighters the Cabal stronghold may hold:
// cabal_scale_pct (35%) of the leader's value, in fighters - the same scale the
// original's GatePlanet pumped the Cabal to, with no fixed ceiling - bounded
// by cabal_fighter_limit as a safety stop (<= 0 means no stop).
func (u *UniverseType) cabalFighterCeiling(leaderValue int) int {
	c := leaderValue * u.ConfigInt("cabal_scale_pct", 35) / 100 / max(u.ConfigInt("cost_of_fighter", 98), 1)
	if limit := u.ConfigInt("cabal_fighter_limit", 5000000); limit > 0 {
		c = min(c, limit)
	}
	return max(c, 0)
}

// capStronghold trims a faction stronghold's fighters to its ceiling. Run
// every night whatever the faction's state, after planets grow.
func (u *UniverseType) capStronghold(kind, name string, ceiling int) {
	faction := u.Players.GetBySub("npc:" + kind)
	if faction == nil {
		return
	}
	fortress := u.factionStronghold(faction, name)
	if fortress == nil {
		return
	}
	if f := fortress.GetQuantity(FIGHTERS); f > ceiling {
		fortress.SetQuantity(FIGHTERS, ceiling)
		u.MarkDirty()
	}
}

// cabalLeaderStrikeForce is the fleet the Cabal sends at the leader: a random
// 0..cabal_attack_top_player_pct (15%) of the stronghold, as in do_cabal's
// random(round(cabal_attack_top_player/100 * fleet)) (MAINT2.PAS:511).
func (u *UniverseType) cabalLeaderStrikeForce(fortress *Planet) int {
	most := fortress.GetQuantity(FIGHTERS) * u.ConfigInt("cabal_attack_top_player_pct", 15) / 100
	if most < 1 {
		return 0
	}
	return rand.Intn(most + 1)
}

// factionStronghold returns the faction's dedicated stronghold - the planet it
// owns under the given name - or nil. Matching by name (not just ownership)
// skips planets the faction inherited from dead players, so gating and the Fed
// counter-strike always act on the real HQ.
func (u *UniverseType) factionStronghold(faction *Player, name string) *Planet {
	for _, p := range u.Planets.Planets {
		if p.Owner == faction.Id && p.Name == name {
			return p
		}
	}
	return nil
}

// StartingValue is the net worth of a fresh starter ship: its credits,
// fighters and holds at Sol's prices (PlayerValue of a new kit; 67,100 at the
// default settings).
func (u *UniverseType) StartingValue() int {
	return u.ConfigInt("starting_credits", 35000) +
		u.ConfigInt("starting_fighters", 200)*u.ConfigInt("cost_of_fighter", 98) +
		u.ConfigInt("starting_holds", 25)*u.ConfigInt("cost_of_hold", 500)
}

// factionFloor is the least net worth a player must have before a faction
// will touch them or their planets: faction_target_floor for everyone, and
// for the Cabal at least cabal_min_value_x (4) times the starting value -
// 268,400 by default - so a newcomer is never caught up in its strikes, as
// target or as bystander.
func (u *UniverseType) factionFloor(faction *Player) int {
	floor := u.ConfigInt("faction_target_floor", 200000)
	if faction != nil && faction.GoogleSub == "npc:cabal" {
		floor = max(floor, u.ConfigInt("cabal_min_value_x", 4)*u.StartingValue())
	}
	return floor
}

// solSector is Sol, the Federation's HQ: the one sector raids never choose a
// target in, and that faction routes pass through only when it's the
// destination.
const solSector = 1

// freeSectorForPlanet finds a non-Federation sector with no planet: a handful of
// random picks first (to spread strongholds around), then a deterministic scan
// so a dense-but-not-full universe never fails spuriously. 0 if none is free.
func (u *UniverseType) freeSectorForPlanet() int {
	numsec := len(u.Sectors) - 1
	if numsec <= 10 {
		return 0
	}
	for tries := 0; tries < 50; tries++ {
		s := 11 + rand.Intn(numsec-10)
		if len(u.GetObjectsInSector(s, TYPE_PLANET)) == 0 {
			return s
		}
	}
	for s := 11; s <= numsec; s++ {
		if len(u.GetObjectsInSector(s, TYPE_PLANET)) == 0 {
			return s
		}
	}
	return 0
}

// factionStrike launches ships from a stronghold at a target player. The fleet
// takes the shortest warp path to the target and fights through the placed
// defenses on the way - hostile sector defense forces and minefields (M21) -
// so leaving fighters and mines in a sector genuinely blunts a faction strike.
// The target's own home garrison/mines are the last hop, so fortifying your
// sector is a real defense. Survivors then resolve combat against the target;
// a fleet wiped en route never reaches them. Survivors return to the
// stronghold. Emergency Warp still saves the target. Returns whether the
// target was killed.
//
// The Cabal also fights what it meets on the way and in the target's own
// sector - other players' ships and planets - with a squadron sized to each
// owner's net worth (cabalSideFights, collateral.go). The Renegades don't:
// their fleets strike only their chosen target.
func (u *UniverseType) factionStrike(faction *Player, source *Planet, target *Player, ships int, now int64) bool {
	if source == nil || target == nil {
		return false
	}
	// Federation space is no refuge, as in the original: its Cabal struck the
	// top player wherever they were, Sol included (do_cabal, MAINT2.PAS:530).
	// Only the off-map sector 0 (the dead) is out of reach. Who may be chosen
	// as a target is the callers' rule: raids spare Sol (factionMayhem).
	if target.Sector < 1 {
		return false
	}
	if avail := source.GetQuantity(FIGHTERS); ships > avail {
		ships = avail
	}
	if ships < 1 {
		return false
	}
	// Routes go around Sol unless Sol is the destination, as move_cabal's did
	// (excludes[1], MAINT2.PAS:313-316) - including its fallback to the
	// direct route when Sol is the only way through.
	route := u.ShortestPathAvoiding(source.Sector, target.Sector, []int{solSector})
	if route == nil {
		route = u.ShortestPathTo(source.Sector, target.Sector)
	}
	if route == nil {
		return false // no warp path: the fleet can't reach them
	}
	source.AdjustQuantity(FIGHTERS, -ships)
	fleet := ships
	// a ship is struck at most once: across the night inside runFactionAI,
	// and at least across this strike otherwise - an Emergency Warp can fling
	// a ship onto the fleet's remaining route
	if u.nightStruck == nil {
		u.nightStruck = map[PlayerId]bool{}
		defer func() { u.nightStruck = nil }()
	}

	// transit: fight through placed garrisons and minefields on the route
	// (including the target's home sector, the last hop); the Cabal also
	// takes on the ships and planets it passes, and those in the target's own
	// sector. At the destination those squadrons go out before the main body
	// engages: otherwise a target stronger than the fleet would always shield
	// everyone parked beside it
	for _, sec := range route[1:] {
		u.battleSector(faction, sec, &fleet, now, false)
		if fleet > 0 {
			u.cabalSideFights(faction, sec, target, &fleet, now)
		}
		if fleet <= 0 {
			break // the approach's defenses destroyed the fleet; target untouched
		}
	}

	killed := false
	sector := target.Sector
	if fleet > 0 {
		u.Report(now, "%d %s fighters attacked %s!", fleet, factionTroops(faction), target.GetName())
		aLoss, dLoss := attrition(fleet, target.GetQuantity(FIGHTERS))
		fleet -= aLoss
		target.AdjustQuantity(FIGHTERS, -dLoss)
		if target.GetQuantity(FIGHTERS) <= 0 {
			if u.tryEmWarp(target, now) {
				u.AddNews(target.Id, now, fmt.Sprintf("%s's fleet attacked you in sector %d - your Emergency Warp saved you!", faction.GetName(), sector))
			} else {
				u.AddNews(target.Id, now, fmt.Sprintf("You were destroyed by %s's fleet in sector %d!", faction.GetName(), sector))
				u.KillPlayer(target, now)
				killed = true
			}
		} else {
			u.AddNews(target.Id, now, fmt.Sprintf("%s's fleet raided you in sector %d: you lost %d fighters (%d remain).", faction.GetName(), sector, dLoss, target.GetQuantity(FIGHTERS)))
		}
	}
	source.AdjustQuantity(FIGHTERS, fleet) // survivors return
	u.MarkDirty()
	return killed
}

// factionMayhem strikes up to count random worthy (above-floor, non-dormant)
// players with a force sized by raidForce - a fraction of each target's own
// fighters, a costly raid rather than a fight to the death. Players below the
// faction's floor (factionFloor: newbies and freshly reconstructed players)
// are never chosen, nor is anyone already in struck (hit
// earlier this cycle); each target it does hit is added to struck. struck may be
// nil. Returns strikes resolved.
func (u *UniverseType) factionMayhem(faction *Player, fortress *Planet, now time.Time, count int, struck map[PlayerId]bool) int {
	if fortress == nil {
		return 0
	}
	floor := u.factionFloor(faction)
	var targets []*Player
	for _, p := range u.Players.Players {
		if p.IsNPC() || p.IsDead() || u.IsDormant(p, now) {
			continue
		}
		// raids spare Sol, as the original's mayhem groups routed around it;
		// the rest of Federation space is fair game (sector 0 is the dead)
		if p.Sector <= solSector || u.PlayerValue(p) < floor {
			continue
		}
		if struck[p.Id] {
			continue // already hit this cycle; don't pile on
		}
		targets = append(targets, p)
	}
	hit := 0
	for i := 0; i < count && len(targets) > 0; i++ {
		if fortress.GetQuantity(FIGHTERS) < 1 {
			break
		}
		// pick a target and drop it from the pool so one pass hits distinct
		// players rather than focus-firing the same one
		idx := rand.Intn(len(targets))
		t := targets[idx]
		targets[idx] = targets[len(targets)-1]
		targets = targets[:len(targets)-1]
		u.factionStrike(faction, fortress, t, u.raidForce(t), now.Unix())
		if struck != nil {
			struck[t.Id] = true
		}
		hit++
	}
	return hit
}

// raidForce sizes a mayhem raid: a random faction_raid_min_pct..max_pct
// (25-50%) of the target's own fighters, at least 100. Under the 50/50
// attrition race a fleet that much smaller than the defender's almost never
// wipes it out, so a raid costs a defended player a slice of their escort
// rather than their ship - a tax on the mid-game, not a cull. A player above
// the targeting floor with next to no fighters is still easy prey.
func (u *UniverseType) raidForce(target *Player) int {
	lo := u.ConfigInt("faction_raid_min_pct", 25)
	hi := max(u.ConfigInt("faction_raid_max_pct", 50), lo)
	pct := lo + rand.Intn(hi-lo+1)
	return max(target.GetQuantity(FIGHTERS)*pct/100, 100)
}

// fedCounterCabal is the Federation's war on the Cabal: each active night it
// erodes the Cabal stronghold, keeping it from snowballing.
func (u *UniverseType) fedCounterCabal(now int64) {
	cabal := u.EnsureNPC("cabal")
	fortress := u.factionStronghold(cabal, cabalStrongholdName)
	if fortress == nil {
		return
	}
	if cf := fortress.GetQuantity(FIGHTERS); cf > 0 {
		// fed_attack_planet's line (MAINT2.PAS:571); the Feds shave ~25% nightly
		u.Report(now, "The Federation attacked planet %s", fortress.Name)
		fortress.AdjustQuantity(FIGHTERS, -cf/4)
		u.MarkDirty()
	}
}
