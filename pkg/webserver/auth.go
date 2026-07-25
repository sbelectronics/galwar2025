package webserver

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"html/template"
	"log"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

// clientIP extracts the request's source IP for per-IP rate limiting.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// loginThrottled writes a 429 and returns true when the client IP has
// exceeded the login rate.
func (s *Server) loginThrottled(w http.ResponseWriter, r *http.Request) bool {
	if !s.loginRate.Allow(clientIP(r)) {
		http.Error(w, "too many attempts; slow down", http.StatusTooManyRequests)
		return true
	}
	return false
}

// "Log in with Google" via standard OIDC authorization-code flow. The
// account key is the ID token's stable `sub` claim, never the email (emails
// change). Our own session is a random token in an HttpOnly cookie, mapped
// server-side in the sessions table.

const (
	sessionCookie = "galwar_session"
	stateCookie   = "galwar_oauth_state"
	sessionTTL    = 30 * 24 * time.Hour
)

type authenticator struct {
	config   oauth2.Config
	verifier *oidc.IDTokenVerifier
}

func newAuthenticator(ctx context.Context, clientID, clientSecret, baseURL string) (*authenticator, error) {
	provider, err := oidc.NewProvider(ctx, "https://accounts.google.com")
	if err != nil {
		return nil, err
	}
	return &authenticator{
		config: oauth2.Config{
			ClientID:     clientID,
			ClientSecret: clientSecret,
			RedirectURL:  baseURL + "/auth/callback",
			Endpoint:     provider.Endpoint(),
			Scopes:       []string{oidc.ScopeOpenID, "email", "profile"},
		},
		verifier: provider.Verifier(&oidc.Config{ClientID: clientID}),
	}, nil
}

func randToken() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand failure is not a recoverable condition
	}
	return hex.EncodeToString(b)
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if s.loginThrottled(w, r) {
		return
	}
	if s.auth == nil {
		http.Error(w, "Google login is not configured on this server", http.StatusServiceUnavailable)
		return
	}
	state := randToken()
	http.SetCookie(w, &http.Cookie{
		Name:     stateCookie,
		Value:    state,
		Path:     "/",
		MaxAge:   600,
		HttpOnly: true,
		Secure:   secureCookies(s.cfg.BaseURL),
		SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, s.auth.config.AuthCodeURL(state), http.StatusFound)
}

