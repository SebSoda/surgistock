package secret

import (
	"bytes"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"
)

const testKey = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func newTestCipher(t *testing.T) *Cipher {
	t.Helper()
	c, err := NewFromKey(testKey)
	if err != nil {
		t.Fatalf("NewFromKey: %v", err)
	}
	return c
}

func TestNewFromKeyRejectsEmpty(t *testing.T) {
	if _, err := NewFromKey("   "); err == nil {
		t.Fatal("se esperaba error con clave vacía")
	}
}

func TestEncryptDecryptString(t *testing.T) {
	c := newTestCipher(t)
	token, err := c.EncryptString("AQ.secreto-de-prueba")
	if err != nil {
		t.Fatalf("EncryptString: %v", err)
	}
	if !IsEncrypted(token) {
		t.Fatalf("el token no tiene el prefijo esperado: %q", token)
	}
	if bytes.Contains([]byte(token), []byte("secreto-de-prueba")) {
		t.Fatal("el texto plano quedó visible en el token")
	}
	plain, err := c.DecryptString(token)
	if err != nil {
		t.Fatalf("DecryptString: %v", err)
	}
	if plain != "AQ.secreto-de-prueba" {
		t.Fatalf("texto descifrado inesperado: %q", plain)
	}
}

func TestDecryptRejectsTamperedToken(t *testing.T) {
	c := newTestCipher(t)
	token, err := c.EncryptString("valor")
	if err != nil {
		t.Fatalf("EncryptString: %v", err)
	}
	// Cambia el último carácter del base64.
	last := token[len(token)-1]
	replacement := byte('A')
	if last == 'A' {
		replacement = 'B'
	}
	tampered := token[:len(token)-1] + string(replacement)
	if _, err := c.DecryptString(tampered); err == nil {
		t.Fatal("se esperaba error con token alterado")
	}
}

func TestDecryptRejectsWrongKey(t *testing.T) {
	c := newTestCipher(t)
	token, err := c.EncryptString("valor")
	if err != nil {
		t.Fatalf("EncryptString: %v", err)
	}
	other, err := NewFromKey("ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff")
	if err != nil {
		t.Fatalf("NewFromKey: %v", err)
	}
	if _, err := other.DecryptString(token); err == nil {
		t.Fatal("se esperaba error con clave distinta")
	}
}

func TestDecryptRejectsPlaintext(t *testing.T) {
	c := newTestCipher(t)
	if _, err := c.DecryptString("texto-plano"); err == nil {
		t.Fatal("se esperaba ErrNotEncrypted")
	}
}

func TestEncryptDecryptFile(t *testing.T) {
	c := newTestCipher(t)
	dir := t.TempDir()

	original := make([]byte, 2*chunkSize+1234)
	if _, err := rand.Read(original); err != nil {
		t.Fatalf("generar contenido: %v", err)
	}
	src := filepath.Join(dir, "origen.db")
	if err := os.WriteFile(src, original, 0o600); err != nil {
		t.Fatalf("escribir origen: %v", err)
	}

	enc := filepath.Join(dir, "respaldo.db.enc")
	if err := c.EncryptFile(src, enc); err != nil {
		t.Fatalf("EncryptFile: %v", err)
	}
	ciphertext, err := os.ReadFile(enc)
	if err != nil {
		t.Fatalf("leer cifrado: %v", err)
	}
	if bytes.Contains(ciphertext, original[:64]) {
		t.Fatal("el contenido original quedó visible en el archivo cifrado")
	}

	out := filepath.Join(dir, "restaurado.db")
	if err := c.DecryptFile(enc, out); err != nil {
		t.Fatalf("DecryptFile: %v", err)
	}
	restored, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("leer restaurado: %v", err)
	}
	if !bytes.Equal(restored, original) {
		t.Fatal("el archivo restaurado no coincide con el original")
	}
}

func TestDecryptFileRejectsTruncation(t *testing.T) {
	c := newTestCipher(t)
	dir := t.TempDir()

	src := filepath.Join(dir, "origen.db")
	if err := os.WriteFile(src, bytes.Repeat([]byte("x"), 3*chunkSize), 0o600); err != nil {
		t.Fatalf("escribir origen: %v", err)
	}
	enc := filepath.Join(dir, "respaldo.db.enc")
	if err := c.EncryptFile(src, enc); err != nil {
		t.Fatalf("EncryptFile: %v", err)
	}
	info, err := os.Stat(enc)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	// Corta el último 40% del archivo.
	if err := os.Truncate(enc, info.Size()*6/10); err != nil {
		t.Fatalf("truncar: %v", err)
	}
	out := filepath.Join(dir, "restaurado.db")
	if err := c.DecryptFile(enc, out); err == nil {
		t.Fatal("se esperaba error al descifrar un respaldo truncado")
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatal("el destino parcial debía eliminarse tras el fallo")
	}
}

func TestDecryptFileRejectsTampering(t *testing.T) {
	c := newTestCipher(t)
	dir := t.TempDir()

	src := filepath.Join(dir, "origen.db")
	if err := os.WriteFile(src, bytes.Repeat([]byte("y"), 4096), 0o600); err != nil {
		t.Fatalf("escribir origen: %v", err)
	}
	enc := filepath.Join(dir, "respaldo.db.enc")
	if err := c.EncryptFile(src, enc); err != nil {
		t.Fatalf("EncryptFile: %v", err)
	}
	raw, err := os.ReadFile(enc)
	if err != nil {
		t.Fatalf("leer: %v", err)
	}
	raw[len(raw)/2] ^= 0xFF
	if err := os.WriteFile(enc, raw, 0o600); err != nil {
		t.Fatalf("reescribir: %v", err)
	}
	if err := c.DecryptFile(enc, filepath.Join(dir, "restaurado.db")); err == nil {
		t.Fatal("se esperaba error con archivo alterado")
	}
}
