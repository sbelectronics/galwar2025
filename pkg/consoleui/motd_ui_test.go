package consoleui

import (
	"strings"
	"testing"

	"github.com/sbelectronics/galwar/pkg/galwar"
)

// The sysop's [M] screen and the message shown at login.

func motdUI(t *testing.T) (*galwar.UniverseType, *galwar.Player, *galwar.Player) {
	t.Helper()
	u := displayUniverse(t)
	u.SetConfig("admins", "sysop@x.com")
	return u, addShip(t, u, "Warden", "sysop@x.com", 1, 0), addShip(t, u, "Trader", "t@x.com", 1, 0)
}

func TestSysopSetsMOTD(t *testing.T) {
	u, admin, _ := motdUI(t)
	ui, term := session(t, u, admin,
		"m", "s",
		"Server maintenance tonight; back by 01:00.", // the ';' stays in the line
		"",
		"Good hunting!",
		".",
		"y",
		"q")
	ui.ExecuteSysop()
	term.wants(t, "There is no message of the day.", "End with a line holding only a period.",
		"Message from the sysop:", "Save this message (Y/N) ?", "Saved.")
	want := "Server maintenance tonight; back by 01:00.||Good hunting!"
	if got := strings.Join(u.MOTD(), "|"); got != want {
		t.Errorf("MOTD = %q, want %q", got, want)
	}
}

func TestSysopMOTDCancelAndClear(t *testing.T) {
	u, admin, _ := motdUI(t)
	u.SetMOTD(admin, []string{"Old news."}, 1)

	// N at the preview keeps the old message
	ui, term := session(t, u, admin, "m", "s", "Replacement", ".", "n", "q")
	ui.ExecuteSysop()
	term.wants(t, "Old news.", "The message is unchanged.")
	if got := u.MOTD(); len(got) != 1 || got[0] != "Old news." {
		t.Errorf("declined preview changed the message: %q", got)
	}

	// a period straight away types nothing: unchanged
	ui, term = session(t, u, admin, "m", "s", ".", "q")
	ui.ExecuteSysop()
	term.wants(t, "Nothing typed; the message is unchanged.")
	if u.MOTD() == nil {
		t.Error("an empty entry cleared the message")
	}

	// Q leaves it alone
	ui, _ = session(t, u, admin, "m", "q", "q")
	ui.ExecuteSysop()
	if u.MOTD() == nil {
		t.Error("Q cleared the message")
	}

	// C, confirmed, clears it
	ui, term = session(t, u, admin, "m", "c", "y", "q")
	ui.ExecuteSysop()
	term.wants(t, "The message of the day is cleared.")
	if got := u.MOTD(); got != nil {
		t.Errorf("not cleared: %q", got)
	}
}

// Typing past the limit is refused line by line until the period.
func TestSysopMOTDLineLimit(t *testing.T) {
	u, admin, _ := motdUI(t)
	in := []string{"m", "s"}
	for i := 0; i < galwar.MaxMOTDLines+2; i++ {
		in = append(in, "line")
	}
	in = append(in, ".", "y", "q")
	ui, term := session(t, u, admin, in...)
	ui.ExecuteSysop()
	if n := strings.Count(term.text(), "That's the most lines a message can have"); n != 2 {
		t.Errorf("want 2 refusals for 2 extra lines, got %d", n)
	}
	if got := len(u.MOTD()); got != galwar.MaxMOTDLines {
		t.Errorf("saved %d lines, want %d", got, galwar.MaxMOTDLines)
	}
}

func TestMOTDSysopHelp(t *testing.T) {
	u, admin, trader := motdUI(t)
	ui, term := session(t, u, admin, "?", "q")
	ui.ExecuteSysop()
	term.wants(t, "[M] Message of the day")

	// the menu is still closed to traders
	ui, term = session(t, u, trader, "m")
	ui.ExecuteSysop()
	term.wants(t, "Access denied.")
}

func TestMOTDShownAtLogin(t *testing.T) {
	u, admin, trader := motdUI(t)

	// no message, no header
	term := feed()
	SessionStart(u, term, trader)
	if strings.Contains(term.text(), "Message from the sysop") {
		t.Error("a header was shown with no message")
	}

	u.SetMOTD(admin, []string{"Double turns this weekend!"}, 1)
	u.AddNews(trader.Id, galwar.Now().Unix(), "Your planet grew.")
	term = feed()
	if !SessionStart(u, term, trader) {
		t.Fatal("a live trader was turned away")
	}
	term.wants(t, "Message from the sysop:", "  Double turns this weekend!", "While you were away:", "Your planet grew.")
	out := term.text()
	if strings.Index(out, "Message from the sysop") > strings.Index(out, "While you were away") {
		t.Errorf("the message should come before the news:\n%s", out)
	}
}

// Even a player turned away for dying today reads the message.
func TestMOTDShownToTheDead(t *testing.T) {
	u, admin, trader := motdUI(t)
	u.SetMOTD(admin, []string{"Read me."}, 1)
	u.KillPlayer(trader, galwar.Now().Unix())
	term := feed()
	if SessionStart(u, term, trader) {
		t.Fatal("a player killed today was let in")
	}
	term.wants(t, "Message from the sysop:", "Read me.")
}
