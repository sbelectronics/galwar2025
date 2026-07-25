module github.com/sbelectronics/galwar

go 1.25.5

// Restore the pre-Go-1.24 behavior of math/rand.Seed (default randseednop=1
// makes the top-level Seed a no-op). The bot simulation (pkg/botsim) seeds the
// global RNG for reproducible deterministic runs; production never calls Seed,
// so this only affects that path.
godebug randseednop=0

require (
	github.com/coreos/go-oidc/v3 v3.20.0
	github.com/google/uuid v1.6.0
	github.com/gorilla/websocket v1.5.3
	github.com/sbelectronics/gostrict v0.0.0-20260719003236-91cd6bd87445
	golang.org/x/crypto v0.54.0
	golang.org/x/oauth2 v0.36.0
	golang.org/x/sys v0.47.0
	gopkg.in/yaml.v2 v2.4.0
	modernc.org/sqlite v1.53.0
)

require (
	github.com/dustin/go-humanize v1.0.1 // indirect
	github.com/go-jose/go-jose/v4 v4.1.4 // indirect
	github.com/mattn/go-isatty v0.0.20 // indirect
	github.com/ncruces/go-strftime v1.0.0 // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	modernc.org/libc v1.73.4 // indirect
	modernc.org/mathutil v1.7.1 // indirect
	modernc.org/memory v1.11.0 // indirect
)
