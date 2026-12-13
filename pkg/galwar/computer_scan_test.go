package galwar

import (
	"strings"
	"testing"
)

// The Computer's [I] sector information and [D] port information scans
// (COMPUTER.PAS sector_info and port_info).

// tradingPortSector returns a sector holding a trading port.
func tradingPortSector(t *testing.T, u *UniverseType) (int, *Port) {
	t.Helper()
	for _, p := range u.Ports.Ports {
		if !p.IsService() {
			return p.Sector, p
		}
	}
	t.Fatal("no trading port")
	return 0, nil
}

// emptySector returns a sector > 10 with no port, planet or defense force.
func emptySector(t *testing.T, u *UniverseType) int {
	t.Helper()
	for s := 11; s < len(u.Sectors); s++ {
		if len(u.GetObjectsInSector(s, TYPE_PORT)) == 0 &&
			len(u.GetObjectsInSector(s, TYPE_PLANET)) == 0 &&
			len(u.GetObjectsInSector(s, TYPE_BATTLEGROUP)) == 0 {
			return s
		}
	}
	t.Fatal("no empty sector")
	return 0
}

func turns(p *Player) int { return p.GetQuantity(TURNS) }

func TestSectorInfoNamesPlanetAndPort(t *testing.T) {
	u := paperWorld(t)
	sec, port := tradingPortSector(t, u)
	owner := trader(t, u, "Owner", 1, 0)
	u.NewPlanet(owner.Id, sec, "Tatooine")
	me := trader(t, u, "Scout", 1, 0)

	r, err := u.SectorInfo(me, sec)
	if err != nil {
		t.Fatal(err)
	}
	if turns(me) != 999 {
		t.Errorf("turns = %d, want one spent", turns(me))
	}
	if !r.Available || len(r.Planets) != 1 || r.Planets[0] != "Tatooine" {
		t.Errorf("planets: %+v", r)
	}
	if r.Port != port.Name || r.PortSells != port.GetNameExtra() || !strings.HasPrefix(r.PortSells, "Selling") {
		t.Errorf("port: %+v", r)
	}
}

// The turn is spent before the computer learns there is nothing there.
func TestSectorInfoEmptySectorStillCostsATurn(t *testing.T) {
	u := paperWorld(t)
	me := trader(t, u, "Scout", 1, 0)
	r, err := u.SectorInfo(me, emptySector(t, u))
	if err != nil {
		t.Fatal(err)
	}
	if r.Available || turns(me) != 999 {
		t.Errorf("report %+v, turns %d", r, turns(me))
	}
}

// A sector held by someone else's fighters reports nothing; your own don't
// block your view.
func TestSectorInfoBlockedByForeignFighters(t *testing.T) {
	u := paperWorld(t)
	sec, _ := tradingPortSector(t, u)
	if sec <= 10 {
		// garrisons can't stand in fed space; move the port out
		sec = emptySector(t, u)
		_, port := tradingPortSector(t, u)
		port.Sector = sec
	}
	me := trader(t, u, "Scout", 1, 0)
	rival := trader(t, u, "Rival", 1, 0)
	bg := garrison(t, u, rival, sec, 10, 0)

	if r, _ := u.SectorInfo(me, sec); r.Available || r.Port != "" {
		t.Errorf("rival's fighters should hide the sector: %+v", r)
	}
	if turns(me) != 999 {
		t.Errorf("blocked scan should still spend a turn, turns %d", turns(me))
	}

	// mines alone don't block
	bg.SetQuantity(FIGHTERS, 0)
	bg.SetQuantity(MINES, 5)
	if r, _ := u.SectorInfo(me, sec); !r.Available {
		t.Errorf("mines alone should not hide the sector: %+v", r)
	}

	// your own fighters don't block you
	u.Battlegroups.RemoveBattlegroup(bg)
	garrison(t, u, me, sec, 10, 0)
	if r, _ := u.SectorInfo(me, sec); !r.Available {
		t.Errorf("own fighters should not hide the sector: %+v", r)
	}
}

// Service ports aren't listed, as the original's special ports weren't.
func TestSectorInfoSkipsServicePorts(t *testing.T) {
	u := paperWorld(t)
	me := trader(t, u, "Scout", 1, 0)
	for _, p := range u.Ports.Ports {
		if p.IsService() && len(u.GetObjectsInSector(p.Sector, TYPE_PLANET)) == 0 {
			r, err := u.SectorInfo(me, p.Sector)
			if err != nil {
				t.Fatal(err)
			}
			if r.Available || r.Port != "" {
				t.Errorf("%s listed: %+v", p.Name, r)
			}
		}
	}
}

