package secret

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// masterKeyFilename es el archivo local donde se conserva la clave maestra
// cuando no se define SURGISTOCK_MASTER_KEY. Vive junto a la base de datos.
const masterKeyFilename = "master.key"

// LoadOrCreateMasterKey devuelve la clave maestra local. Si el archivo no
// existe, genera 32 bytes aleatorios y los guarda con permisos restringidos.
// El arranque no exige configurar ninguna clave: el login es suficiente.
func LoadOrCreateMasterKey(dataDir string) (key, path string, created bool, err error) {
	if strings.TrimSpace(dataDir) == "" {
		return "", "", false, errors.New("directorio de datos vacío")
	}
	path = filepath.Join(dataDir, masterKeyFilename)

	raw, readErr := os.ReadFile(path)
	switch {
	case readErr == nil:
		key = strings.TrimSpace(string(raw))
		if key == "" {
			return "", path, false, fmt.Errorf("la clave maestra local está vacía: %s", path)
		}
		if _, err := NewFromKey(key); err != nil {
			return "", path, false, fmt.Errorf("clave maestra local inválida (%s): %w", path, err)
		}
		return key, path, false, nil
	case !errors.Is(readErr, os.ErrNotExist):
		return "", path, false, fmt.Errorf("leer clave maestra local: %w", readErr)
	}

	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return "", path, false, fmt.Errorf("crear directorio de datos: %w", err)
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", path, false, fmt.Errorf("generar clave maestra: %w", err)
	}
	key = hex.EncodeToString(buf)

	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		// Otra instancia pudo crearla entre la lectura y la escritura.
		if errors.Is(err, os.ErrExist) {
			raw, readErr := os.ReadFile(path)
			if readErr != nil {
				return "", path, false, fmt.Errorf("leer clave maestra local: %w", readErr)
			}
			existing := strings.TrimSpace(string(raw))
			if existing == "" {
				return "", path, false, fmt.Errorf("la clave maestra local está vacía: %s", path)
			}
			return existing, path, false, nil
		}
		return "", path, false, fmt.Errorf("crear clave maestra local: %w", err)
	}
	if _, err := file.WriteString(key + "\n"); err != nil {
		_ = file.Close()
		_ = os.Remove(path)
		return "", path, false, fmt.Errorf("guardar clave maestra local: %w", err)
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(path)
		return "", path, false, fmt.Errorf("cerrar clave maestra local: %w", err)
	}
	return key, path, true, nil
}
