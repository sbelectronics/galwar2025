package consoleui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/sbelectronics/galwar/pkg/galwar"
)

// The Computer's [N] reads the paper as displayLog did: everything, oldest
// first, headings green and events white, 23 lines to a page.

func writePaper(u *galwar.UniverseType, events int) {
	now := galwar.Now().Unix()
	for i := 1; i <= events; i++ {
		u.Report(now, "event %d", i)
	}
}

func TestNewspaperShowsThePaper(t *testing.T) {
	u := displayUniverse(t)
	p := addShip(t, u, "Reader", "r@x.com", 20, 0)
	writePaper(u, 3)
	paper := u.Newspaper()

	ui, term := session(t, u, p, "n", "q")
	ui.ExecuteComputer()
	term.wants(t, "<Display Newspaper>", paper[0].Text, "    event 1", "    event 3")
	term.rejects(t, "[C]ontinue")
	raw := term.raw()
	if !strings.Contains(raw, Green+paper[0].Text) {
		t.Errorf("heading not green: %q", raw)
	}
	if !strings.Contains(raw, White+"    event 2") {
		t.Errorf("event not white: %q", raw)
	}
}

// The latest section is on top; each section keeps its heading and the order
// of its own events.
func TestNewspaperNewestSectionFirst(t *testing.T) {
	line := func(texts ...string) (out []galwar.PaperLine) {
		for _, s := range texts {
			out = append(out, galwar.PaperLine{Text: s})
		}
		return
	}
	text := func(p []galwar.PaperLine) string {
		var s []string
		for _, l := range p {
			s = append(s, l.Text)
		}
		return strings.Join(s, "|")
	}
	got := text(newestSectionsFirst(line(
		"    orphan 1", "    orphan 2", // a trim can't leave these, but old data might
		"Monday", "    a", "    b",
		"Moving the Cabal",
		"Tuesday", "    c", "    d", "    e")))
	want := "Tuesday|    c|    d|    e|Moving the Cabal|Monday|    a|    b|    orphan 1|    orphan 2"
	if got != want {
		t.Errorf("order:\n%s\nwant:\n%s", got, want)
	}
	if got := text(newestSectionsFirst(line("Only", "    x"))); got != "Only|    x" {
		t.Errorf("one section: %s", got)
	}
	if got := newestSectionsFirst(nil); len(got) != 0 {
		t.Errorf("empty paper: %v", got)
	}

	// on screen: tonight's report above this afternoon's fight
	u := displayUniverse(t)
	p := addShip(t, u, "Reader", "r@x.com", 20, 0)
	now := galwar.Now().Unix()
	u.Report(now, "Kirk attacked Khan")
	u.Report(now, "Khan was destroyed!")
	u.Headline(now, "Moving the Cabal")
	u.Report(now, "All cabal are inactive")
	ui, term := session(t, u, p)
	ui.ShowNewspaper()
	out := term.text()
	order := []string{"Moving the Cabal", "All cabal are inactive", "Trader activity", "Kirk attacked Khan", "Khan was destroyed!"}
	at := -1
	for _, s := range order {
		i := strings.Index(out, s)
		if i <= at {
			t.Fatalf("%q out of order in:\n%s", s, out)
		}
		at = i
	}
}

func TestNewspaperPages(t *testing.T) {
	u := displayUniverse(t)
	p := addShip(t, u, "Reader", "r@x.com", 20, 0)
	writePaper(u, 49) // heading + 49 = 50 lines: pages after 23 and 46

	ui, term := session(t, u, p, "c", "c")
	ui.ShowNewspaper()
	if n := strings.Count(term.text(), "[C]ontinue,[S]top ?"); n != 2 {
		t.Errorf("%d page prompts for 50 lines; want 2", n)
	}
	term.wants(t, "    event 22", "[C]ontinue", "    event 23", "    event 45", "[C]ontinue", "    event 49")

	// S stops at the first page
	ui, term = session(t, u, p, "s")
	ui.ShowNewspaper()
	term.wants(t, "    event 22")
	term.rejects(t, "    event 23")

	// exactly one page needs no prompt
	u2 := displayUniverse(t)
	writePaper(u2, 22) // 23 lines
	ui, term = session(t, u2, p)
	ui.ShowNewspaper()
	term.wants(t, "    event 22")
	term.rejects(t, "[C]ontinue")
}

// A dropped connection at the prompt ends the listing.
func TestNewspaperStopsWhenTheSessionEnds(t *testing.T) {
	u := displayUniverse(t)
	p := addShip(t, u, "Reader", "r@x.com", 20, 0)
	writePaper(u, 60)
	ui, term := session(t, u, p) // no input: the session ends at the prompt
	ui.ShowNewspaper()
	term.rejects(t, "    event 30")
}

func TestNewspaperEmpty(t *testing.T) {
	u := displayUniverse(t)
	p := addShip(t, u, "Reader", "r@x.com", 20, 0)
	ui, term := session(t, u, p)
	ui.ShowNewspaper()
	term.wants(t, "<Display Newspaper>", "the paper is empty")
}

func TestComputerHelpListsTheNewspaper(t *testing.T) {
	u := displayUniverse(t)
	p := addShip(t, u, "Reader", "r@x.com", 20, 0)
	ui, term := session(t, u, p, "?", "q")
	ui.ExecuteComputer()
	term.wants(t, "[N] Newspaper")
}

// A real event reaches the reader: a fight in the galaxy shows in the paper.
func TestNewspaperReportsAFight(t *testing.T) {
	u := displayUniverse(t)
	a := addShip(t, u, "Kirk", "k@x.com", 20, 0)
	d := addShip(t, u, "Khan", "kh@x.com", 20, 0)
	now := galwar.Now()
	u.TouchLastSeen(a, now.Unix())
	u.TouchLastSeen(d, now.Unix())
	a.SetQuantity(galwar.FIGHTERS, 5000)
	d.SetQuantity(galwar.FIGHTERS, 0)
	if _, err := u.AttackPlayer(a, d.Id, 10); err != nil {
		t.Fatal(err)
	}
	ui, term := session(t, u, a, "n", "q")
	ui.ExecuteComputer()
	term.wants(t, "    Kirk attacked Khan", "    Khan was destroyed!")
}

// The guide's promise matches the default trim.
func TestGuideNewspaperAccurate(t *testing.T) {
	u := displayUniverse(t)
	var computer string
	for _, s := range guideSections {
		if s.title == "The Computer" {
			computer = s.body
		}
	}
	want := fmt.Sprintf("keeps the last %d\n      lines", u.ConfigInt("newspaper_lines", -1))
	if !strings.Contains(computer, "[N] Newspaper") || !strings.Contains(computer, want) {
		t.Errorf("guide's Computer section doesn't describe the paper (%q):\n%s", want, computer)
	}
}
