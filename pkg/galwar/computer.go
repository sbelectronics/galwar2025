package galwar

import (
	"slices"
	"strings"
	"time"
)

// The ship's computer (the C command) - read-only reports that make the big
// 2,000-sector world navigable and let a player manage assets without flying
// to each one. Descendants of the original's computer_menu (COMPUTER.PAS),
// pared to the functions that carry their weight. Everything here is a pure
// query over universe state; the UI (consoleui) formats it.

// Force is one owned asset in the "find your forces" report.
type Force struct {
	Kind     string // "Planet" or "Defense Force"
	Name     string
	Sector   int
	Fighters int
	Mines    int
}

// PlayerForces lists every planet and sector defense force the player owns,
// so they can find the fighters and mines they scattered across the galaxy.
func (u *UniverseType) PlayerForces(p *Player) []Force {
	var out []Force
	for _, pl := range u.Planets.Planets {
		if pl.Owner == p.Id {
			out = append(out, Force{
				Kind:     "Planet",
				Name:     pl.Name,
				Sector:   pl.Sector,
				Fighters: pl.GetQuantity(FIGHTERS),
				Mines:    pl.GetQuantity(MINES),
			})
		}
	}
	for _, bg := range u.Battlegroups.Battlegroups {
		if bg.Owner == p.Id {
			out = append(out, Force{
				Kind:     "Defense Force",
				Sector:   bg.Sector,
				Fighters: bg.GetQuantity(FIGHTERS),
				Mines:    bg.GetQuantity(MINES),
			})
		}
	}
	return out
}

// OwnedPlanets returns the player's planets, for the planetary-status report.
func (u *UniverseType) OwnedPlanets(p *Player) []*Planet {
	var out []*Planet
	for _, pl := range u.Planets.Planets {
		if pl.Owner == p.Id {
			out = append(out, pl)
		}
	}
	return out
}

// NearestPort finds the closest sector holding a port that satisfies want (a
// nil predicate matches any port), by shortest warp distance from `from`.
// Breadth-first, so the first hit is the nearest. found is false when no
// matching port is reachable.
func (u *UniverseType) NearestPort(from int, want func(*Port) bool) (sector, distance int, name string, found bool) {
	return u.NearestPortAvoiding(from, want, nil)
}

// NearestPortAvoiding is NearestPort that never enters the avoid sectors - the
// original's sector excludes, which its port finder skipped outright
// (DisplayProximityPorts, COMPUTER.PAS:1011): a port in an excluded sector is
// not found, and nothing is reached through one. The sector you are in is
// always searched.
func (u *UniverseType) NearestPortAvoiding(from int, want func(*Port) bool, avoid []int) (sector, distance int, name string, found bool) {
	if from < 1 || from >= len(u.Sectors) {
		return 0, 0, "", false
	}
	portHere := func(sec int) (*Port, bool) {
		for _, p := range u.Ports.Ports {
			if p.Sector == sec && (want == nil || want(p)) {
				return p, true
			}
		}
		return nil, false
	}

	visited := make([]bool, len(u.Sectors))
	type node struct{ sec, dist int }
	queue := []node{{from, 0}}
	visited[from] = true
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if p, ok := portHere(cur.sec); ok {
			return cur.sec, cur.dist, p.Name, true
		}
		for _, w := range u.Sectors[cur.sec].Warps {
			if w >= 1 && w < len(u.Sectors) && !visited[w] && !slices.Contains(avoid, w) {
				visited[w] = true
				queue = append(queue, node{w, cur.dist + 1})
			}
		}
	}
	return 0, 0, "", false
}

// PortBuys / PortSells are predicates for NearestPort: a port that will buy
// (respectively sell) the named commodity from the player right now.
func PortBuys(name string) func(*Port) bool {
	return func(p *Port) bool {
		c := p.GetCommodity(name)
		return c != nil && !c.Sell && c.Quantity > 0
	}
}

func PortSells(name string) func(*Port) bool {
	return func(p *Port) bool {
		c := p.GetCommodity(name)
		return c != nil && c.Sell && c.Quantity > 0
	}
}