func (s *Server) handleCallback(w http.ResponseWriter, r *http.Request) {
	if s.loginThrottled(w, r) {
		return
	}
	if s.auth == nil {
		http.Error(w, "Google login is not configured on this server", http.StatusServiceUnavailable)
		return
	}
	stateC, err := r.Cookie(stateCookie)
	if err != nil || stateC.Value == "" || r.URL.Query().Get("state") != stateC.Value {
		http.Error(w, "state mismatch", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	token, err := s.auth.config.Exchange(ctx, r.URL.Query().Get("code"))
	if err != nil {
		http.Error(w, "code exchange failed", http.StatusBadGateway)
		return
	}
	rawID, ok := token.Extra("id_token").(string)
	if !ok {
		http.Error(w, "no id_token in response", http.StatusBadGateway)
		return
	}
	idToken, err := s.auth.verifier.Verify(ctx, rawID)
	if err != nil {
		http.Error(w, "id_token verification failed", http.StatusUnauthorized)
		return
	}
	var claims struct {
		Sub   string `json:"sub"`
		Email string `json:"email"`
	}
	// both are required: sub is the account key, and an empty email would
	// create an unidentifiable account and muddy the legacy-email adoption
	// path. Google's "email" scope reliably provides both.
	if err := idToken.Claims(&claims); err != nil || claims.Sub == "" || claims.Email == "" {
		http.Error(w, "bad claims", http.StatusBadGateway)
		return
	}
	if err := s.createSession(w, claims.Sub, claims.Email); err != nil {
		http.Error(w, "session creation failed", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/", http.StatusFound)
}

// handleDevAuth is the development / manual-testing backdoor. Only active with
// Config.DevAuth. It has three modes, all gated by devAuthKeyOK:
//
//	/auth/dev?player=<handle>  - log in AS an existing player (real or synthetic),
//	                             for multi-player testing without their Google account.
//	/auth/dev?user=<email>     - create-or-resume a synthetic "dev:" identity
//	                             (a brand-new email registers a new player).
//	/auth/dev                  - a picker page listing every player to impersonate.
//
// Because a login is just a session cookie, opening different players in
// separate browser profiles / private windows lets you drive several of them at
// once through the real game UI.
func (s *Server) handleDevAuth(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.DevAuth {
		http.NotFound(w, r)
		return
	}
	if s.loginThrottled(w, r) {
		return
	}
	if !s.devAuthKeyOK(w, r) {
		return
	}
	player := strings.TrimSpace(r.URL.Query().Get("player"))
	user := strings.TrimSpace(r.URL.Query().Get("user"))
	switch {
	case player != "":
		s.devImpersonate(w, r, player)
	case user != "":
		if err := s.createSession(w, "dev:"+user, user); err != nil {
			http.Error(w, "session creation failed", http.StatusInternalServerError)
			return
		}
		http.Redirect(w, r, "/", http.StatusFound)
	default:
		s.renderDevPicker(w, r)
	}
}

// devAuthKeyOK enforces the dev-login secret. A key is REQUIRED unless there is
// no secret configured AND the server is plain-http AND the request came from
// loopback - i.e. genuine local dev. Both extra conditions matter: the https
// check forces a secret in production (and behind a TLS proxy), and the loopback
// check keeps a secretless, http server that's bound to a LAN interface from
// handing out the impersonation backdoor to anyone who can reach it. Set
// GALWAR_DEV_AUTH_SECRET for any non-local use.
func (s *Server) devAuthKeyOK(w http.ResponseWriter, r *http.Request) bool {
	secret := s.cfg.DevAuthSecret
	if secret == "" {
		if secureCookies(s.cfg.BaseURL) || !isLoopbackRequest(r) {
			http.Error(w, "dev auth needs GALWAR_DEV_AUTH_SECRET set (keyless access is loopback-only)", http.StatusForbidden)
			return false
		}
		return true // local dev: no secret required
	}
	if subtle.ConstantTimeCompare([]byte(r.URL.Query().Get("key")), []byte(secret)) != 1 {
		http.Error(w, "bad or missing ?key=", http.StatusForbidden)
		return false
	}
	return true
}

// isLoopbackRequest reports whether the request's source address is a loopback
// IP (127.0.0.0/8 or ::1). Note: behind a same-host reverse proxy every request
// looks like loopback, which is why the keyless path also requires a non-https
// BaseURL - the two checks together cover both direct-bind and proxied shapes.
func isLoopbackRequest(r *http.Request) bool {
	ip := net.ParseIP(clientIP(r))
	return ip != nil && ip.IsLoopback()
}

// devImpersonate logs in as an existing player identified by handle, minting a
// session keyed on that player's real identity (its Google sub, or its email for
// pre-web accounts) so the game greets you with "Welcome back" as them - no
// mutation of the account, no Google login needed.
func (s *Server) devImpersonate(w http.ResponseWriter, r *http.Request, handle string) {
	var sub, email string
	var found, resolvable bool
	s.cfg.Universe.Do(func() {
		p := s.cfg.Universe.Players.GetByNormalizedName(handle)
		if p == nil {
			return
		}
		found = true
		sub, email = p.GoogleSub, p.Email
		resolvable = sub != "" || email != "" // lookupPlayer keys on one of these
	})
	if !found {
		http.Error(w, "no player with handle "+strconv.Quote(handle), http.StatusNotFound)
		return
	}
	if !resolvable {
		http.Error(w, "that player has neither a sub nor an email to key a session on", http.StatusConflict)
		return
	}
	if err := s.createSession(w, sub, email); err != nil {
		http.Error(w, "session creation failed", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/", http.StatusFound)
}

// renderDevPicker serves a small page listing every player, each a one-click
// impersonation link, plus a box to spin up a fresh synthetic player. Unlike the
// leaderboard, it lists DEAD and dormant players too (flagged): impersonating a
// dead player is exactly how you test the reconstruction-after-death path.
func (s *Server) renderDevPicker(w http.ResponseWriter, r *http.Request) {
	var players []devPlayerRow
	s.cfg.Universe.Do(func() {
		u := s.cfg.Universe
		now := time.Now()
		for _, p := range u.Players.Players {
			if p.IsNPC() {
				continue
			}
			row := devPlayerRow{Name: p.GetName(), Value: u.PlayerValue(p)}
			switch {
			case p.IsDead():
				row.Note = "dead"
			case u.IsDormant(p, now):
				row.Note = "dormant"
			}
			players = append(players, row)
		}
	})
	sort.SliceStable(players, func(i, j int) bool { return players[i].Value > players[j].Value })
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// the page carries the secret in its links; keep it out of caches and out of
	// any Referer header if the operator navigates away
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if err := devPickerTmpl.Execute(w, devPickerData{Key: r.URL.Query().Get("key"), Players: players}); err != nil {
		log.Printf("dev picker render: %v", err)
	}
}

type devPlayerRow struct {
	Name  string
	Value int
	Note  string // "dead", "dormant", or "" for a live player
}

type devPickerData struct {
	Key     string
	Players []devPlayerRow
}

// devPickerTmpl is context-aware (html/template): player handles are
// HTML-escaped in text and URL-escaped inside the links automatically.
var devPickerTmpl = template.Must(template.New("devpicker").Parse(`<!doctype html>
<title>Galactic Warzone - dev login</title>
<style>
 body{font:15px/1.5 system-ui,sans-serif;max-width:44rem;margin:2rem auto;padding:0 1rem;background:#0b0f1a;color:#cdd6f4}
 a{color:#89b4fa;text-decoration:none} a:hover{text-decoration:underline}
 h1{font-size:1.3rem} .note{background:#1e293b;padding:.6rem .9rem;border-radius:.5rem;color:#a6adc8}
 ol{padding-left:1.4rem} li{margin:.15rem 0} .v{color:#6c7086;font-size:.85em}
 form{margin-top:1.4rem} input{font:inherit;padding:.35rem .5rem;border-radius:.4rem;border:1px solid #45475a;background:#11151f;color:#cdd6f4}
 button{font:inherit;padding:.35rem .8rem;border-radius:.4rem;border:0;background:#89b4fa;color:#11151f;cursor:pointer}
</style>
<h1>Galactic Warzone &mdash; impersonate a player</h1>
<p class=note>To drive several players <b>at once</b>, open each in a separate browser
profile, private/incognito window, or container tab &mdash; ordinary tabs in the
same window share one login cookie, so the newest click wins.</p>
<h2>Existing players</h2>
{{if .Players}}<ol>
{{range .Players}}<li><a href="/auth/dev?player={{.Name}}&amp;key={{$.Key}}">{{.Name}}</a> <span class=v>{{.Value}} cr{{if .Note}}, {{.Note}}{{end}}</span></li>
{{end}}</ol>{{else}}<p>(no players yet)</p>{{end}}
<form action="/auth/dev" method="get">
 <h2>New player</h2>
 <p>Log in as a fresh synthetic account (you'll pick a handle in-game):</p>
 <input type="hidden" name="key" value="{{.Key}}">
 <input name="user" placeholder="any id, e.g. tester3" required>
 <button type="submit">Create &amp; log in</button>
</form>
`))

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		s.cfg.Store.DeleteSession(c.Value)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   secureCookies(s.cfg.BaseURL),
		SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, "/", http.StatusFound)
}

func (s *Server) createSession(w http.ResponseWriter, sub, email string) error {
	token := randToken()
	expires := time.Now().Add(sessionTTL)
	if err := s.cfg.Store.CreateSession(token, sub, email, expires.Unix()); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		Expires:  expires,
		HttpOnly: true,
		Secure:   secureCookies(s.cfg.BaseURL),
		SameSite: http.SameSiteLaxMode,
	})
	return nil
}

// sessionIdentity resolves the request's session cookie to an auth identity.
func (s *Server) sessionIdentity(r *http.Request) (sub string, email string, ok bool) {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return "", "", false
	}
	sub, email, ok, err = s.cfg.Store.GetSession(c.Value)
	if err != nil || !ok {
		return "", "", false
	}
	return sub, email, true
}