func TestSectorInfoRefusals(t *testing.T) {
	u := paperWorld(t)
	me := trader(t, u, "Scout", 1, 0)
	for _, sec := range []int{0, -1, len(u.Sectors)} {
		if _, err := u.SectorInfo(me, sec); err == nil {
			t.Errorf("sector %d accepted", sec)
		}
	}
	if turns(me) != 1000 {
		t.Errorf("invalid sector spent a turn: %d", turns(me))
	}
	me.SetQuantity(TURNS, 0)
	me.BankedTurns = 0
	if _, err := u.SectorInfo(me, 20); err == nil {
		t.Error("scan with no turns accepted")
	}
}

// A cloaked planet is rolled like any other look; the owner and an
// anti-cloak device see through it.
func TestSectorInfoRespectsPlanetCloaks(t *testing.T) {
	u := paperWorld(t)
	sec := emptySector(t, u)
	owner := trader(t, u, "Owner", 1, 0)
	pl := u.NewPlanet(owner.Id, sec, "Hidden")
	pl.SetQuantity(CLOAK, 20) // 95%
	me := trader(t, u, "Scout", 1, 0)

	// 800 looks: all hidden or under 700 hidden are both beyond 1 in 10^15
	me.SetQuantity(TURNS, 5000)
	hidden := 0
	for i := 0; i < 800; i++ {
		if r, _ := u.SectorInfo(me, sec); !r.Available {
			hidden++
		}
	}
	if hidden < 700 || hidden == 800 {
		t.Errorf("95%% cloak hid the planet %d times in 800", hidden)
	}

	for i := 0; i < 20; i++ {
		if r, _ := u.SectorInfo(owner, sec); !r.Available {
			t.Fatal("owner can't see own cloaked planet")
		}
	}
	me.SetQuantity(ANTICLOAK, 1)
	for i := 0; i < 20; i++ {
		if r, _ := u.SectorInfo(me, sec); !r.Available {
			t.Fatal("anti-cloak didn't see the planet")
		}
	}
}

func TestPortInfoReport(t *testing.T) {
	u := paperWorld(t)
	sec, port := tradingPortSector(t, u)
	me := trader(t, u, "Scout", 1, 0)
	me.SetQuantity(ORE, 7)

	r, err := u.PortInfo(me, sec)
	if err != nil {
		t.Fatal(err)
	}
	if turns(me) != 999 {
		t.Errorf("turns = %d, want one spent", turns(me))
	}
	if r.Name != port.Name || len(r.Rows) != len(port.Inventory) {
		t.Fatalf("report %+v", r)
	}
	for i, row := range r.Rows {
		cm := port.Inventory[i]
		if row.Name != cm.Name || row.Sell != cm.Sell || row.Units != ScaleUp(me, cm.Quantity) || row.InHolds != me.GetQuantity(cm.Name) {
			t.Errorf("row %d = %+v, port %+v", i, row, cm)
		}
	}
}

func TestPortInfoRefusals(t *testing.T) {
	u := paperWorld(t)
	me := trader(t, u, "Scout", 1, 0)
	if _, err := u.PortInfo(me, emptySector(t, u)); err == nil {
		t.Error("empty sector accepted")
	}
	for _, p := range u.Ports.Ports {
		if p.IsService() && u.tradingPortAt(p.Sector) == nil {
			if _, err := u.PortInfo(me, p.Sector); err == nil {
				t.Errorf("service port %s accepted", p.Name)
			}
		}
	}
	if _, err := u.PortInfo(me, 0); err == nil {
		t.Error("sector 0 accepted")
	}
	if turns(me) != 1000 {
		t.Errorf("refusal spent a turn: %d", turns(me))
	}
	sec, _ := tradingPortSector(t, u)
	me.SetQuantity(TURNS, 0)
	me.BankedTurns = 0
	if _, err := u.PortInfo(me, sec); err == nil {
		t.Error("scan with no turns accepted")
	}
}

func TestTradingPortsNamed(t *testing.T) {
	u := paperWorld(t)
	_, port := tradingPortSector(t, u)
	got := u.TradingPortsNamed(strings.ToLower(port.Name[:3]))
	found := false
	for _, m := range got {
		if !strings.Contains(strings.ToUpper(m.Name), strings.ToUpper(port.Name[:3])) {
			t.Errorf("%q doesn't match", m.Name)
		}
		if m.Name == port.Name && m.Sector == port.Sector {
			found = true
		}
	}
	if !found {
		t.Errorf("%q not found in %+v", port.Name, got)
	}
	if got := u.TradingPortsNamed("  "); got != nil {
		t.Errorf("blank matched %+v", got)
	}
	for _, p := range u.Ports.Ports {
		if p.IsService() {
			for _, m := range u.TradingPortsNamed(p.Name) {
				if m.Name == p.Name {
					t.Errorf("service port %s matched", p.Name)
				}
			}
		}
	}
}

