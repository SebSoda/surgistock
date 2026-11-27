package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveUnder(t *testing.T) {
	base := filepath.Join("C:", "datos")
	abs := filepath.Join(t.TempDir(), "surgistock.db")

	if got := resolveUnder(base, "", "surgistock.db"); got != filepath.Join(base, "surgistock.db") {
		t.Errorf("fallback inesperado: %q", got)
	}
	if got := resolveUnder(base, "sub/db.sqlite", "x"); got != filepath.Join(base, "sub", "db.sqlite") {
		t.Errorf("relativa inesperada: %q", got)
	}
	if got := resolveUnder(base, abs, "x"); got != abs {
		t.Errorf("absoluta inesperada: %q", got)
	}
}

func TestLoadUsesDataDir(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("SURGISTOCK_DATA_DIR", dir)
	t.Setenv("SURGISTOCK_DB", "")
	t.Setenv("SURGISTOCK_UPLOADS", "")
	t.Setenv("SURGISTOCK_BACKUPS", "")
	t.Setenv("SURGISTOCK_MASTER_KEY", "clave-de-prueba")

	cfg := Load()
	if cfg.DataDir != dir {
		t.Errorf("DataDir = %q, esperado %q", cfg.DataDir, dir)
	}
	if cfg.DBPath != filepath.Join(dir, "surgistock.db") {
		t.Errorf("DBPath = %q", cfg.DBPath)
	}
	if cfg.UploadsDir != filepath.Join(dir, "uploads") {
		t.Errorf("UploadsDir = %q", cfg.UploadsDir)
	}
	if cfg.BackupsDir != filepath.Join(dir, "backups") {
		t.Errorf("BackupsDir = %q", cfg.BackupsDir)
	}
	if cfg.MasterKey != "clave-de-prueba" {
		t.Errorf("MasterKey = %q", cfg.MasterKey)
	}
}

func TestLoadResolvesRelativeDBAgainstDataDir(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("SURGISTOCK_DATA_DIR", dir)
	t.Setenv("SURGISTOCK_DB", "db/custom.sqlite")

	cfg := Load()
	want := filepath.Join(dir, "db", "custom.sqlite")
	if cfg.DBPath != want {
		t.Errorf("DBPath = %q, esperado %q", cfg.DBPath, want)
	}
}

func TestModuleRootFindsProject(t *testing.T) {
	// El propio paquete se ejecuta dentro del módulo; debe encontrar la raíz.
	root := moduleRoot()
	if root == "" {
		t.Skip("no se encontró go.mod (¿tests fuera del módulo?)")
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("la raíz detectada no contiene go.mod: %v", err)
	}
}

func TestBackupRetentionFloor(t *testing.T) {
	t.Setenv("SURGISTOCK_BACKUP_RETENTION", "0")
	if cfg := Load(); cfg.BackupRetention != 1 {
		t.Errorf("BackupRetention = %d, esperado 1", cfg.BackupRetention)
	}
}

func TestLoadUsesPlatformPort(t *testing.T) {
	t.Setenv("SURGISTOCK_ADDR", "")
	t.Setenv("PORT", "10000")
	if cfg := Load(); cfg.Addr != "0.0.0.0:10000" {
		t.Errorf("Addr = %q, esperado 0.0.0.0:10000", cfg.Addr)
	}
}

func TestLoadPrefersExplicitAddr(t *testing.T) {
	t.Setenv("SURGISTOCK_ADDR", "127.0.0.1:9090")
	t.Setenv("PORT", "10000")
	if cfg := Load(); cfg.Addr != "127.0.0.1:9090" {
		t.Errorf("Addr = %q, esperado 127.0.0.1:9090", cfg.Addr)
	}
}

func TestLoadDefaultsToLoopback(t *testing.T) {
	t.Setenv("SURGISTOCK_ADDR", "")
	t.Setenv("PORT", "")
	if cfg := Load(); cfg.Addr != "127.0.0.1:8080" {
		t.Errorf("Addr = %q, esperado 127.0.0.1:8080", cfg.Addr)
	}
}
