package botsim

import (
	"fmt"

	"github.com/sbelectronics/galwar/pkg/galwar"
	"github.com/sbelectronics/galwar/pkg/moderation"
)

// sweepInvariants asserts global truths over the whole universe after each
// day's maintenance, with no bot active. An action that quietly corrupts state
// is caught here within a day, even if nothing complained at the time.
func (s *sim) sweepInvariants(day int) {
	var problems []string
	report := func(f string, a ...any) { problems = append(problems, fmt.Sprintf(f, a...)) }

	s.u.Do(func() {
		maxSec := len(s.u.Sectors) - 1
		known := map[galwar.PlayerId]bool{}
		for _, p := range s.u.Players.Players {
			known[p.Id] = true
		}

		allGoods := append(append([]string{}, tradeGoods...),
			galwar.HOLDS, galwar.FIGHTERS, galwar.MINES)
		for _, p := range s.u.Players.Players {
			if p.GetMoney() < 0 {
				report("player %s has negative money %d", p.GetName(), p.GetMoney())
			}
			if p.BankBalance < 0 {
				report("player %s has negative bank balance %d", p.GetName(), p.BankBalance)
			}
			for _, g := range allGoods {
				if q := p.GetQuantity(g); q < 0 {
					report("player %s has negative %s (%d)", p.GetName(), g, q)
				}
			}
			if p.GetFreeHolds() < 0 {
				report("player %s cargo exceeds holds (free=%d)", p.GetName(), p.GetFreeHolds())
			}
			// dead ships and NPC records legitimately park in sector 0
			if p.Sector < 0 || p.Sector > maxSec {
				report("player %s in invalid sector %d", p.GetName(), p.Sector)
			}
		}
		// the sweep runs after maintenance, which trims planets to their
		// mine and cloak limits, so any excess here is a leak
		maxMines := s.u.ConfigInt("planet_max_mines", 1000)
		maxCloaks := s.u.ConfigInt("planet_max_cloaks", 30)
		planetAt := map[int]string{}
		for _, pl := range s.u.Planets.Planets {
			if !known[pl.Owner] {
				report("planet %s owned by unknown player %q", pl.GetName(), pl.Owner)
			}
			if pl.Sector < 1 || pl.Sector > maxSec {
				report("planet %s in invalid sector %d", pl.GetName(), pl.Sector)
			}
			if other, dup := planetAt[pl.Sector]; dup {
				report("planets %s and %s share sector %d", other, pl.GetName(), pl.Sector)
			}
			planetAt[pl.Sector] = pl.GetName()
			rows := map[string]bool{}
			for _, cm := range pl.Inventory {
				if cm.Quantity < 0 || cm.Prod < 0 {
					report("planet %s has negative %s (%d, prod %d)", pl.GetName(), cm.Name, cm.Quantity, cm.Prod)
				}
				if rows[cm.Name] {
					report("planet %s has two %s rows", pl.GetName(), cm.Name)
				}
				rows[cm.Name] = true
			}
			if m := pl.GetQuantity(galwar.MINES); m > maxMines {
				report("planet %s holds %d mines (limit %d)", pl.GetName(), m, maxMines)
			}
			if c := pl.GetQuantity(galwar.CLOAK); c > maxCloaks {
				report("planet %s holds %d cloaks (limit %d)", pl.GetName(), c, maxCloaks)
			}
			if c := pl.CloakChance(); c < 0 || c > 95 {
				report("planet %s has cloak chance %d%%", pl.GetName(), c)
			}
			if moderation.CheckPlanetName(pl.GetName()) != nil {
				report("planet in sector %d has an invalid name %q", pl.Sector, pl.GetName())
			}
		}
		for _, bg := range s.u.Battlegroups.Battlegroups {
			if !known[bg.Owner] {
				report("battlegroup in sector %d owned by unknown player %q", bg.Sector, bg.Owner)
			}
			if bg.Sector < 1 || bg.Sector > maxSec {
				report("battlegroup owned by %q in invalid sector %d", bg.Owner, bg.Sector)
			}
			if bg.GetQuantity(galwar.FIGHTERS) < 0 || bg.GetQuantity(galwar.MINES) < 0 {
				report("battlegroup in sector %d has negative contents", bg.Sector)
			}
		}
		for _, port := range s.u.Ports.Ports {
			for _, cm := range port.Inventory {
				if cm.Quantity < 0 {
					report("port %s has negative %s stock (%d)", port.GetName(), cm.Name, cm.Quantity)
				}
			}
		}
	})

	for _, pr := range problems {
		s.finding(Event{Day: day, T: s.clock().Unix(), Ev: "invariant",
			Extra: map[string]any{"detail": pr}})
	}
}
