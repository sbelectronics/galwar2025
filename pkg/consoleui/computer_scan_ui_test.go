package consoleui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/sbelectronics/galwar/pkg/galwar"
)

// The Computer's [A] sector finder, [I] sector information and [D] port
// information, as COMPUTER.PAS printed them.

func firstTradingPort(t *testing.T, u *galwar.UniverseType) *galwar.Port {
	t.Helper()
	for _, p := range u.Ports.Ports {
		if !p.IsService() {
			return p
		}
	}
	t.Fatal("no trading port")
	return nil
}

func TestComputerHelpListsScans(t *testing.T) {
	u := displayUniverse(t)
	p := addShip(t, u, "Reader", "r@x.com", 1, 0)
	ui, term := session(t, u, p, "?", "q")
	ui.ExecuteComputer()
	term.wants(t, "[A] Sector finder", "[I] Sector information (1 turn)", "[D] Port information (1 turn)", "[N] Newspaper", "[Q] Quit the computer")
}

func TestSectorFinderShowsPath(t *testing.T) {
	u := displayUniverse(t)
	p := addShip(t, u, "Nav", "n@x.com", 1, 0)
	target := len(u.Sectors) - 1
	path := u.ShortestPathTo(1, target)
	var parts []string
	for _, s := range path {
		parts = append(parts, fmt.Sprint(s))
	}
	before := p.GetQuantity(galwar.TURNS)

	ui, term := session(t, u, p, "a", fmt.Sprint(target), "q")
	ui.ExecuteComputer()
	term.wants(t, "<Sector finder>",
		fmt.Sprintf("The shortest path from sector 1 to sector %d is:", target),
		" "+strings.Join(parts, " - "))
	if p.GetQuantity(galwar.TURNS) != before || p.Sector != 1 {
		t.Error("the sector finder should be free and shouldn't move the ship")
	}
	if ui.input != "" {
		t.Errorf("finder queued a course: %q", ui.input)
	}
}

func TestSectorFinderRefusals(t *testing.T) {
	u := displayUniverse(t)
	p := addShip(t, u, "Nav", "n@x.com", 5, 0)
	ui, term := session(t, u, p, "a", "0", "a", "", "a", "99999", "a", "5", "q")
	ui.ExecuteComputer()
	term.wants(t, "<Abort>", "Invalid sector number!", "You are in that sector!")
	if strings.Count(term.text(), "<Abort>") != 2 {
		t.Errorf("0 and Enter should both abort:\n%s", term.text())
	}
}

func TestSectorInfoUI(t *testing.T) {
	u := displayUniverse(t)
	port := firstTradingPort(t, u)
	owner := addShip(t, u, "Owner", "o@x.com", 1, 0)
	u.NewPlanet(owner.Id, port.Sector, "Tatooine")
	p := addShip(t, u, "Scout", "s@x.com", 1, 0)
	before := p.GetQuantity(galwar.TURNS)

	ui, term := session(t, u, p, "i", fmt.Sprint(port.Sector), "q")
	ui.ExecuteComputer()
	term.wants(t, "<Sector info>", "Get info on what sector ? ",
		"It'll take one turn to gather the info. One turn deducted.",
		"Planet: Tatooine",
		"Port: "+port.Name+", "+port.GetNameExtra())
	if got := p.GetQuantity(galwar.TURNS); got != before-1 {
		t.Errorf("turns %d, want %d", got, before-1)
	}
}

func TestSectorInfoUINothingAndAbort(t *testing.T) {
	u := displayUniverse(t)
	p := addShip(t, u, "Scout", "s@x.com", 1, 0)
	empty := 0
	for s := 11; s < len(u.Sectors) && empty == 0; s++ {
		if len(u.GetObjectsInSector(s, "")) == 0 {
			empty = s
		}
	}
	if empty == 0 {
		t.Skip("no empty sector")
	}
	before := p.GetQuantity(galwar.TURNS)
	ui, term := session(t, u, p, "i", "0", "i", "99999", "i", fmt.Sprint(empty), "q")
	ui.ExecuteComputer()
	term.wants(t, "<abort>", "Invalid sector number !", "No information available.")
	if got := p.GetQuantity(galwar.TURNS); got != before-1 {
		t.Errorf("turns %d, want only the empty-sector scan charged (%d)", got, before-1)
	}
}

