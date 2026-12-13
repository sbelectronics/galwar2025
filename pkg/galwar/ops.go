package galwar

import (
	"fmt"
	"math"
)

// Trade operations follow a strict validate-then-mutate discipline: every
// precondition is checked before any state changes, so a failed trade never
// leaves the port or the player partially modified. When called through the
// universe actor (Universe.Do), each trade is atomic with respect to all
// other commands.

// Volume scaling, per the original's scaleup/scaledown (TWLIB1.PAS:803-828):
// ships with more than 50 holds trade in multiplied blocks, so a big
// freighter can fill up in one visit. The port's stock is quoted to the
// player multiplied by the factor, and each player-unit traded consumes only
// 1/factor port-units.

func ScaleFactor(player InventoryInterface) float64 {
	holds := player.GetQuantity(HOLDS)
	if holds < 50 {
		return 1
	}
	r := float64(holds) / 50
	if r > 275 {
		r = 275
	}
	return r
}

// ScaleUp converts port-units to the player-units quoted to this player.
func ScaleUp(player InventoryInterface, w int) int {
	return int(float64(w) * ScaleFactor(player))
}

// scaleDown converts player-units traded back to port inventory units: the
// smallest delta whose ScaleUp covers the traded amount. Deviation from the
// original's bare trunc (which let fractional factors under-consume port
// stock): rounding goes against the trader. Inverting through ScaleUp itself
// guarantees the result never exceeds a port quantity that already passed a
// ScaleUp(qty) >= w check.
func scaleDown(player InventoryInterface, w int) int {
	if w <= 0 {
		return 0
	}
	d := int(float64(w) / ScaleFactor(player))
	if d < 1 {
		d = 1
	}
	for ScaleUp(player, d) < w {
		d++
	}
	return d
}

// mortal is satisfied by *Player. Trades take an InventoryInterface, so the
// liveness check goes through a type assertion: a player killed while sitting
// at a docking prompt must not be able to complete a trade with the port
// pointer captured before their death (the ghost-trading window).
type mortal interface{ IsDead() bool }

func checkAlive(v any) error {
	if m, ok := v.(mortal); ok && m.IsDead() {
		return NewGameError(ErrDead, "Your ship has been destroyed. You can't trade.")
	}
	return nil
}

// Universe-method forms of the trades below: identical rules, plus a
// liveness guard and marking the universe dirty for the write-behind
// persister. Sessions should call these; the free functions remain for
// direct engine composition and tests.

func (u *UniverseType) TradeBuy(name string, port PortInterface, player InventoryInterface, quantity int) error {
	if err := checkAlive(player); err != nil {
		return err
	}
	if err := TradeBuy(name, port, player, quantity); err != nil {
		return err
	}
	u.MarkDirty()
	return nil
}

func (u *UniverseType) TradeSell(name string, port PortInterface, player InventoryInterface, quantity int) error {
	if err := checkAlive(player); err != nil {
		return err
	}
	if err := TradeSell(name, port, player, quantity); err != nil {
		return err
	}
	u.MarkDirty()
	return nil
}

func (u *UniverseType) TradeBuyNoLimit(commodity *Commodity, player InventoryInterface, quantity int) error {
	if err := checkAlive(player); err != nil {
		return err
	}
	// Sol caps a ship's cargo holds at max_holds, as the original did
	// (SOLPORT.PAS:252: "You can only have a maximum of 16384 holds").
	if commodity.Name == HOLDS && quantity > u.HoldsRoom(player) {
		return NewGameError(ErrNotEnoughHolds, fmt.Sprintf("You can only have a maximum of %d holds.", u.MaxHolds()))
	}
	// players pay the Federation-taxed, Genesis-escalated price (fedtax.go)
	// and buy turns against a daily ration
	totalPrice := commodity.GetSellPrice(quantity)
	p, isPlayer := player.(*Player)
	if isPlayer {
		if commodity.Name == TURNS && quantity > u.TurnBuyRoom(p) {
			return NewGameError(ErrNotEnoughQuantity, u.TurnRationMessage(p))
		}
		totalPrice = u.SolPrice(p, commodity, quantity)
	}
	if err := tradeBuyAtPrice(commodity, player, quantity, totalPrice); err != nil {
		return err
	}
	if isPlayer && commodity.Name == TURNS {
		p.TurnsBought += quantity
	}
	u.MarkDirty()
	return nil
}

// unlimitedTurns is TurnBuyRoom's answer when there is no ration.
const unlimitedTurns = math.MaxInt32

