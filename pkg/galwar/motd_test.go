package galwar

import (
	"path/filepath"
	"strings"
	"testing"
)

// The sysop's message of the day.

func motdWorld(t *testing.T) (*UniverseType, *Player, *Player) {
	t.Helper()
	u := NewUniverse()
	u.Generate(30)
	u.SeedDefaultConfig()
	u.SetConfig("admins", "Sysop@X.com")
	admin, err := u.RegisterPlayer("Warden", "sysop@x.com", "")
	if err != nil {
		t.Fatal(err)
	}
	player, err := u.RegisterPlayer("Trader", "trader@x.com", "")
	if err != nil {
		t.Fatal(err)
	}
	return u, admin, player
}

func TestMOTDSetAndClear(t *testing.T) {
	u, admin, _ := motdWorld(t)
	if got := u.MOTD(); got != nil {
		t.Fatalf("a fresh world has a message: %q", got)
	}
	if err := u.SetMOTD(admin, []string{"Server restart at 02:00 UTC.", "", "Have fun; trade well!"}, 100); err != nil {
		t.Fatal(err)
	}
	want := []string{"Server restart at 02:00 UTC.", "", "Have fun; trade well!"}
	if got := u.MOTD(); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("MOTD = %q, want %q (inner blank lines kept)", got, want)
	}
	last := u.Audit[len(u.Audit)-1]
	if last.Actor != "Warden" || last.Action != "motd" || !strings.Contains(last.Detail, "3 lines") {
		t.Errorf("not audited: %+v", last)
	}

	// replacing leaves one message, not two
	if err := u.SetMOTD(admin, []string{"New message."}, 200); err != nil {
		t.Fatal(err)
	}
	if got := u.MOTD(); len(got) != 1 || got[0] != "New message." {
		t.Errorf("after replacing: %q", got)
	}

	// no lines, or only blank ones, clears it
	for _, lines := range [][]string{nil, {"", "   ", "\t"}} {
		u.SetMOTD(admin, []string{"x"}, 300)
		if err := u.SetMOTD(admin, lines, 300); err != nil {
			t.Fatal(err)
		}
		if got := u.MOTD(); got != nil {
			t.Errorf("clearing with %q left %q", lines, got)
		}
	}
	if last := u.Audit[len(u.Audit)-1]; !strings.Contains(last.Detail, "cleared") {
		t.Errorf("clearing not audited: %+v", last)
	}
}

func TestMOTDOnlyAdmins(t *testing.T) {
	u, _, player := motdWorld(t)
	if err := u.SetMOTD(player, []string{"I am the sysop now"}, 1); err == nil {
		t.Error("a trader set the message of the day")
	}
	if err := u.SetMOTD(nil, []string{"x"}, 1); err == nil {
		t.Error("a nil player set the message of the day")
	}
	if u.MOTD() != nil {
		t.Errorf("message set anyway: %q", u.MOTD())
	}
}

func TestMOTDCleaning(t *testing.T) {
	got := CleanMOTD([]string{
		"", "  ", // leading blanks dropped
		"\x1b[31mRED\x1b[0m alert\a", // escape codes neutered, bell dropped
		"tab\there   ",               // tab to space, trailing space trimmed
		strings.Repeat("é", 100),     // cut to 78 characters, not bytes
		"", "",                       // trailing blanks dropped
	})
	want := []string{"[31mRED[0m alert", "tab here", strings.Repeat("é", MaxMOTDLineLen)}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("cleaned:\n%q\nwant:\n%q", got, want)
	}
	for _, l := range got {
		if strings.ContainsRune(l, 0x1b) {
			t.Errorf("escape character survived: %q", l)
		}
	}
}

func TestMOTDTooLong(t *testing.T) {
	u, admin, _ := motdWorld(t)
	lines := make([]string, MaxMOTDLines+1)
	for i := range lines {
		lines[i] = "line"
	}
	if err := u.SetMOTD(admin, lines, 1); err == nil {
		t.Error("an 11-line message was accepted")
	}
	if err := u.SetMOTD(admin, lines[:MaxMOTDLines], 1); err != nil {
		t.Errorf("a 10-line message was refused: %v", err)
	}
}

// The message lives in the settings, so it survives a restart.
func TestMOTDPersists(t *testing.T) {
	u, admin, _ := motdWorld(t)
	u.SetMOTD(admin, []string{"Welcome back;", "the galaxy missed you."}, 1)
	store, err := OpenStore(filepath.Join(t.TempDir(), "w.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.SaveUniverse(u.Snapshot()); err != nil {
		t.Fatal(err)
	}
	u2 := NewUniverse()
	if ok, err := store.LoadUniverse(u2); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if got := strings.Join(u2.MOTD(), "|"); got != "Welcome back;|the galaxy missed you." {
		t.Errorf("after reload: %q", got)
	}
}