// The Computer's [C] complete port report (complete_ports).

func TestCompletePortReportListsEveryTradingPort(t *testing.T) {
	u := paperWorld(t)
	me := trader(t, u, "Scout", 1, 0)
	before := turns(me)
	rows := u.CompletePortReport(me, "", 0, 0)

	want := 0
	for _, p := range u.Ports.Ports {
		if !p.IsService() {
			want++
		}
	}
	if len(rows) != want || want == 0 {
		t.Fatalf("%d rows, want %d trading ports", len(rows), want)
	}
	for i, row := range rows {
		if i > 0 && rows[i-1].Sector > row.Sector {
			t.Errorf("not in sector order at %d", i)
		}
		port := u.tradingPortAt(row.Sector)
		if port == nil || port.Name != row.Name {
			t.Fatalf("row %+v isn't a trading port", row)
		}
		for j, name := range listingGoods {
			g, cm := row.Goods[j], port.GetCommodity(name)
			if cm == nil {
				if g.Trades {
					t.Errorf("%s: %s listed but not traded", row.Name, name)
				}
				continue
			}
			if !g.Trades || g.Sell != cm.Sell || g.Price != cm.GetPrice() || g.Units != ScaleUp(me, cm.Quantity) {
				t.Errorf("%s %s = %+v, port %+v", row.Name, name, g, cm)
			}
		}
	}
	if turns(me) != before {
		t.Error("the complete port report should be free")
	}
}

func TestCompletePortReportFiltersBySoldGood(t *testing.T) {
	u := paperWorld(t)
	me := trader(t, u, "Scout", 1, 0)
	total := len(u.CompletePortReport(me, "", 0, 0))
	sum := 0
	for i, good := range listingGoods {
		rows := u.CompletePortReport(me, good, 0, 0)
		sum += len(rows)
		for _, row := range rows {
			if !row.Goods[i].Sell {
				t.Errorf("%s listed as selling %s: %+v", row.Name, good, row)
			}
		}
	}
	if sum < total {
		t.Errorf("filters found %d ports, unfiltered %d: a port sells nothing?", sum, total)
	}
}

func TestCompletePortReportSectorRange(t *testing.T) {
	u := paperWorld(t)
	me := trader(t, u, "Scout", 1, 0)
	all := u.CompletePortReport(me, "", 0, 0)
	mid := all[len(all)/2].Sector
	last := len(u.Sectors) - 1

	for _, row := range u.CompletePortReport(me, "", mid, 0) {
		if row.Sector < mid {
			t.Errorf("start %d listed sector %d", mid, row.Sector)
		}
	}
	for _, row := range u.CompletePortReport(me, "", 0, mid) {
		if row.Sector > mid {
			t.Errorf("end %d listed sector %d", mid, row.Sector)
		}
	}
	// end before start lists just the start sector
	if rows := u.CompletePortReport(me, "", mid, 1); len(rows) != 1 || rows[0].Sector != mid {
		t.Errorf("end < start: %+v", rows)
	}
	// out-of-range values clamp to the map, as the original did
	if got := u.CompletePortReport(me, "", -5, 99999); len(got) != len(all) {
		t.Errorf("clamped full range: %d rows, want %d", len(got), len(all))
	}
	if got := u.CompletePortReport(me, "", 99999, 0); len(got) > 1 || (len(got) == 1 && got[0].Sector != last) {
		t.Errorf("start past the end: %+v", got)
	}
}

// The report shows the stock as it stands now, as docking would.
func TestCompletePortReportRestocks(t *testing.T) {
	u := paperWorld(t)
	me := trader(t, u, "Scout", 1, 0)
	sec, port := tradingPortSector(t, u)
	var cm *Commodity
	for _, c := range port.Inventory {
		if c.Prod > 0 {
			cm = c
			break
		}
	}
	if cm == nil {
		t.Skip("port has no production")
	}
	cm.Quantity = 0
	cm.LastRestock = Now().Unix() - 86400
	rows := u.CompletePortReport(me, "", sec, sec)
	if len(rows) != 1 || cm.Quantity == 0 {
		t.Fatalf("no restock: rows %+v, quantity %d", rows, cm.Quantity)
	}
}
