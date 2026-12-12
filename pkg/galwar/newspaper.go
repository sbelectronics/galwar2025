package galwar

import (
	"fmt"
	"strings"
	"time"
	"unicode"
)

// The galactic newspaper - the original's log.gw, written by add_log
// (TWLIB1.PAS:1136) and read from the Computer's [N] (displayLog,
// COMPUTER.PAS:300). Unlike the per-player news (news.go), everyone reads the
// same paper. Its format is the original's: a section heading flush left
// ("Moving the Cabal"), then the section's events indented four spaces
// ("    Kirk attacked Khan"). Nightly maintenance trims it to the last
// newspaper_lines lines (trim_log, MAINT1.PAS:461 - 75 lines) before writing
// the night's sections.
//
// Deviations, deliberate:
//   - No logon lines. The original headed each caller's events with "X logged
//     on."; on an always-on web game that would tell an attacker when a rival
//     is at the keyboard. Daytime events go under a dated "Trader activity"
//     heading instead.
//   - Many traders play at once, so each event's lines are written together
//     in one actor step and never interleave with another trader's.
//   - A trimmed paper keeps the heading of the section it was cut into, so
//     the top line is never an orphaned "Lost a total of ..." line.

// PaperLine is one line of the newspaper, exactly as printed.
type PaperLine struct {
	At   int64
	Text string
}

// paperIndent is the original's detail-line indent.
const paperIndent = "    "

// maxPaperLines bounds the paper between nightly trims. The original grew
// without limit during the day; a busy server shouldn't.
const maxPaperLines = 2000

// IsHeading reports whether a paper line is a section heading (the original
// colored these green: length > 2 and not starting with a space).
func (l *PaperLine) IsHeading() bool {
	return len(l.Text) > 2 && l.Text[0] != ' '
}

// Newspaper returns a copy of the paper's lines, oldest first.
func (u *UniverseType) Newspaper() []PaperLine {
	out := make([]PaperLine, len(u.Paper))
	for i, l := range u.Paper {
		out[i] = *l
	}
	return out
}

// writePaper appends one line, enforcing maxPaperLines.
func (u *UniverseType) writePaper(now int64, text string) {
	u.Paper = append(u.Paper, &PaperLine{At: now, Text: text})
	if len(u.Paper) > maxPaperLines {
		u.Paper = trimPaperTo(u.Paper, maxPaperLines)
	}
	u.MarkDirty()
}

// Headline writes a section heading now and makes it the open section, so
// the events that follow belong to it. Used where the original wrote its
// heading unconditionally ("Moving the Cabal").
func (u *UniverseType) Headline(now int64, heading string) {
	u.writePaper(now, heading)
	u.paperSection = heading
	u.paperSectionWritten = true
}

// openSection opens a section whose heading is written only if an event
// follows - the original's "Sector Re-builders at work." appeared only on a
// night something was relinked.
func (u *UniverseType) openSection(heading string) {
	u.paperSection = heading
	u.paperSectionWritten = false
}

// closeSection ends the open section; later events go under the day's
// trader heading.
func (u *UniverseType) closeSection() {
	u.paperSection = ""
	u.paperSectionWritten = false
}

// traderHeading is the daytime section heading for the UTC day of now.
func traderHeading(now int64) string {
	return "Trader activity, " + time.Unix(now, 0).UTC().Format("Monday, January 2")
}

// lastHeading returns the most recent heading in the paper, or "".
func (u *UniverseType) lastHeading() string {
	for i := len(u.Paper) - 1; i >= 0; i-- {
		if u.Paper[i].IsHeading() {
			return u.Paper[i].Text
		}
	}
	return ""
}

// Report writes one event line under the open section - or, outside
// maintenance, under today's trader heading, writing that heading first if
// it isn't already the paper's latest.
func (u *UniverseType) Report(now int64, format string, args ...any) {
	switch {
	case u.paperSection != "":
		if !u.paperSectionWritten {
			u.writePaper(now, u.paperSection)
			u.paperSectionWritten = true
		}
	default:
		if h := traderHeading(now); u.lastHeading() != h {
			u.writePaper(now, h)
		}
	}
	u.writePaper(now, paperIndent+fmt.Sprintf(format, args...))
}

