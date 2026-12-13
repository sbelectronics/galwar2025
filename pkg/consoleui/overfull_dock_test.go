package consoleui

import (
	"strings"
	"testing"

	"github.com/sbelectronics/galwar/pkg/galwar"
)

// A ship carrying more cargo than holds - after a mine blast, or a sysop's
// holds cut like Terminator's on production - docks without the buy prompt
// offering a negative default or trapping the player in a loop.
func TestDockWithMoreCargoThanHolds(t *testing.T) {
	u := displayUniverse(t)
	var port *galwar.Port
	for _, p := range u.Ports.Ports {
		if !p.IsService() {
			port = p
			break
		}
	}
	p := addShip(t, u, "Overfull", "o@x.com", port.Sector, 1000000)
	p.SetQuantity(galwar.HOLDS, 100)
	// overfill with whatever the port sells, so selling can't clear room
	var sold string
	for _, cm := range port.Inventory {
		if cm.Sell {
			sold = cm.Name
		}
	}
	p.SetQuantity(sold, 500)
	if p.GetFreeHolds() >= 0 {
		t.Fatalf("setup: free holds %d, want negative", p.GetFreeHolds())
	}

	in := []string{"p"}
	for i := 0; i < 10; i++ {
		in = append(in, "") // Enter at every prompt
	}
	ui, term := session(t, u, p, in...)
	ui.ExecuteCommand()
	out := term.text()
	if strings.Contains(out, "negative quantity") || strings.Contains(out, "[-") {
		t.Errorf("negative default offered:\n%s", out)
	}
	if strings.Contains(out, "don't have enough free holds") {
		t.Errorf("Enter at the buy prompt was refused:\n%s", out)
	}
	if n := strings.Count(out, "do you want to buy"); n != 1 {
		t.Errorf("the buy prompt came %d times; want once, then move on:\n%s", n, out)
	}
	if got := p.GetQuantity(sold); got != 500 {
		t.Errorf("cargo changed to %d", got)
	}
}
