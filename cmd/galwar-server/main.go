package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/sbelectronics/galwar/pkg/galwar"
	"github.com/sbelectronics/galwar/pkg/telnetserver"
	"github.com/sbelectronics/galwar/pkg/webserver"
)

func main() {
	dbPath := flag.String("db", "galwar.db", "path to the game database")
	yamlPath := flag.String("yaml", "universe.yaml", "legacy YAML universe (migrated if the database is empty)")
	listen := flag.String("listen", ":8080", "HTTP listen address")
	telnetAddr := flag.String("telnet", ":2323", "telnet listen address (empty to disable)")
	baseURL := flag.String("base-url", "http://localhost:8080", "externally visible base URL (for OAuth redirect and cookies)")
	devAuth := flag.Bool("devauth", false, "enable /auth/dev?user=email login backdoor (DEVELOPMENT ONLY)")
	admin := flag.String("admin", "", "grant sysop rights to this email (added to the admins config on startup)")
	flag.Parse()

	store, err := galwar.OpenStore(*dbPath)
	if err != nil {
		log.Fatalf("opening database: %v", err)
	}
	defer store.Close()

	u := galwar.NewUniverse()
	loaded, err := store.LoadUniverse(u)
	if err != nil {
		log.Fatalf("loading universe: %v", err)
	}
	if !loaded {
		if _, err := os.Stat(*yamlPath); err == nil {
			u.SetFilename(*yamlPath)
			if err := u.Load(); err != nil {
				log.Fatalf("migrating %s: %v", *yamlPath, err)
			}
			log.Printf("migrated %s into %s; the database is now authoritative", *yamlPath, *dbPath)
		} else {
			numsec := u.ConfigInt("numsec", 2000)
			u.Generate(numsec)
			log.Printf("generated a new %d-sector universe in %s", numsec, *dbPath)
		}
		u.SeedDefaultConfig()
		if err := store.SaveUniverse(u.Snapshot()); err != nil {
			log.Fatalf("saving universe: %v", err)
		}
	}

	u.Start()

	u.Do(u.ApplyModerationExtras) // fold any sysop profanity/safelist tuning in

	if adminEmail := strings.TrimSpace(*admin); adminEmail != "" {
		u.Do(func() {
			existing := u.ConfigString("admins", "")
			for _, a := range strings.Split(existing, ",") {
				if strings.EqualFold(strings.TrimSpace(a), adminEmail) {
					return // already an admin; don't grow the config across restarts
				}
			}
			if existing == "" {
				u.SetConfig("admins", adminEmail)
			} else {
				u.SetConfig("admins", existing+","+adminEmail)
			}
		})
		log.Printf("ensured sysop rights for %s", adminEmail)
	}

	persister := galwar.NewPersister(u, store)
	persister.Start()

	maint := galwar.NewMaintenanceDaemon(u)
	maint.Start()

	web, err := webserver.New(context.Background(), webserver.Config{
		Universe:           u,
		Store:              store,
		BaseURL:            *baseURL,
		GoogleClientID:     os.Getenv("GALWAR_GOOGLE_CLIENT_ID"),
		GoogleClientSecret: os.Getenv("GALWAR_GOOGLE_CLIENT_SECRET"),
		DevAuth:            *devAuth,
		DevAuthSecret:      os.Getenv("GALWAR_DEV_AUTH_SECRET"),
	})
	if err != nil {
		log.Fatalf("initializing web server: %v", err)
	}
	if web != nil && os.Getenv("GALWAR_GOOGLE_CLIENT_ID") == "" && !*devAuth {
		log.Printf("WARNING: no GALWAR_GOOGLE_CLIENT_ID and -devauth off: nobody can log in on the web")
	}
	if *devAuth {
		secret := os.Getenv("GALWAR_DEV_AUTH_SECRET")
		switch {
		case secret != "":
			log.Printf("dev auth ENABLED with a secret: /auth/dev?key=... can impersonate any player")
		case strings.HasPrefix(*baseURL, "https://"):
			log.Printf("WARNING: -devauth on a public URL but no GALWAR_DEV_AUTH_SECRET: /auth/dev will refuse to serve")
		default:
			log.Printf("dev auth ENABLED (no secret; loopback http only): /auth/dev can impersonate any player")
		}
	}

	httpServer := &http.Server{Addr: *listen, Handler: web.Handler()}
	go func() {
		log.Printf("web portal listening on %s (base URL %s)", *listen, *baseURL)
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("http server: %v", err)
		}
	}()

	var telnet *telnetserver.Server
	if *telnetAddr != "" {
		telnet = telnetserver.New(u)
		if err := telnet.Start(*telnetAddr); err != nil {
			log.Fatalf("telnet server: %v", err)
		}
		log.Printf("telnet gateway listening on %s", *telnetAddr)
	}

	sig := make(chan os.Signal, 1)
	// SIGTERM too: it's what systemctl stop/restart sends, and missing it
	// would skip the farewell/flush path below on every production restart
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	<-sig
	fmt.Println("\nshutting down...")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// close live sessions first: they send a farewell and let their state
	// settle, and it keeps Shutdown from waiting on any still-tracked request
	web.CloseAllSessions()
	httpServer.Shutdown(ctx)
	if telnet != nil {
		telnet.Stop()
	}
	maint.Stop()
	persister.Stop() // final flush
}
