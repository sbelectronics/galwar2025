package galwar

import (
	"fmt"
	"math"
	"math/rand"
	"strings"

	"github.com/sbelectronics/galwar/pkg/moderation"
)

type Planet struct {
	Owner PlayerId
	ObjectBase
	InventoryBase

	universe *UniverseType // back-reference for owner lookup; set by wire()/NewPlanet, not serialized
}

type PlanetList struct {
	Planets []*Planet
}

func (u *UniverseType) NewPlanet(owner PlayerId, sector int, name string) *Planet {
	p := &Planet{
		Owner: owner,
		ObjectBase: ObjectBase{
			Name:   name,
			Sector: sector,
		},
		InventoryBase: InventoryBase{},
		universe:      u,
	}

	for _, tg := range TradeGoods {
		if !tg.OnPlanet {
			continue
		}
		cm := Commodity{
			Name:     tg.Name,
			Quantity: tg.PlanetStarting,
			Prod:     tg.PlanetProdStarting,
		}
		p.Inventory = append(p.Inventory, &cm)
	}

	u.Planets.AddPlanet(p)

	return p
}

func (p *Planet) GetOwnerPlayer() *Player {
	if p.universe != nil {
		if player := p.universe.Players.GetById(p.Owner); player != nil {
			return player
		}
	}
	return &Player{ObjectBase: ObjectBase{Name: "Unknown"}}
}

func (p *Planet) GetName() string {
	return p.Name
}

func (p *Planet) GetNameExtra() string {
	if chance := p.CloakChance(); chance > 0 {
		return fmt.Sprintf("Owned by %s (Cloaked %d%%)", p.GetOwnerPlayer().GetName(), chance)
	}
	return fmt.Sprintf("Owned by %s", p.GetOwnerPlayer().GetName())
}

// CloakChance is the percent chance the planet's cloaking devices hide it:
// 10% per device, at most 95% (the original's pchance, TWLIB1.PAS:964-965).
func (p *Planet) CloakChance() int {
	return min(p.GetQuantity(CLOAK)*10, 95)
}

// hiddenFrom rolls the planet's cloak against one look by viewer (nil = an
// observer with no anti-cloak). The owner always sees their planet, and an
// Anti-Cloaking Device sees through planetary cloaks entirely (TWLIB1.PAS:966).
// Each look rolls afresh, as in the original: a 70% cloaked planet shows up on
// roughly three displays in ten.
//
// Fix, deliberate: the original's test random(100)>pchance also hid an
// uncloaked planet on 1 display in 100 (and every cloaked one 1 point more
// often than its stated chance); here the chance is exact.
func (p *Planet) hiddenFrom(viewer *Player) bool {
	if viewer != nil && (viewer.Id == p.Owner || viewer.HasAntiCloak()) {
		return false
	}
	chance := p.CloakChance()
	return chance > 0 && rand.Intn(100) < chance
}

func (p *Planet) GetType() string {
	return TYPE_PLANET
}

func (p *PlanetList) GetObjectsInSector(sector int) []ObjectInterface {
	var planetsInSector []ObjectInterface
	for _, planet := range p.Planets {
		if planet.Sector == sector {
			planetsInSector = append(planetsInSector, planet)
		}
	}
	return planetsInSector
}

// GetPlanet finds the caller's planet in a sector. It examines every planet
// in the sector before deciding, rather than judging by the first one found.
// If flags does not include MUST_EXIST and no planet exists, returns
// (nil, nil).

func (p *PlanetList) GetPlanet(player *Player, sector int, flags int) (*Planet, error) {
	var mine, foreign *Planet
	for _, planet := range p.Planets {
		if planet.Sector != sector {
			continue
		}
		if planet.Owner == player.Id {
			mine = planet
		} else if foreign == nil {
			foreign = planet
		}
	}
	if flags&MUST_NOT_EXIST != 0 {
		if mine != nil {
			return nil, NewGameError(ErrAlreadyExists, "You already own a planet in this sector.")
		}
		if foreign != nil {
			// one planet per sector, as in the original
			return nil, NewGameError(ErrAlreadyExists, "There is already a planet in this sector.")
		}
		return nil, nil
	}
	if mine != nil {
		return mine, nil
	}
	if foreign != nil {
		return nil, NewGameError(ErrNotOwner, "There is a Planet in this sector, but you don't own it.")
	}
	if flags&MUST_EXIST != 0 {
		return nil, NewGameError(ErrNotFound, "No planet found in this sector.")
	}
	return nil, nil
}

func (u *UniverseType) UseGenesisDevice(player *Player, sector int, name string) error {
	if sector <= 10 {
		return NewGameError(ErrFedRestricted, "Galactic law prevents anyone except the federation from creating planets in sectors 1 through 10.")
	}
	_, err := u.Planets.GetPlanet(player, sector, MUST_NOT_EXIST)
	if err != nil {
		return err
	}
	name, err = u.checkPlanetName(player, name)
	if err != nil {
		return err
	}
	if player.GetQuantity(GENESIS) < 1 {
		return NewGameError(ErrNotEnoughQuantity, "You don't have a Genesis Device.")
	}
	player.AdjustQuantity(GENESIS, -1)
	_ = u.NewPlanet(player.Id, sector, name)
	u.Report(Now().Unix(), "%s made a planet: %s", player.GetName(), name) // genesis, PLANET.PAS:239
	u.MarkDirty()
	return nil
}

