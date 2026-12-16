package attribution

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInstalledMetaPutGetForget(t *testing.T) {
	m := NewInstalledMeta("")
	m.Put(InstalledFact{AppName: "new-api", Distributor: "Blue-Mink", Maintainer: "QuantumNous", Version: "1.0.0-rc.37"})
	f, ok := m.Get("new-api")
	if !ok || f.Distributor != "Blue-Mink" || f.Maintainer != "QuantumNous" {
		t.Fatalf("want Blue-Mink/QuantumNous, got %+v ok=%v", f, ok)
	}
	if m.Put(InstalledFact{AppName: "x"}); m.Len() != 1 {
		t.Fatal("evidence-free fact must be ignored")
	}
	m.Forget("new-api")
	if _, ok := m.Get("new-api"); ok {
		t.Fatal("forget failed")
	}
}

func TestInstalledMetaPersists(t *testing.T) {
	dir := t.TempDir()
	m := NewInstalledMeta(dir)
	m.Put(InstalledFact{AppName: "new-api", Distributor: "Blue-Mink", Version: "1.0.0-rc.37", ManifestPath: "/var/apps/new-api/manifest"})

	again := NewInstalledMeta(dir)
	f, ok := again.Get("new-api")
	if !ok || f.Distributor != "Blue-Mink" || f.ManifestPath != "/var/apps/new-api/manifest" {
		t.Fatalf("reload: %+v ok=%v", f, ok)
	}
	p := filepath.Join(dir, "cache", "installed_meta.json")
	st, err := os.Stat(p)
	if err != nil {
		t.Fatalf("cache file missing: %v", err)
	}
	if mode := st.Mode().Perm(); mode != 0o600 {
		t.Fatalf("cache perm=%o want 600", mode)
	}
	again.Forget("new-api")
	if third := NewInstalledMeta(dir); func() bool { _, ok := third.Get("new-api"); return ok }() {
		t.Fatal("forget must persist")
	}
}
