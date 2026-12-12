package galwar

import (
	"strings"

	"github.com/google/uuid"
	"github.com/sbelectronics/galwar/pkg/moderation"
	"golang.org/x/crypto/bcrypt"
)

type PlayerId string

type Player struct {
	Id        PlayerId
	Email     string
	GoogleSub string // Google OIDC subject; "" for accounts that predate web auth
	PassHash  string // bcrypt hash for telnet logins; "" = no telnet password set
	LastSeen  int64  // unix seconds of last session start
	TimesDied int
	DiedAt    int64 // unix seconds of death; 0 = alive. Dead ships park in sector 0.
	Systems   []int // damage per ship system, in turns (see System* constants)
	Banned    bool  // sysop ban; refused at login
	Expired   bool  // Tier-2 dormancy cleanup already applied; cleared on login
	EverMoved bool  // has ever moved sectors; a never-moved ship is hidden from others
	// BankBalance is the player's Interstel account (bank.go). It survives the
	// destruction of the ship - death wipes the ship, not the ledger - but is
	// forfeited by Tier-2 expiry.
	BankBalance int
	// BankedTurns is the Fusion Cell reserve: unused daily turns carried over
	// (up to turns_per_day) and drawn once the daily allowance is spent. Zero
	// without a Fusion Cell. Reset to a starter with the ship.
	BankedTurns int
	// TurnsBought counts the turns bought at Sol since the last nightly
	// maintenance, against the turn_buy_limit ration. It belongs to the
	// trader, not the ship: dying doesn't refill the day's ration.
	TurnsBought int
	// PlasmaUsed counts the plasma devices used since the last nightly
	// maintenance, against plasma_per_day. Like TurnsBought it belongs to the
	// trader, not the ship.
	PlasmaUsed int
	ObjectBase
	InventoryBase
}

// Ship systems, per the original's shipstat[1..6] (GLOBALS.PAS:274-277).
// Damage is measured in turns and heals one point per turn spent.
const (
	SysEngines = iota
	SysComputer
	SysSensors
	SysBGComputer
	SysCargoBay
	SysThrusters
	NumSystems
)

// MaxShipDamage caps per-system damage (maxshipdam=150, GLOBALS.PAS:14).
const MaxShipDamage = 150

var SystemNames = [NumSystems]string{
	"Warp Engines", "Ship Computer", "Sensors",
	"Battle-Group Computer", "Cargo Bay", "Landing Thrusters",
}

// IsDead reports whether the player is awaiting reconstruction.
func (p *Player) IsDead() bool {
	return p.DiedAt != 0
}

// IsNPC reports whether this is a faction record (Renegades, Cabal,
// Federation) that inherits dead players' assets, like the original's
// reserved user slots 97/98/99.
func (p *Player) IsNPC() bool {
	return strings.HasPrefix(p.GoogleSub, "npc:")
}

func (p *Player) ensureSystems() {
	if len(p.Systems) != NumSystems {
		p.Systems = make([]int, NumSystems)
	}
}

// DamageSystem adds damage to one system, capped like the original.
func (p *Player) DamageSystem(sys int, amount int) {
	p.ensureSystems()
	p.Systems[sys] += amount
	if p.Systems[sys] > MaxShipDamage {
		p.Systems[sys] = MaxShipDamage
	}
}

// HealSystems repairs one point on every damaged system (the passturn
// behavior, TWLIB1.PAS:1644-1723).
func (p *Player) HealSystems() {
	for i := range p.Systems {
		if p.Systems[i] > 0 {
			p.Systems[i]--
		}
	}
}

func (p *Player) TotalSystemDamage() int {
	total := 0
	for _, d := range p.Systems {
		total += d
	}
	return total
}

// WorstSystemDamage is the most-damaged system's damage: the number of turns
// (or Sol repair turns) until the whole ship is sound.
func (p *Player) WorstSystemDamage() int {
	worst := 0
	for _, d := range p.Systems {
		worst = max(worst, d)
	}
	return worst
}

type PlayerList struct {
	Players []*Player
}