func TestSectorInfoUINoTurns(t *testing.T) {
	u := displayUniverse(t)
	p := addShip(t, u, "Scout", "s@x.com", 1, 0)
	p.SetQuantity(galwar.TURNS, 0)
	p.BankedTurns = 0
	ui, term := session(t, u, p, "i", "20", "q")
	ui.ExecuteComputer()
	term.wants(t, "turns left")
	term.rejects(t, "One turn deducted")
}

func TestPortInfoUIBySector(t *testing.T) {
	u := displayUniverse(t)
	port := firstTradingPort(t, u)
	p := addShip(t, u, "Scout", "s@x.com", 1, 0)
	before := p.GetQuantity(galwar.TURNS)

	ui, term := session(t, u, p, "d", fmt.Sprint(port.Sector), "q")
	ui.ExecuteComputer()
	term.wants(t, "<Port Information>", "One turn deducted.",
		"Commerce report for "+port.Name+":",
		" Items     Status    # units  In holds")
	for _, cm := range port.Inventory {
		status := "Buying"
		if cm.Sell {
			status = "Selling"
		}
		term.wants(t, fmt.Sprintf("%-10s %-9s", cm.Name, status))
	}
	term.rejects(t, "Price")
	if got := p.GetQuantity(galwar.TURNS); got != before-1 {
		t.Errorf("turns %d, want %d", got, before-1)
	}
}

// By name: each match is offered Y/N, as getportnum did.
func TestPortInfoUIByName(t *testing.T) {
	u := displayUniverse(t)
	port := firstTradingPort(t, u)
	p := addShip(t, u, "Scout", "s@x.com", 1, 0)
	matches := u.TradingPortsNamed(port.Name)
	// decline every match before ours, accept ours
	lines := []string{"d", port.Name}
	for _, m := range matches {
		if m.Name == port.Name && m.Sector == port.Sector {
			lines = append(lines, "y")
			break
		}
		lines = append(lines, "n")
	}
	lines = append(lines, "q")

	ui, term := session(t, u, p, lines...)
	ui.ExecuteComputer()
	term.wants(t, port.Name+" (Y/N/Q) ? ", "Commerce report for "+port.Name+":")
}

// Q stops a by-name search, which can otherwise offer hundreds of ports.
func TestPortInfoUIByNameAbort(t *testing.T) {
	u := displayUniverse(t)
	port := firstTradingPort(t, u)
	p := addShip(t, u, "Scout", "s@x.com", 1, 0)
	before := p.GetQuantity(galwar.TURNS)

	ui, term := session(t, u, p, "d", port.Name, "q", "q")
	ui.ExecuteComputer()
	term.wants(t, port.Name+" (Y/N/Q) ? ", "<Abort>")
	term.rejects(t, "Commerce report", "NOT FOUND")
	if strings.Count(term.text(), "(Y/N/Q) ? ") != 1 {
		t.Errorf("Q should stop the offers:\n%s", term.text())
	}
	if p.GetQuantity(galwar.TURNS) != before {
		t.Error("an aborted search spent a turn")
	}
}

func TestPortInfoUIRefusals(t *testing.T) {
	u := displayUniverse(t)
	p := addShip(t, u, "Scout", "s@x.com", 1, 0)
	empty := 0
	for s := 11; s < len(u.Sectors) && empty == 0; s++ {
		if len(u.GetObjectsInSector(s, galwar.TYPE_PORT)) == 0 {
			empty = s
		}
	}
	before := p.GetQuantity(galwar.TURNS)
	ui, term := session(t, u, p, "d", "zzzzqqq", "d", fmt.Sprint(empty), "d", "", "q")
	ui.ExecuteComputer()
	term.wants(t, "NOT FOUND", "There is no trading port in that sector!")
	if got := p.GetQuantity(galwar.TURNS); got != before {
		t.Errorf("a refused port report spent a turn: %d, want %d", got, before)
	}
}