// reportDestroyed writes "X was destroyed!" once per death. Call it at the
// point in an event's story where the original logged the death; KillPlayer
// writes it for any death not already reported.
func (u *UniverseType) reportDestroyed(p *Player, now int64) {
	if u.deathReported == nil {
		u.deathReported = map[PlayerId]bool{}
	}
	if u.deathReported[p.Id] {
		return
	}
	u.deathReported[p.Id] = true
	u.Report(now, "%s was destroyed!", p.GetName())
}

// trimPaper is trim_log: keep the last newspaper_lines lines (default 75, as
// in the original; <= 0 keeps everything up to maxPaperLines).
func (u *UniverseType) trimPaper() {
	keep := u.ConfigInt("newspaper_lines", 75)
	if keep <= 0 || len(u.Paper) <= keep {
		return
	}
	u.Paper = trimPaperTo(u.Paper, keep)
	u.MarkDirty()
}

// trimPaperTo keeps the last keep lines. If the cut lands inside a section,
// that section's heading is kept on top (one line over keep) so the
// surviving events still say what they were part of.
func trimPaperTo(paper []*PaperLine, keep int) []*PaperLine {
	if len(paper) <= keep {
		return paper
	}
	cut := len(paper) - keep
	kept := append([]*PaperLine(nil), paper[cut:]...)
	if !kept[0].IsHeading() {
		for i := cut - 1; i >= 0; i-- {
			if paper[i].IsHeading() {
				kept = append([]*PaperLine{paper[i]}, kept...)
				break
			}
		}
	}
	return kept
}

// renameInPaper rewrites a player's old handle in the paper - a sysop rename
// (ForceRename) is for a handle that shouldn't be shown, and the paper is
// public. Only whole-word matches are replaced.
func (u *UniverseType) renameInPaper(old, renamed string) {
	if old == "" || old == renamed {
		return
	}
	changed := false
	for _, l := range u.Paper {
		if t := replaceWord(l.Text, old, renamed); t != l.Text {
			l.Text = t
			changed = true
		}
	}
	if changed {
		u.MarkDirty()
	}
}

// replaceWord replaces each occurrence of word in s that isn't part of a
// longer word.
func replaceWord(s, word, with string) string {
	var b strings.Builder
	for {
		i := strings.Index(s, word)
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		end := i + len(word)
		before := i == 0 || !isWordRune(lastRune(s[:i]))
		after := end == len(s) || !isWordRune([]rune(s[end:])[0])
		b.WriteString(s[:i])
		if before && after {
			b.WriteString(with)
		} else {
			b.WriteString(word)
		}
		s = s[end:]
	}
}

func lastRune(s string) rune {
	r := []rune(s)
	return r[len(r)-1]
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}

// factionTroops is how the original named a faction's fighters in the paper
// ("1500 cabal fighters attacked Kirk!").
func factionTroops(faction *Player) string {
	switch faction.GoogleSub {
	case "npc:cabal":
		return "cabal"
	case "npc:renegades":
		return "renegade"
	case "npc:federation":
		return "federation"
	}
	return strings.ToLower(strings.TrimPrefix(faction.GetName(), "The "))
}

// reportFactionStrengths is DisplayExpectedRegen (MAINT2.PAS:1339-1379), written at
// the end of each night: every faction's fighters - on its planets and in its
// sector forces - and its planets' daily fighter production.
func (u *UniverseType) reportFactionStrengths(now int64) {
	type strength struct{ fighters, prod int }
	tally := func(kind string) strength {
		var s strength
		f := u.Players.GetBySub("npc:" + kind)
		if f == nil {
			return s
		}
		for _, pl := range u.Planets.Planets {
			if pl.Owner == f.Id {
				s.fighters += pl.GetQuantity(FIGHTERS)
				if c := pl.GetCommodity(FIGHTERS); c != nil {
					s.prod += c.Prod
				}
			}
		}
		for _, bg := range u.Battlegroups.Battlegroups {
			if bg.Owner == f.Id {
				s.fighters += bg.GetQuantity(FIGHTERS)
			}
		}
		return s
	}
	fed, cabal, ren := tally("federation"), tally("cabal"), tally("renegades")
	u.Headline(now, "Calculating Cabal/Fed/Renegade strengths:")
	u.Report(now, "Federation Fighters = %d, daily production = %d", fed.fighters, fed.prod)
	u.Report(now, "Cabal Fighters = %d, daily production = %d", cabal.fighters, cabal.prod)
	u.Report(now, "Renegade Fighters = %d, daily production = %d", ren.fighters, ren.prod)
	u.closeSection()
}
