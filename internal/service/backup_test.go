package service_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"surgistock/internal/secret"
	"surgistock/internal/service"
	"surgistock/internal/store"
)

func openTestStore(t *testing.T) (*store.Store, error) {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		return nil, err
	}
	if err := st.Migrate(context.Background()); err != nil {
		st.Close()
		return nil, err
	}
	return st, nil
}

func TestEncryptLegacySecrets(t *testing.T) {
	svc := setupTestDB(t)
	ctx := context.Background()

	// Simula una base antigua con la key en texto plano.
	if err := svc.Store().SetSetting(ctx, service.SettingGeminiKey, "clave-heredada-en-texto-plano"); err != nil {
		t.Fatalf("sembrar secreto: %v", err)
	}

	migrated, err := svc.EncryptLegacySecrets(ctx)
	if err != nil {
		t.Fatalf("EncryptLegacySecrets: %v", err)
	}
	if !migrated {
		t.Fatal("se esperaba que migrara el secreto")
	}

	raw, err := svc.Store().GetSetting(ctx, service.SettingGeminiKey)
	if err != nil {
		t.Fatalf("leer secreto: %v", err)
	}
	if !secret.IsEncrypted(raw) {
		t.Fatalf("el secreto no quedó cifrado: %q", raw)
	}
	if strings.Contains(raw, "texto-plano") {
		t.Fatal("el texto plano sigue visible en el valor almacenado")
	}

	masked, has, err := svc.MaskedGeminiKey(ctx)
	if err != nil {
		t.Fatalf("MaskedGeminiKey: %v", err)
	}
	if !has || !strings.HasPrefix(masked, "clave-he") {
		t.Fatalf("máscara inesperada: has=%v masked=%q", has, masked)
	}

	// Una segunda pasada no debe volver a migrar.
	again, err := svc.EncryptLegacySecrets(ctx)
	if err != nil {
		t.Fatalf("segunda pasada: %v", err)
	}
	if again {
		t.Fatal("no debía migrar dos veces")
	}
}

func TestBackupNowCreatesEncryptedSnapshot(t *testing.T) {
	svc := setupTestDB(t)
	ctx := context.Background()
	dir := t.TempDir()

	path, err := svc.BackupNow(ctx, dir)
	if err != nil {
		t.Fatalf("BackupNow: %v", err)
	}
	if !strings.HasSuffix(path, ".db.enc") {
		t.Fatalf("nombre inesperado: %q", path)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat respaldo: %v", err)
	}
	if info.Size() == 0 {
		t.Fatal("el respaldo está vacío")
	}

	// El archivo cifrado no debe contener la cabecera de SQLite.
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("leer respaldo: %v", err)
	}
	if strings.Contains(string(raw), "SQLite format 3") {
		t.Fatal("el respaldo no está cifrado")
	}

	// Debe poder descifrarse con la misma clave y ser una base SQLite.
	cipher, err := secret.NewFromKey(testMasterKey)
	if err != nil {
		t.Fatalf("cifrador: %v", err)
	}
	out := filepath.Join(dir, "restaurado.db")
	if err := cipher.DecryptFile(path, out); err != nil {
		t.Fatalf("DecryptFile: %v", err)
	}
	head := make([]byte, 16)
	f, err := os.Open(out)
	if err != nil {
		t.Fatalf("abrir restaurado: %v", err)
	}
	defer f.Close()
	if _, err := f.Read(head); err != nil {
		t.Fatalf("leer cabecera: %v", err)
	}
	if string(head) != "SQLite format 3\x00" {
		t.Fatalf("cabecera inesperada: %q", head)
	}

	if last, err := svc.LastBackup(ctx); err != nil || last.IsZero() {
		t.Fatalf("last_backup_at no quedó registrado: %v %v", last, err)
	}
}

func TestBackupRetentionKeepsNewest(t *testing.T) {
	svc := setupTestDB(t)
	ctx := context.Background()
	dir := t.TempDir()

	if err := svc.Store().SetSetting(ctx, service.SettingBackupRetention, "1"); err != nil {
		t.Fatalf("fijar retención: %v", err)
	}
	for i := 0; i < 3; i++ {
		if _, err := svc.BackupNow(ctx, dir); err != nil {
			t.Fatalf("BackupNow #%d: %v", i, err)
		}
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("leer directorio: %v", err)
	}
	count := 0
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".db.enc") {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("se esperaba 1 respaldo retenido, hay %d", count)
	}
}

func TestBackupRequiresCipher(t *testing.T) {
	st, err := openTestStore(t)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	t.Cleanup(func() { st.Close() })

	svc := service.New(st) // sin cifrador
	if _, err := svc.BackupNow(context.Background(), t.TempDir()); err == nil {
		t.Fatal("se esperaba error sin cifrador configurado")
	}
}
