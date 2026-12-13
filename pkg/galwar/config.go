package galwar

import (
	"strconv"
)

// Config is the sysop-tunable settings table (the descendant of the
// original's ginfo record / GALWAR.CTL). Values live in the universe and are
// persisted in the config table, where they can be inspected and edited with
// any sqlite3 client. Readers always supply a default, so a missing key is
// never an error.

func (u *UniverseType) ConfigString(key string, def string) string {
	if u.Config == nil {
		return def
	}
	if v, ok := u.Config[key]; ok {
		return v
	}
	return def
}

func (u *UniverseType) ConfigInt(key string, def int) int {
	if u.Config == nil {
		return def
	}
	v, ok := u.Config[key]
	if !ok {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

func (u *UniverseType) SetConfig(key string, value string) {
	if u.Config == nil {
		u.Config = map[string]string{}
	}
	u.Config[key] = value
	u.MarkDirty()
}

// SeedDefaultConfig writes the default settings into a fresh universe so the
// tunable keys are discoverable in the database.
func (u *UniverseType) SeedDefaultConfig() {
	defaults := map[string]string{
		"numsec":                "2000",
		"starting_credits":      "35000",
		"starting_holds":        "25",
		"starting_fighters":     "200",
		"turns_per_day":         "250",
		"turn_buy_limit":        "100", // turns one trader may buy at Sol per day; 0 = no limit
		"plasma_per_day":        "10",  // plasma devices one trader may use per day; 0 = no limit
		"newspaper_lines":       "75",  // lines the newspaper keeps at each nightly trim (trim_log); 0 = keep all
		"planet_max_mines":      "1000",
		"planet_max_cloaks":     "30", // each planetary cloak hides the planet 10% of the time, to 95%
		"planet_max_prod":       "20000",
		"cost_of_repair":        "250",
		"max_holds":             "16384",
		"fed_tax_min_pct":       "55",  // Federation sale floor for the poorest (price_fix)
		"fed_tax_max_pct":       "200", // Federation tax ceiling for the richest
		"genesis_price_scale":   "5",   // k-th planet held costs base*(1+k/scale)^2; 0 = flat
		"cost_of_fighter":       "98",
		"cost_of_hold":          "500",
		"cost_of_mine":          "15000",
		"cost_of_genesis":       "10000",
		"cost_of_plasma":        "56000",
		"cost_of_pulsar":        "215000",
		"cost_of_escape":        "27000",
		"cost_of_cloak":         "18000",
		"cost_of_anticloak":     "22000",
		"cost_of_pulsartube":    "350000",
		"cost_of_fusioncell":    "45000",
		"cost_of_scanner":       "40000",
		"cost_of_minedeflector": "6000",
		"max_warps":             "8",
		"dormant_days":          "5",
		"expire_days":           "30",
		"admins":                "",
		// Federation patrol: fighters the Federation re-stations nightly in the
		// fed core (sectors 1-10). Sol (sector 1, the HQ) holds the heaviest
		// garrison. Combat there is allowed, but the patrol retaliates against
		// aggressors - so the core is dangerous to attack in, not a safe bunker.
		"fed_garrison_hq":   "5000",
		"fed_garrison_core": "2000",
		// The Interstel bank: interest percent per nightly maintenance, and the
		// balance ceiling that earns it (credits above the cap earn nothing -
		// the anti-money-printer, see bank.go).
		"bank_interest_pct": "1",
		"bank_interest_cap": "1000000",
		// schema marker: this world postdates the never-moved visibility rule,
		// so upgrade() must not grandfather its players (see universe.go)
		"schema_ever_moved": "1",
		// Live tuning for the language filter (gostrict). Comma-separated words:
		// profanity_extra bans additional words; safelist_extra re-allows names
		// the dictionaries wrongly flag. Applied at startup, so a sysop can fix a
		// bad rejection with a sqlite3 edit and a restart, no rebuild.
		"profanity_extra": "",
		"safelist_extra":  "",
		// NPC faction AI. Factions are dormant until the world
		// is populated and someone worth challenging emerges; they sleep again
		// if activity falls off. No calendar activation.
		"cabal_wake_value":            "536000",  // ~8x starting kit
		"cabal_sleep_value":           "268000",  // ~4x kit (hysteresis low end)
		"cabal_scale_pct":             "35",      // Cabal target strength, % of leader value
		"cabal_max_planet_fighters":   "15000",   // Renegade nest fighter ceiling (the Cabal's scales with the leader)
		"cabal_fighter_limit":         "5000000", // safety stop on the Cabal's leader-scaled ceiling; 0 = none
		"cabal_attack_top_player_pct": "15",      // leader strike: random 0..this % of the stronghold (do_cabal)
		"ren_min_players":             "2",
		"ren_target_value":            "134000", // ~2x starting kit; a gentle low bar
		"faction_raids_per_night":     "1",      // mayhem raids per active faction per night
		"faction_raid_min_pct":        "25",     // raid fleet: random min..max % of the target's fighters
		"faction_raid_max_pct":        "50",
		"faction_quiet_days":          "3",      // no logins this long -> all factions sleep
		"faction_target_floor":        "200000", // ~3x kit; no faction targets a player below this
		"cabal_min_value_x":           "4",      // the Cabal leaves alone anyone worth under this many starter ships (and their planets)
		"cabal_collateral_pct":        "2",      // Cabal side fights: squadron = this % of the owner's net worth, in fighters; 0 = off
		"cabal_cloak_max_pct":         "75",     // most a ship's or planet's cloaks hide it from a passing Cabal fleet (10% per device)
		"cabal_active":                "0",      // faction state (persisted)
		"ren_active":                  "0",
	}
	if u.Config == nil {
		u.Config = map[string]string{}
	}
	for k, v := range defaults {
		if _, ok := u.Config[k]; !ok {
			u.Config[k] = v
		}
	}
}
