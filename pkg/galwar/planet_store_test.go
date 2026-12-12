package galwar

import (
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v2"
)

// saveAndLoad round-trips a universe through a fresh SQLite store.
func saveAndLoad(t *testing.T, u *UniverseType) *UniverseType {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "galwar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.SaveUniverse(u.Snapshot()); err != nil {
		t.Fatalf("save: %v", err)
	}
	u2 := NewUniverse()
	if ok, err := store.LoadUniverse(u2); err != nil || !ok {
		t.Fatalf("load: ok=%v err=%v", ok, err)
	}
	return u2
}

func planetNamed(u *UniverseType, name string) *Planet {
	for _, p := range u.Planets.Planets {
		if p.Name == name {
			return p
		}
	}
	return nil
}

// Planetary cloaks (count and nightly rate), a renamed planet, planet mines,
// and a legacy planet with no cloak row all survive SQLite and YAML.
func TestPlanetCloaksAndNamesPersist(t *testing.T) {
	u := makeTestUniverse(t)
	owner := u.Players.GetByEmail("t@example.com")

	if err := u.RenamePlanet(owner, 50, "Renamed World"); err != nil {
		t.Fatal(err)
	}
	cloaked := planetNamed(u, "Renamed World")
	cloaked.SetQuantity(CLOAK, 12)
	cloaked.GetCommodity(CLOAK).Prod = 3
	cloaked.SetQuantity(MINES, 777)

	// a planet from before planetary cloaks: no cloak row at all
	owner.MoveTo(70)
	owner.SetQuantity(GENESIS, 1)
	if err := u.UseGenesisDevice(owner, 70, "Old World"); err != nil {
		t.Fatal(err)
	}
	legacy := planetNamed(u, "Old World")
	var kept []*Commodity
	for _, c := range legacy.Inventory {
		if c.Name != CLOAK {
			kept = append(kept, c)
		}
	}
	legacy.Inventory = kept

	check := func(how string, u2 *UniverseType) {
		t.Helper()
		c2 := planetNamed(u2, "Renamed World")
		if c2 == nil {
			t.Fatalf("%s: the renamed planet is missing", how)
		}
		if c := c2.GetCommodity(CLOAK); c == nil || c.Quantity != 12 || c.Prod != 3 {
			t.Errorf("%s: cloak row %+v; want 12 at 3/night", how, c)
		}
		if c2.GetQuantity(MINES) != 777 {
			t.Errorf("%s: planet mines %d; want 777", how, c2.GetQuantity(MINES))
		}
		if c2.CloakChance() != 95 {
			t.Errorf("%s: cloak chance %d; want 95", how, c2.CloakChance())
		}
		l2 := planetNamed(u2, "Old World")
		if l2 == nil {
			t.Fatalf("%s: the legacy planet is missing", how)
		}
		if l2.GetCommodity(CLOAK) != nil {
			t.Errorf("%s: loading gave the legacy planet a cloak row", how)
		}
		if planetNamed(u2, "Testworld") != nil {
			t.Errorf("%s: the old name came back", how)
		}
	}
	check("SQLite", saveAndLoad(t, u))

	data, err := yaml.Marshal(u)
	if err != nil {
		t.Fatal(err)
	}
	u3 := NewUniverse()
	if err := yaml.Unmarshal(data, u3); err != nil {
		t.Fatal(err)
	}
	check("YAML", u3)
}

// A world saved before planetary cloaks existed loads and re-saves without a
// single change: the code change alone touches nothing until the night's
// maintenance runs.
func TestPreCloakWorldLoadsUnchanged(t *testing.T) {
	u := makeTestUniverse(t)
	for _, p := range u.Planets.Planets {
		var kept []*Commodity
		for _, c := range p.Inventory {
			if c.Name != CLOAK {
				kept = append(kept, c)
			}
		}
		p.Inventory = kept
	}
	u2 := saveAndLoad(t, u)
	want := worldYAML(t, u2)
	u3 := saveAndLoad(t, u2)
	if got := worldYAML(t, u3); got != want {
		t.Errorf("a pre-cloak world changed on its second save/load")
	}
	for _, p := range u3.Planets.Planets {
		if p.GetCommodity(CLOAK) != nil {
			t.Errorf("planet %s gained a cloak row on load", p.Name)
		}
	}
}