// TurnBuyRoom is how many more turns the player may buy at Sol before the
// next nightly maintenance. Deviation from the original, which sold turns
// without limit (SOLPORT.PAS:278): a big freighter earns far more per turn
// than a turn costs, so unlimited turns were unlimited income in a single
// sitting. turn_buy_limit (default 100) rations them per day; 0 or less means
// no ration.
func (u *UniverseType) TurnBuyRoom(p *Player) int {
	limit := u.ConfigInt("turn_buy_limit", 100)
	if limit <= 0 {
		return unlimitedTurns
	}
	return max(limit-p.TurnsBought, 0)
}

// TurnRationMessage tells the player where they stand against the day's turn
// ration, or "" when turns aren't rationed.
func (u *UniverseType) TurnRationMessage(p *Player) string {
	limit := u.ConfigInt("turn_buy_limit", 100)
	if limit <= 0 {
		return ""
	}
	if room := u.TurnBuyRoom(p); room > 0 {
		return fmt.Sprintf("The Federation rations turns to %d a day; you can buy %d more today.", limit, room)
	}
	return fmt.Sprintf("The Federation rations turns to %d a day, and you've had yours. Come back tomorrow.", limit)
}

// MaxHolds is the most cargo holds a ship may carry (config max_holds;
// the original's ginfo.maxholds, default 16384).
func (u *UniverseType) MaxHolds() int {
	return u.ConfigInt("max_holds", 16384)
}

// HoldsRoom is how many more holds the player may acquire before reaching
// MaxHolds; never negative (a ship already over the cap from before the cap
// was enforced keeps its holds but can't add more).
func (u *UniverseType) HoldsRoom(player InventoryInterface) int {
	return max(u.MaxHolds()-player.GetQuantity(HOLDS), 0)
}

// TradeBuy: Buy goods from a port to a player

func TradeBuy(name string, port PortInterface, player InventoryInterface, quantity int) error {
	if quantity < 0 {
		return NewGameError(ErrNegativeQuantity, "You can't buy a negative quantity.")
	}
	if quantity == 0 {
		// buying nothing always succeeds - even for a ship carrying more cargo
		// than holds (a mine blast, a sysop's holds cut), whose negative free
		// holds would otherwise refuse it and trap the port's buy prompt
		return nil
	}
	commodity := port.GetCommodity(name)
	if commodity == nil {
		return NewGameError(ErrUnknown, fmt.Sprintf("commodity %s not found in port %s", name, port.GetName()))
	}
	if ScaleUp(player, commodity.Quantity) < quantity {
		return NewGameError(ErrNotEnoughQuantity, "We aren't selling that many.")
	}
	totalPrice := commodity.GetSellPrice(quantity)
	if player.GetMoney() < totalPrice {
		return NewGameError(ErrNotEnoughMoney, "You don't have enough credits.")
	}
	if commodity.IsCargo() && quantity > player.GetFreeHolds() {
		return NewGameError(ErrNotEnoughHolds, "You don't have enough free holds.")
	}
	port.AdjustQuantity(name, -scaleDown(player, quantity))
	player.AdjustMoney(-totalPrice)
	player.AdjustQuantity(name, quantity)
	return nil
}

// TradeSell: Sell goods from a player to a port

func TradeSell(name string, port PortInterface, player InventoryInterface, quantity int) error {
	// Note: Even here we adjust the port's quantity by -quantity, because we're actually reducing
	// the amount of goods the port wants to purchase.
	if quantity < 0 {
		return NewGameError(ErrNegativeQuantity, "You can't sell a negative quantity.")
	}
	commodity := port.GetCommodity(name)
	if commodity == nil {
		return NewGameError(ErrUnknown, fmt.Sprintf("commodity %s not found in port %s", name, port.GetName()))
	}
	if ScaleUp(player, commodity.Quantity) < quantity {
		return NewGameError(ErrNotEnoughQuantity, "We aren't buying that many.")
	}
	if player.GetQuantity(name) < quantity {
		return NewGameError(ErrNotEnoughQuantity, "You don't have that many to sell.")
	}
	totalPrice := commodity.GetBuyPrice(quantity)
	port.AdjustQuantity(name, -scaleDown(player, quantity))
	player.AdjustMoney(totalPrice)
	player.AdjustQuantity(name, -quantity)
	return nil
}

// TradeBuyNoLimit: For things like SolGoods
// No port quanity to check or adjust

func TradeBuyNoLimit(commodity *Commodity, player InventoryInterface, quantity int) error {
	return tradeBuyAtPrice(commodity, player, quantity, commodity.GetSellPrice(quantity))
}

func tradeBuyAtPrice(commodity *Commodity, player InventoryInterface, quantity, totalPrice int) error {
	if quantity < 0 {
		return NewGameError(ErrNegativeQuantity, "You can't buy a negative quantity.")
	}
	if player.GetMoney() < totalPrice {
		return NewGameError(ErrNotEnoughMoney, "You don't have enough credits.")
	}
	player.AdjustMoney(-totalPrice)
	player.AdjustQuantity(commodity.Name, quantity)
	return nil
}
