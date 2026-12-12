package galwar

import (
	"math"
	"strconv"
	"time"
)

// Pricing at the service ports (Sol and Amazing Devices): the Federation tax
// plus the escalating Genesis price.
//
// The Federation tax is the original's price_fix (TWLIB1.PAS:1312-1354): every
// service-port price is scaled by the buyer's value relative to the average
// player's, clamped to [fed_tax_min_pct, fed_tax_max_pct] (originally
// 55%..200%). A player far behind gets a sale; a leader pays a tax. Ship
// repair is not scaled, as in the original. Deviations: there are no teams
// yet, so the buyer's own value stands in for the team average; and dormant
// players (hidden, coasting) are left out of the average.
//
// The escalating Genesis price is ours (DEFERRED.md §2.2): a flat-price planet
// is the reinvestment loop that keeps wealth growing exponentially even with
// planet production capped. The k-th planet a player holds (planets owned plus
// Genesis devices aboard, k counted from 0) costs base*(1+k/s)^2, with s =
// genesis_price_scale (<= 0 disables). Quadratic marginal cost turns
// exponential expansion into polynomial growth.

// FedTaxFactor is the multiplier applied to the player's service-port prices:
// below 1 is a Federation sale, above 1 a tax.
func (u *UniverseType) FedTaxFactor(p *Player, now time.Time) float64 {
	if p == nil || p.IsNPC() {
		return 1
	}
	total, n := 0.0, 0
	for _, q := range u.Players.Players {
		if q.IsNPC() || q.IsDead() || (q != p && u.IsDormant(q, now)) {
			continue
		}
		total += float64(u.PlayerValue(q))
		n++
	}
	if n == 0 || total <= 0 {
		return 1
	}
	f := float64(u.PlayerValue(p)) / (total / float64(n))
	lo := float64(u.ConfigInt("fed_tax_min_pct", 55)) / 100
	hi := float64(u.ConfigInt("fed_tax_max_pct", 200)) / 100
	return min(max(f, lo), hi)
}

// FedTaxMessage is the original's announcement of the factor (TWLIB1.PAS:
// 1333-1339), or "" when prices are at par.
func FedTaxMessage(factor float64) string {
	pct := int(math.Round(math.Abs(factor-1) * 100))
	switch {
	case pct == 0:
		return ""
	case factor < 1:
		return "The Federation is having a sale of " + strconv.Itoa(pct) + " percent!"
	default:
		return "The Federation is charging a tax of " + strconv.Itoa(pct) + " percent!"
	}
}

// PlanetsHeld counts toward the Genesis price: planets the player owns (built
// or captured) plus Genesis devices already aboard, so stockpiling devices
// can't dodge the escalation.
func (u *UniverseType) PlanetsHeld(p *Player) int {
	n := p.GetQuantity(GENESIS)
	for _, planet := range u.Planets.Planets {
		if planet.Owner == p.Id {
			n++
		}
	}
	return n
}

// maxPrice keeps absurd quotes (a typo'd huge quantity) clear of int overflow;
// nobody can afford it either way.
const maxPrice = math.MaxInt64 / 4

// SolPrice is the total price of qty units of a service-port commodity for
// this player, computing the tax factor itself. Use SolPriceAt to price a
// whole menu with one factor.
func (u *UniverseType) SolPrice(p *Player, c *Commodity, qty int) int {
	return u.SolPriceAt(p, c, qty, u.FedTaxFactor(p, Now()))
}

// SolPriceAt is SolPrice with a precomputed tax factor.
func (u *UniverseType) SolPriceAt(p *Player, c *Commodity, qty int, tax float64) int {
	if qty <= 0 {
		return 0
	}
	units := float64(qty)
	if c.Name == GENESIS {
		units = u.genesisUnits(u.PlanetsHeld(p), qty)
	}
	total := c.EffectiveSellPrice() * tax * units
	if total >= maxPrice {
		return maxPrice
	}
	return int(total)
}

// genesisUnits is the sum of the escalation multipliers (1+k/s)^2 for the
// planets held+0 .. held+qty-1, in base-price units. Closed form (sum of
// squares) so a huge typed quantity costs nothing to quote.
func (u *UniverseType) genesisUnits(held, qty int) float64 {
	s := u.ConfigInt("genesis_price_scale", 5)
	if s <= 0 {
		return float64(qty)
	}
	// sum_{k=held}^{held+qty-1} (s+k)^2 / s^2
	sq := func(n float64) float64 { return n * (n + 1) * (2*n + 1) / 6 }
	a := float64(s + held)
	b := a + float64(qty) - 1
	return (sq(b) - sq(a-1)) / float64(s*s)
}

// SolAffordableAt is how many units the player could buy now: limited by
// credits at the taxed (and, for Genesis, escalating) price, for cargo holds
// by the room left under max_holds, and for turns by the day's ration.
func (u *UniverseType) SolAffordableAt(p *Player, c *Commodity, tax float64) int {
	unit := c.EffectiveSellPrice() * tax
	if unit <= 0 {
		return 0
	}
	money := p.GetMoney()
	n := int(float64(money) / unit) // upper bound: every unit at the base price
	if c.Name == GENESIS {
		lo, hi := 0, n // largest q with price(q) <= money
		for lo < hi {
			mid := lo + (hi-lo+1)/2
			if u.SolPriceAt(p, c, mid, tax) <= money {
				lo = mid
			} else {
				hi = mid - 1
			}
		}
		n = lo
	}
	switch c.Name {
	case HOLDS:
		n = min(n, u.HoldsRoom(p))
	case TURNS:
		n = min(n, u.TurnBuyRoom(p))
	}
	return n
}
