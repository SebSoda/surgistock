package secret

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadOrCreateMasterKey(t *testing.T) {
	dir := t.TempDir()

	key, path, created, err := LoadOrCreateMasterKey(dir)
	if err != nil {
		t.Fatalf("LoadOrCreateMasterKey: %v", err)
	}
	if !created {
		t.Fatal("la primera llamada debe crear la clave")
	}
	if len(key) != 64 {
		t.Fatalf("clave de %d caracteres, esperado 64", len(key))
	}
	if _, err := NewFromKey(key); err != nil {
		t.Fatalf("la clave generada no es utilizable: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("leer archivo de clave: %v", err)
	}
	if strings.TrimSpace(string(raw)) != key {
		t.Fatal("el archivo no contiene la clave generada")
	}

	again, samePath, created, err := LoadOrCreateMasterKey(dir)
	if err != nil {
		t.Fatalf("segunda llamada: %v", err)
	}
	if created {
		t.Fatal("la segunda llamada no debe crear otra clave")
	}
	if again != key || samePath != path {
		t.Fatal("la clave local debe reutilizarse")
	}
}

func TestLoadOrCreateMasterKeyRejectsInvalidFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, masterKeyFilename), []byte(" "), 0o600); err != nil {
		t.Fatalf("preparar archivo: %v", err)
	}
	if _, _, _, err := LoadOrCreateMasterKey(dir); err == nil {
		t.Fatal("se esperaba error con una clave local vacía")
	}
}
