package vault_test

import (
	"os"
	"path/filepath"
	"testing"

	"example.org/fixture/vault"
)

func vaultCfg(t *testing.T, dir string) map[string]any {
	t.Helper()
	return map[string]any{"dir": dir, "mode": `0600`}
}

func contentOf(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestVaultContract(t *testing.T) {
	vault.RunContract(t, func(t *testing.T) *vault.Vault {
		return vault.Open(vaultCfg(t, t.TempDir()))
	})
}

func TestSnapshotIsAColdCopy(t *testing.T) {
	dir := t.TempDir()
	v := vault.Open(vaultCfg(t, dir))
	v.Put("a", "1")
	snap := v.Snapshot(filepath.Join(dir, "snap"))
	if contentOf(t, snap) != coldCopy(t, v) {
		t.Fatal("snapshot is not cold")
	}
}

func coldCopy(t *testing.T, v *vault.Vault) string {
	t.Helper()
	return v.Dump()
}

func TestDumpThenLoadServes(t *testing.T) {
	v := vault.Open(vaultCfg(t, t.TempDir()))
	v.Put("a", "1")
	w := vault.Load(v.Dump())
	if w.Get("a") != "1" {
		t.Fatal(w.Get("a"))
	}
}