func TestCompletePortReportUI(t *testing.T) {
	u := displayUniverse(t)
	port := firstTradingPort(t, u)
	p := addShip(t, u, "Scout", "s@x.com", 1, 0)
	before := p.GetQuantity(galwar.TURNS)

	ui, term := session(t, u, p, "c", "", "", "", "q")
	ui.ExecuteComputer()
	term.wants(t, "<Complete port report>",
		"Find ports selling [1]-Equipment, [2]-Organics, or [3]-Ore (ENTER = ANY) ? ",
		"Start at what sector? (Enter)=FIRST: ", "End at what sector? (Enter)=LAST: ",
		"Sector  Port name             Price   Ore      Price   Org      Price   Eqp",
		"------  --------------------  ------- -------  ------- -------  ------- -------",
		fmt.Sprintf("%6d  %-20s  ", port.Sector, port.Name))
	for _, cm := range port.Inventory {
		flag := "B"
		if cm.Sell {
			flag = "S"
		}
		term.wants(t, fmt.Sprintf("%s %5.2f %7d", flag, cm.GetPrice(), galwar.ScaleUp(p, cm.Quantity)))
	}
	if p.GetQuantity(galwar.TURNS) != before {
		t.Error("[C] should be free")
	}
}

func TestCompletePortReportUIFilterAndRange(t *testing.T) {
	u := displayUniverse(t)
	port := firstTradingPort(t, u)
	var sold string
	for _, cm := range port.Inventory {
		if cm.Sell {
			sold = cm.Name
		}
	}
	key := map[string]string{galwar.EQUIPMENT: "1", galwar.ORGANICS: "2", galwar.ORE: "3"}[sold]
	p := addShip(t, u, "Scout", "s@x.com", 1, 0)
	sec := fmt.Sprint(port.Sector)

	ui, term := session(t, u, p, "c", key, sec, sec, "q")
	ui.ExecuteComputer()
	term.wants(t, fmt.Sprintf("%6d  %-20s", port.Sector, port.Name))
	if n := strings.Count(term.text(), "\n"+fmt.Sprintf("%6d  ", port.Sector)); n != 1 {
		t.Errorf("want exactly the one port, got %d rows", n)
	}

	// a filter the port doesn't match leaves the range empty
	other := map[string]string{"1": "2", "2": "3", "3": "1"}[key]
	ui, term = session(t, u, p, "c", other, sec, sec, "q")
	ui.ExecuteComputer()
	term.wants(t, "No ports found.")
}

func TestCompletePortReportUIAbort(t *testing.T) {
	u := displayUniverse(t)
	p := addShip(t, u, "Scout", "s@x.com", 1, 0)
	for _, lines := range [][]string{{"c", "q", "q"}, {"c", "", "q", "q"}, {"c", "", "", "q", "q"}} {
		ui, term := session(t, u, p, lines...)
		ui.ExecuteComputer()
		term.wants(t, "<Abort>")
		term.rejects(t, "Port name")
	}
}

// 23 ports to a page, then [C]ontinue, [S]top.
func TestCompletePortReportUIPages(t *testing.T) {
	u := displayUniverse(t)
	p := addShip(t, u, "Scout", "s@x.com", 1, 0)
	tmpl := firstTradingPort(t, u)
	for i := 0; i < 30; i++ {
		port := &galwar.Port{Goods: galwar.TradingPort}
		port.Name, port.Sector = fmt.Sprintf("Extra %d", i), tmpl.Sector
		for _, cm := range tmpl.Inventory {
			dup := *cm
			port.Inventory = append(port.Inventory, &dup)
		}
		u.Ports.Ports = append(u.Ports.Ports, port)
	}
	var total int
	u.Do(func() { total = len(u.CompletePortReport(p, "", 0, 0)) })

	ui, term := session(t, u, p, "c", "", "", "", "s", "q")
	ui.ExecuteComputer()
	if n := strings.Count(term.text(), "[C]ontinue, [S]top ? "); n != 1 {
		t.Errorf("%d page prompts before stopping, want 1", n)
	}
	rows := strings.Count(term.text(), "  Extra ") + strings.Count(term.text(), "  "+tmpl.Name)
	if rows != newspaperPage {
		t.Errorf("stopped after %d rows, want %d", rows, newspaperPage)
	}

	ui, term = session(t, u, p, "c", "", "", "", "", "", "", "q")
	ui.ExecuteComputer()
	if want := (total - 1) / newspaperPage; strings.Count(term.text(), "[C]ontinue, [S]top ? ") != want {
		t.Errorf("want %d page prompts for %d ports:\n%s", want, total, term.text())
	}
	term.wants(t, "Extra 29")
}