// ScanDefenses is a Planetary Scanner reading of a planet's garrison and
// mines. Planetary cloaks jam it: each adds 5 to the error spread, so a
// reading can be off by up to 2.5% per cloak either way (the original's
// pp:=pp+cloaks*5 then pm2, PLANET.PAS:673-678). Our scanner is otherwise
// exact - the original's base 15% spread was never ported - so an uncloaked
// planet still reads true. jammed reports whether cloaks interfered.
func (p *Planet) ScanDefenses() (fighters, mines int, jammed bool) {
	spread := p.GetQuantity(CLOAK) * 5
	return scanJitter(p.GetQuantity(FIGHTERS), spread), scanJitter(p.GetQuantity(MINES), spread), spread > 0
}

// scanJitter is the original's pm2: v scaled by a random factor within
// +/- spread/2 percent, spread capped at 200 (TWLIB1.PAS:1731-1736).
func scanJitter(v, spread int) int {
	if spread <= 0 {
		return v
	}
	spread = min(spread, 200)
	pct := float64(100) + float64(spread)/2 - float64(rand.Intn(spread))
	return int(math.Round(float64(v) * pct / 100))
}

// checkPlanetName trims and vets a name for a player's planet: the
// moderation filter, plus the faction strongholds' names, which the nightly
// faction pass uses to find its fortresses.
func (u *UniverseType) checkPlanetName(player *Player, name string) (string, error) {
	name = strings.TrimSpace(name)
	if err := moderation.CheckPlanetName(name); err != nil {
		u.auditRejection(player.GetName(), "planet-name", name, err)
		return "", NewGameError(ErrInvalidName, err.Error())
	}
	if strings.EqualFold(name, cabalStrongholdName) || strings.EqualFold(name, renegadeNestName) {
		return "", NewGameError(ErrInvalidName, "That name is reserved.")
	}
	return name, nil
}

// RenamePlanet renames the player's planet in a sector (the original's
// planet-menu [N], PLANET.PAS:1011-1020).
func (u *UniverseType) RenamePlanet(player *Player, sector int, name string) error {
	planet, err := u.Planets.GetPlanet(player, sector, MUST_EXIST)
	if err != nil {
		return err
	}
	name, err = u.checkPlanetName(player, name)
	if err != nil {
		return err
	}
	planet.Name = name
	u.MarkDirty()
	return nil
}

// planetHoldLimit is the most of a commodity a player may leave on a planet:
// mines (ginfo.maxmines, PLANET.PAS:893) and cloaking devices
// (ginfo.maxcloaks, PLANET.PAS:466). ok is false for unlimited commodities.
func planetHoldLimit(u *UniverseType, commodityName string) (limit int, what string, ok bool) {
	switch commodityName {
	case MINES:
		return u.ConfigInt("planet_max_mines", 1000), "mines", true
	case CLOAK:
		return u.ConfigInt("planet_max_cloaks", 30), "cloaking devices", true
	}
	return 0, "", false
}

// TransferSet sets the planet-side quantity of a commodity, moving the
// difference to or from the player. Mines and cloaking devices are limited
// on the planet (planetHoldLimit); a planet already over its limit may keep
// what it has but not gain more.

func (u *UniverseType) TransferSet(player *Player, sector int, commodityName string, amount int) error {
	if amount < 0 {
		return NewGameError(ErrNegativeQuantity, "You can't leave a negative quantity.")
	}
	planet, err := u.Planets.GetPlanet(player, sector, MUST_EXIST)
	if err != nil {
		return err
	}
	total := planet.GetQuantity(commodityName) + player.GetQuantity(commodityName)
	if amount > total {
		return NewGameError(ErrNotEnoughQuantity, fmt.Sprintf("Sorry, but you don't have that many %s!", commodityName))
	}
	if limit, what, ok := planetHoldLimit(u, commodityName); ok {
		if amount > limit && amount > planet.GetQuantity(commodityName) {
			return NewGameError(ErrNotEnoughQuantity, fmt.Sprintf("Planets may only hold a maximum of %d %s.", limit, what))
		}
	}
	planet.SetQuantity(commodityName, amount)
	player.SetQuantity(commodityName, total-amount)
	u.MarkDirty()
	return nil
}

func (u *UniverseType) TransferOut(player *Player, sector int, commodityName string, amount int) error {
	if amount < 0 {
		return NewGameError(ErrNegativeQuantity, "You can't take a negative quantity.")
	}
	planet, err := u.Planets.GetPlanet(player, sector, MUST_EXIST)
	if err != nil {
		return err
	}
	if amount > planet.GetQuantity(commodityName) {
		return NewGameError(ErrNotEnoughQuantity, fmt.Sprintf("Sorry, but you cannot take that much %s!", commodityName))
	}
	if amount > player.GetFreeHolds() {
		return NewGameError(ErrNotEnoughHolds, "Sorry, but you don't have enough free holds.")
	}
	planet.AdjustQuantity(commodityName, -amount)
	player.AdjustQuantity(commodityName, amount)
	u.MarkDirty()
	return nil
}

func (u *UniverseType) TransferIn(player *Player, sector int) error {
	planet, err := u.Planets.GetPlanet(player, sector, MUST_EXIST)
	if err != nil {
		return err
	}
	for _, c := range player.GetCommodities() {
		tg := c.GetDef()
		if !tg.OnPlanet || !tg.SellAtPorts {
			continue
		}
		if c.Quantity > 0 {
			planet.AdjustQuantity(c.Name, c.Quantity)
			player.SetQuantity(c.Name, 0)
		}
	}
	u.MarkDirty()
	return nil
}

func (p *PlanetList) AddPlanet(planet *Planet) {
	p.Planets = append(p.Planets, planet)
}

func (p *PlanetList) RemovePlanet(planet *Planet) {
	for i, pl := range p.Planets {
		if pl == planet {
			p.Planets = append(p.Planets[:i], p.Planets[i+1:]...)
			break
		}
	}
}