// UniverseStats is the "universe specifics" report - the state-of-the-galaxy
// summary, whose active-trader count doubles as a "the server is alive" signal
// in a game with no player-to-player chat.
type UniverseStats struct {
	Sectors       int
	Ports         int
	Planets       int
	ActiveTraders int // non-NPC, alive, not dormant
	TurnsPerDay   int
}

func (u *UniverseType) Stats(now time.Time) UniverseStats {
	s := UniverseStats{
		Sectors:     len(u.Sectors) - 1, // sector 0 is off-map parking
		Ports:       len(u.Ports.Ports),
		Planets:     len(u.Planets.Planets),
		TurnsPerDay: u.ConfigInt("turns_per_day", 250),
	}
	for _, p := range u.Players.Players {
		if p.IsNPC() || p.IsDead() || u.IsDormant(p, now) {
			continue
		}
		s.ActiveTraders++
	}
	return s
}

// RecentNews returns up to max of the player's most recent news items, oldest
// first, so the "what happened" report can re-show an overnight battle report
// the player already dismissed. Unlike TakeNews it changes nothing.
func (u *UniverseType) RecentNews(id PlayerId, max int) []string {
	var all []string
	for _, n := range u.News {
		if n.Player == id {
			all = append(all, n.Msg)
		}
	}
	if len(all) > max {
		all = all[len(all)-max:]
	}
	return all
}

// SectorReport is what the Computer's [I] learned about a remote sector.
type SectorReport struct {
	Available bool     // false: "No information available."
	Planets   []string // names of the planets seen there
	Port      string   // the trading port's name, "" if none
	PortSells string   // what it sells, e.g. "Selling: Ore"
}

// SectorInfo is the Computer's [I] (sector_info, COMPUTER.PAS:683-738): for one
// turn, name the planet and trading port in any sector, from anywhere. As in
// the original the turn is spent before the computer finds out whether there
// is anything to report, and a sector held by someone else's fighters reports
// nothing. Service ports (Sol, the bank, the device shop) are not listed, as
// the original's special ports were not.
//
// Deviation, deliberate: the original named a cloaked planet outright; here
// the planet's cloak is rolled as on any other look (Planet.hiddenFrom), so
// the report can't be used to see through cloaks from across the galaxy.
func (u *UniverseType) SectorInfo(p *Player, sector int) (SectorReport, error) {
	var r SectorReport
	if p.IsDead() {
		return r, NewGameError(ErrDead, "Your ship has been destroyed.")
	}
	if sector < 1 || sector >= len(u.Sectors) {
		return r, NewGameError(ErrNotFound, "Invalid sector number !")
	}
	if err := u.spendTurn(p); err != nil {
		return r, err
	}
	u.MarkDirty()

	for _, bg := range u.Battlegroups.Battlegroups {
		if bg.Sector == sector && bg.Owner != p.Id && bg.GetQuantity(FIGHTERS) > 0 {
			return r, nil
		}
	}
	for _, pl := range u.Planets.Planets {
		if pl.Sector == sector && !pl.hiddenFrom(p) {
			r.Planets = append(r.Planets, pl.Name)
		}
	}
	if port := u.tradingPortAt(sector); port != nil {
		r.Port, r.PortSells = port.Name, port.GetNameExtra()
	}
	r.Available = len(r.Planets) > 0 || r.Port != ""
	return r, nil
}

// tradingPortAt returns the trading port in a sector, or nil.
func (u *UniverseType) tradingPortAt(sector int) *Port {
	for _, port := range u.Ports.Ports {
		if port.Sector == sector && !port.IsService() {
			return port
		}
	}
	return nil
}

// PortRef names a trading port and where it is.
type PortRef struct {
	Name   string
	Sector int
}

// TradingPortsNamed lists the trading ports whose name contains s, ignoring
// case, in port order - the search behind the original's getportnum
// (TWLIB1.PAS:1539-1572). An empty s matches nothing.
func (u *UniverseType) TradingPortsNamed(s string) []PortRef {
	s = strings.ToUpper(strings.TrimSpace(s))
	if s == "" {
		return nil
	}
	var out []PortRef
	for _, port := range u.Ports.Ports {
		if !port.IsService() && strings.Contains(strings.ToUpper(port.Name), s) {
			out = append(out, PortRef{Name: port.Name, Sector: port.Sector})
		}
	}
	return out
}