// NewPlayer creates a player record with the starting ship. Most callers
// want RegisterPlayer, which also enforces handle moderation and uniqueness.
func (u *UniverseType) NewPlayer(name string, email string) *Player {
	p := &Player{
		Id:    PlayerId(uuid.New().String()),
		Email: email,
		ObjectBase: ObjectBase{
			Name:   name,
			Sector: 1,
		},
		InventoryBase: InventoryBase{
			Money: u.ConfigInt("starting_credits", 35000),
		},
	}

	for _, tg := range TradeGoods {
		quantity := tg.Starting
		switch tg.Name {
		case HOLDS:
			quantity = u.ConfigInt("starting_holds", quantity)
		case FIGHTERS:
			quantity = u.ConfigInt("starting_fighters", quantity)
		case TURNS:
			quantity = u.ConfigInt("turns_per_day", quantity)
		}
		cm := Commodity{
			Name:     tg.Name,
			Quantity: quantity,
		}
		p.Inventory = append(p.Inventory, &cm)
	}

	p.Systems = make([]int, NumSystems)
	u.Players.Players = append(u.Players.Players, p)
	u.MarkDirty()

	return p
}

// RegisterPlayer is the engine-side new-player command: the handle passes
// the moderation pipeline and must be unique in normalized form (so "Scott",
// "sc0tt", and "S c o t t" collide - the anti-impersonation rule).
func (u *UniverseType) RegisterPlayer(name string, email string, googleSub string) (*Player, error) {
	name = strings.TrimSpace(name)
	if err := moderation.CheckName(name); err != nil {
		actor := email
		if actor == "" {
			actor = "unregistered"
		}
		u.auditRejection(actor, "handle", name, err)
		return nil, NewGameError(ErrInvalidName, err.Error())
	}
	// one trader per identity: two sign-up tabs racing each other must not
	// leave an orphaned second record
	if googleSub != "" && u.Players.GetBySub(googleSub) != nil {
		return nil, NewGameError(ErrAlreadyExists, "You already have a trader in this universe.")
	}
	norm := moderation.Normalize(name)
	for _, p := range u.Players.Players {
		if moderation.Normalize(p.Name) == norm {
			return nil, NewGameError(ErrAlreadyExists, "That handle is already taken.")
		}
	}
	p := u.NewPlayer(name, email)
	p.GoogleSub = googleSub
	// seen as of sign-up, so an account that never comes back still goes
	// dormant and expires (a zero LastSeen reads as "never absent")
	p.LastSeen = Now().Unix()
	u.MarkDirty()
	return p, nil
}

// SetTelnetPassword sets the player's password for telnet logins.
func (u *UniverseType) SetTelnetPassword(p *Player, password string) error {
	if len(password) < 6 {
		return NewGameError(ErrInvalidName, "Passwords must be at least 6 characters.")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	p.PassHash = string(hash)
	u.MarkDirty()
	return nil
}

// CheckTelnetPassword verifies a telnet login attempt. Accounts without a
// password (web-only accounts) always fail.
func (p *Player) CheckTelnetPassword(password string) bool {
	return CheckPasswordHash(p.PassHash, password)
}

// CheckPasswordHash verifies password against a bcrypt hash. Exported so a
// front-end can copy the hash out on the universe actor and do the (slow)
// bcrypt comparison off-actor, without reading Player fields off-actor. An
// empty hash (web-only accounts) always fails.
func CheckPasswordHash(hash, password string) bool {
	if hash == "" {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// TouchLastSeen records a session start, clearing any dormancy: a returning
// player is instantly visible and active again.
func (u *UniverseType) TouchLastSeen(p *Player, now int64) {
	p.LastSeen = now
	p.Expired = false
	u.MarkDirty()
}

func (p *Player) GetNameExtra() string {
	return ""
}

func (p *Player) GetType() string {
	return TYPE_PLAYER
}

func (p *PlayerList) GetObjectsInSector(sector int) []ObjectInterface {
	var playersInSector []ObjectInterface
	for _, player := range p.Players {
		if player.Sector == sector {
			playersInSector = append(playersInSector, player)
		}
	}
	return playersInSector
}

func (p *PlayerList) GetByEmail(email string) *Player {
	for _, p := range p.Players {
		if p.Email == email {
			return p
		}
	}
	return nil
}

func (p *PlayerList) GetBySub(sub string) *Player {
	if sub == "" {
		return nil
	}
	for _, p := range p.Players {
		if p.GoogleSub == sub {
			return p
		}
	}
	return nil
}

// GetByNormalizedName finds a player by moderation-normalized handle, the
// comparison used for uniqueness and for telnet logins.
func (p *PlayerList) GetByNormalizedName(name string) *Player {
	norm := moderation.Normalize(name)
	if norm == "" {
		return nil
	}
	for _, p := range p.Players {
		if moderation.Normalize(p.Name) == norm {
			return p
		}
	}
	return nil
}

func (p *PlayerList) GetById(id PlayerId) *Player {
	for _, p := range p.Players {
		if p.Id == id {
			return p
		}
	}
	return nil
}
