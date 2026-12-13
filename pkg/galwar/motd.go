package galwar

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The message of the day: one sysop-written announcement every player sees
// as they log in. It is kept in the "motd" setting (lines joined by "\n"), so
// it persists with the world and needs no table of its own. An empty setting
// means no message.

const (
	motdKey = "motd"
	// MaxMOTDLines and MaxMOTDLineLen keep the message to one screen on an
	// 80-column terminal.
	MaxMOTDLines   = 10
	MaxMOTDLineLen = 78
)

// MOTD returns the message of the day, one string per line; nil if none.
func (u *UniverseType) MOTD() []string {
	s := u.ConfigString(motdKey, "")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// SetMOTD replaces the message of the day. Only an admin may set it. Each
// line is cleaned of control characters (so the text can't carry terminal
// escape codes), trimmed of trailing space and cut to MaxMOTDLineLen
// characters; blank lines at either end are dropped, and more than
// MaxMOTDLines is refused. No lines, or only blank ones, clears the message.
// Every change goes in the audit log.
func (u *UniverseType) SetMOTD(admin *Player, lines []string, now int64) error {
	if admin == nil || !u.IsAdmin(admin) {
		return NewGameError(ErrNotOwner, "Only a sysop may set the message of the day.")
	}
	clean := CleanMOTD(lines)
	if len(clean) > MaxMOTDLines {
		return NewGameError(ErrUnknown, fmt.Sprintf("The message can be at most %d lines.", MaxMOTDLines))
	}
	if len(clean) == 0 {
		u.SetConfig(motdKey, "")
		u.AddAudit(now, admin.GetName(), "motd", "cleared the message of the day")
		return nil
	}
	u.SetConfig(motdKey, strings.Join(clean, "\n"))
	u.AddAudit(now, admin.GetName(), "motd", fmt.Sprintf("set the message of the day (%d lines): %q", len(clean), clean[0]))
	return nil
}

// CleanMOTD is the message as it will be stored and shown: each line cleaned
// (cleanMOTDLine), with blank lines at either end dropped. Pure, so the sysop
// screen can preview it.
func CleanMOTD(lines []string) []string {
	clean := make([]string, 0, len(lines))
	for _, l := range lines {
		clean = append(clean, cleanMOTDLine(l))
	}
	for len(clean) > 0 && clean[0] == "" {
		clean = clean[1:]
	}
	for len(clean) > 0 && clean[len(clean)-1] == "" {
		clean = clean[:len(clean)-1]
	}
	return clean
}

// cleanMOTDLine drops control characters (ESC included, which neuters any
// ANSI sequence), turns tabs into spaces, trims trailing space, and cuts the
// line to MaxMOTDLineLen characters.
func cleanMOTDLine(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\t':
			b.WriteByte(' ')
		case r == utf8.RuneError, unicode.IsControl(r):
			// dropped
		default:
			b.WriteRune(r)
		}
	}
	out := strings.TrimRightFunc(b.String(), unicode.IsSpace)
	if utf8.RuneCountInString(out) > MaxMOTDLineLen {
		out = strings.TrimRightFunc(string([]rune(out)[:MaxMOTDLineLen]), unicode.IsSpace)
	}
	return out
}