// PortReportRow is one good in the Computer's [D] report.
type PortReportRow struct {
	Name    string
	Sell    bool // the port sells it; otherwise it buys
	Units   int  // what the port will trade with this player right now
	InHolds int  // what the player is carrying
}

// PortReport is the Computer's [D] report on one trading port.
type PortReport struct {
	Name string
	Rows []PortReportRow
}

// PortInfo is the Computer's [D] (port_info, COMPUTER.PAS:843-906): for one
// turn, the commerce report of the trading port in a sector, from anywhere -
// what it buys and sells and how many units, but not its prices, as in the
// original. A sector without a trading port is refused before the turn is
// spent.
func (u *UniverseType) PortInfo(p *Player, sector int) (PortReport, error) {
	var r PortReport
	if p.IsDead() {
		return r, NewGameError(ErrDead, "Your ship has been destroyed.")
	}
	port := u.tradingPortAt(sector)
	if port == nil {
		return r, NewGameError(ErrNotFound, "There is no trading port in that sector!")
	}
	if err := u.spendTurn(p); err != nil {
		return r, err
	}
	port.Restock(Now().Unix())
	u.MarkDirty()

	r.Name = port.Name
	for _, cm := range port.Inventory {
		r.Rows = append(r.Rows, PortReportRow{
			Name:    cm.Name,
			Sell:    cm.Sell,
			Units:   ScaleUp(p, cm.Quantity),
			InHolds: p.GetQuantity(cm.Name),
		})
	}
	return r, nil
}

// PortListingGood is one good in a row of the complete port report.
type PortListingGood struct {
	Trades bool    // the port trades this good at all
	Sell   bool    // the port sells it; otherwise it buys
	Price  float64 // the port's current price
	Units  int     // what it will trade with this player right now
}

// PortListing is one row of the complete port report: a trading port, with
// ore, organics and equipment in that order, as the original printed them.
type PortListing struct {
	Sector int
	Name   string
	Goods  [3]PortListingGood
}

// listingGoods is the column order of the complete port report.
var listingGoods = [3]string{ORE, ORGANICS, EQUIPMENT}

// CompletePortReport is the Computer's [C] (complete_ports, COMPUTER.PAS:
// 740-841): every trading port from sector start to end, with its price and
// stock of each good, free and from anywhere. sells names a good to list only
// the ports selling it ("" = any port). As in the original, start 0 means the
// first sector and end 0 the last; both are clamped to the map, and an end
// before the start lists just the start sector. Service ports are not listed.
func (u *UniverseType) CompletePortReport(p *Player, sells string, start, end int) []PortListing {
	last := len(u.Sectors) - 1
	if start <= 0 {
		start = 1
	}
	start = min(start, last)
	if end <= 0 {
		end = last
	}
	end = min(max(end, start), last)

	now := Now().Unix()
	var out []PortListing
	for _, port := range u.Ports.Ports {
		if port.IsService() || port.Sector < start || port.Sector > end {
			continue
		}
		if sells != "" {
			if cm := port.GetCommodity(sells); cm == nil || !cm.Sell {
				continue
			}
		}
		port.Restock(now) // report the stock as it stands, as docking would
		row := PortListing{Sector: port.Sector, Name: port.Name}
		for i, name := range listingGoods {
			if cm := port.GetCommodity(name); cm != nil {
				row.Goods[i] = PortListingGood{
					Trades: true,
					Sell:   cm.Sell,
					Price:  cm.GetPrice(),
					Units:  ScaleUp(p, cm.Quantity),
				}
			}
		}
		out = append(out, row)
	}
	slices.SortStableFunc(out, func(a, b PortListing) int { return a.Sector - b.Sector })
	if len(out) > 0 {
		u.MarkDirty() // the restocks advanced the ports' clocks
	}
	return out
}
