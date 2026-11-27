// Package config centraliza la configuración por variables de entorno.
//
// Las rutas de datos se resuelven de forma absoluta para que el servidor
// escriba siempre en el mismo lugar, sin importar el directorio desde el que
// se ejecute. Ese fue el origen de una base duplicada en cmd/server/.
package config

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Config contiene los parámetros de arranque del servidor.
type Config struct {
	Addr              string
	DataDir           string
	DBPath            string
	UploadsDir        string
	BackupsDir        string
	MasterKey         string
	AdminUser         string
	AdminPassword     string
	SeedDemo          bool
	BackupEnabled     bool
	BackupRetention   int
	AllowedOrigins    []string
	CurrencySymbol    string
	LowStockThreshold int
}

// Load lee el entorno y resuelve todas las rutas a absolutas.
func Load() Config {
	dataDir := resolveDataDir()

	cfg := Config{
		Addr:            resolveAddr(),
		DataDir:         dataDir,
		DBPath:          resolveUnder(dataDir, os.Getenv("SURGISTOCK_DB"), "surgistock.db"),
		UploadsDir:      resolveUnder(dataDir, os.Getenv("SURGISTOCK_UPLOADS"), "uploads"),
		BackupsDir:      resolveUnder(dataDir, os.Getenv("SURGISTOCK_BACKUPS"), "backups"),
		MasterKey:       strings.TrimSpace(os.Getenv("SURGISTOCK_MASTER_KEY")),
		AdminUser:       env("SURGISTOCK_ADMIN_USER", "admin"),
		AdminPassword:   os.Getenv("SURGISTOCK_ADMIN_PASSWORD"),
		SeedDemo:        envBool("SURGISTOCK_SEED", true),
		BackupEnabled:   envBool("SURGISTOCK_BACKUP", true),
		BackupRetention: envInt("SURGISTOCK_BACKUP_RETENTION", 7),
		AllowedOrigins:  envList("SURGISTOCK_ALLOWED_ORIGINS"),
	}
	if cfg.BackupRetention < 1 {
		cfg.BackupRetention = 1
	}
	if !strings.HasPrefix(cfg.Addr, ":") && !strings.Contains(cfg.Addr, ":") {
		cfg.Addr = ":" + cfg.Addr
	}
	return cfg
}

// resolveAddr decide dónde escucha el servidor. SURGISTOCK_ADDR manda; si no
// está definida, PORT permite desplegar en PaaS (Render, Railway, Fly) que
// asignan el puerto por entorno. Sin ninguna de las dos queda en loopback,
// que es el modo seguro para uso local.
func resolveAddr() string {
	if raw := strings.TrimSpace(os.Getenv("SURGISTOCK_ADDR")); raw != "" {
		return raw
	}
	if port := strings.TrimSpace(os.Getenv("PORT")); port != "" {
		return "0.0.0.0:" + strings.TrimPrefix(port, ":")
	}
	return "127.0.0.1:8080"
}

// resolveDataDir determina la raíz de datos:
//  1. SURGISTOCK_DATA_DIR, si está definida.
//  2. La raíz del módulo Go (go.mod con "module surgistock"), subiendo desde
//     el directorio actual.
//  3. El directorio del ejecutable; si está en bin/, su padre.
func resolveDataDir() string {
	if raw := strings.TrimSpace(os.Getenv("SURGISTOCK_DATA_DIR")); raw != "" {
		return toAbs(raw)
	}
	if root := moduleRoot(); root != "" {
		return filepath.Join(root, "data")
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		switch strings.ToLower(filepath.Base(dir)) {
		case "bin", "dist":
			// Los artefactos de compilación viven en bin/ o dist/; los datos
			// van al directorio del proyecto, no dentro del artefacto.
			dir = filepath.Dir(dir)
		}
		return filepath.Join(dir, "data")
	}
	if wd, err := os.Getwd(); err == nil {
		return filepath.Join(wd, "data")
	}
	return filepath.Join(".", "data")
}

// moduleRoot sube desde el directorio actual buscando el go.mod del proyecto.
func moduleRoot() string {
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	for {
		if raw, err := os.ReadFile(filepath.Join(dir, "go.mod")); err == nil {
			if strings.Contains(string(raw), "module surgistock") {
				return dir
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// resolveUnder interpreta una ruta relativa contra la raíz de datos.
func resolveUnder(base, raw, fallback string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return filepath.Join(base, fallback)
	}
	if filepath.IsAbs(raw) {
		return filepath.Clean(raw)
	}
	return filepath.Join(base, raw)
}

func toAbs(path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return filepath.Clean(path)
}

func env(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envBool(key string, fallback bool) bool {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	value, err := strconv.ParseBool(raw)
	if err != nil {
		return fallback
	}
	return value
}

func envInt(key string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return value
}

// envList interpreta una lista separada por comas, ignorando vacíos.
func envList(key string) []string {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return nil
	}
	var out []string
	for _, item := range strings.Split(raw, ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}
