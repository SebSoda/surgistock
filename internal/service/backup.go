package service

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"surgistock/internal/domain"
	"surgistock/internal/secret"
)

const (
	// SettingLastBackup guarda el instante del último respaldo correcto.
	SettingLastBackup = "last_backup_at"
	// SettingBackupRetention define cuántos respaldos se conservan.
	SettingBackupRetention = "backup_retention"

	backupPrefix = "surgistock-"
	backupSuffix = ".db.enc"
	defaultKeep  = 7
)

// BackupNow crea una copia consistente de la base con VACUUM INTO, la cifra y
// la deja en dir. Devuelve la ruta del archivo cifrado.
//
// No existe endpoint HTTP de descarga: mientras no haya autenticación, exponer
// el respaldo sería una fuga completa de datos.
func (s *Service) BackupNow(ctx context.Context, dir string) (string, error) {
	if s.cipher == nil {
		return "", secret.ErrNoCipher
	}
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return "", fmt.Errorf("directorio de respaldos vacío")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("crear directorio de respaldos: %w", err)
	}

	now := nowUTC()
	tmp := filepath.Join(dir, ".snapshot-"+domain.NewID("bkp")+".db")
	defer os.Remove(tmp)

	if _, err := s.st.DB().ExecContext(ctx, `VACUUM INTO ?`, tmp); err != nil {
		return "", fmt.Errorf("crear copia de la base: %w", err)
	}

	dst := filepath.Join(dir, backupPrefix+now.Format("20060102-150405.000000")+backupSuffix)
	if err := s.cipher.EncryptFile(tmp, dst); err != nil {
		return "", fmt.Errorf("cifrar respaldo: %w", err)
	}
	if err := os.Chmod(dst, 0o600); err != nil && !os.IsPermission(err) {
		s.log.Warn("respaldos: no se pudo ajustar permisos", "path", dst, "err", err)
	}
	if err := s.st.SetSetting(ctx, SettingLastBackup, formatTime(now)); err != nil {
		return "", err
	}

	keep := s.backupRetention(ctx)
	if removed, err := pruneBackups(dir, keep); err != nil {
		s.log.Warn("respaldos: no se pudo aplicar la retención", "err", err)
	} else if removed > 0 {
		s.log.Info("respaldos: retención aplicada", "eliminados", removed, "conservados", keep)
	}

	s.log.Info("respaldos: copia cifrada creada", "path", dst)
	return dst, nil
}

// MaybeBackup crea un respaldo solo si el último tiene más de interval.
func (s *Service) MaybeBackup(ctx context.Context, dir string, interval time.Duration) (string, bool, error) {
	last, err := s.st.GetSetting(ctx, SettingLastBackup)
	if err != nil {
		return "", false, err
	}
	if last != "" {
		if t, err := time.Parse(time.RFC3339Nano, last); err == nil {
			if nowUTC().Sub(t) < interval {
				return "", false, nil
			}
		}
	}
	path, err := s.BackupNow(ctx, dir)
	if err != nil {
		return "", false, err
	}
	return path, true, nil
}

// LastBackup devuelve el instante del último respaldo (cero si no hay).
func (s *Service) LastBackup(ctx context.Context) (time.Time, error) {
	raw, err := s.st.GetSetting(ctx, SettingLastBackup)
	if err != nil || raw == "" {
		return time.Time{}, err
	}
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return time.Time{}, nil
	}
	return t, nil
}

// EnsureBackupRetention fija la retención por defecto si aún no está guardada.
func (s *Service) EnsureBackupRetention(ctx context.Context, keep int) error {
	raw, err := s.st.GetSetting(ctx, SettingBackupRetention)
	if err != nil {
		return err
	}
	if strings.TrimSpace(raw) != "" {
		return nil
	}
	if keep < 1 {
		keep = defaultKeep
	}
	return s.st.SetSetting(ctx, SettingBackupRetention, strconv.Itoa(keep))
}

func (s *Service) backupRetention(ctx context.Context) int {
	raw, err := s.st.GetSetting(ctx, SettingBackupRetention)
	if err != nil {
		return defaultKeep
	}
	keep, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || keep < 1 {
		return defaultKeep
	}
	return keep
}

// pruneBackups conserva los keep respaldos más recientes.
func pruneBackups(dir string, keep int) (int, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}
	var files []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, backupPrefix) && strings.HasSuffix(name, backupSuffix) {
			files = append(files, name)
		}
	}
	if len(files) <= keep {
		return 0, nil
	}
	// El nombre incluye la fecha, así que ordenar por nombre ordena por tiempo.
	sort.Strings(files)
	removed := 0
	for _, name := range files[:len(files)-keep] {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			return removed, err
		}
		removed++
	}
	return removed, nil
}
