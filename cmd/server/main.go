package main

import (
	"context"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"surgistock/internal/config"
	"surgistock/internal/secret"
	"surgistock/internal/service"
	"surgistock/internal/store"
	"surgistock/internal/web"
)

func main() {
	cfg := config.Load()

	addrFlag := flag.String("addr", cfg.Addr, "Dirección de escucha HTTP (ej. 127.0.0.1:8080)")
	dbFlag := flag.String("db", cfg.DBPath, "Ruta al archivo de base de datos SQLite")
	seedFlag := flag.Bool("seed", cfg.SeedDemo, "Cargar catálogo de demostración si la base está vacía")
	flag.Parse()

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))

	// La clave maestra deja de ser un requisito de arranque: si no viene por
	// entorno, se genera una vez y se guarda junto a la base de datos. Así el
	// sistema queda operativo solo con el login, sin configuración adicional.
	masterKey := cfg.MasterKey
	if masterKey == "" {
		key, path, created, err := secret.LoadOrCreateMasterKey(cfg.DataDir)
		if err != nil {
			logger.Error("no se pudo preparar la clave maestra local", "err", err)
			os.Exit(1)
		}
		masterKey = key
		if created {
			logger.Info("clave maestra local generada", "path", path)
		} else {
			logger.Info("clave maestra local cargada", "path", path)
		}
	}
	cipher, err := secret.NewFromKey(masterKey)
	if err != nil {
		logger.Error("clave maestra inválida", "err", err)
		os.Exit(1)
	}

	logger.Info("configuración de datos",
		"data_dir", cfg.DataDir, "db", *dbFlag, "uploads", cfg.UploadsDir, "backups", cfg.BackupsDir)

	logger.Info("abriendo base de datos", "path", *dbFlag)
	st, err := store.Open(*dbFlag)
	if err != nil {
		logger.Error("no se pudo abrir la base de datos", "err", err)
		os.Exit(1)
	}
	defer st.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	logger.Info("aplicando migraciones SQL")
	if err := st.Migrate(ctx); err != nil {
		logger.Error("no se pudieron aplicar las migraciones", "err", err)
		os.Exit(1)
	}

	svc := service.New(st).WithLogger(logger).WithCipher(cipher)

	// Migración única: secretos que quedaron en texto plano de versiones
	// anteriores se cifran ahora, dejando rastro en auditoría.
	if migrated, err := svc.EncryptLegacySecrets(ctx); err != nil {
		logger.Error("no se pudieron cifrar los secretos heredados", "err", err)
		os.Exit(1)
	} else if migrated {
		logger.Info("secretos heredados cifrados en reposo")
	}

	if err := svc.EnsureBackupRetention(ctx, cfg.BackupRetention); err != nil {
		logger.Warn("no se pudo fijar la retención de respaldos", "err", err)
	}

	// Primera cuenta: sin usuarios no hay forma de entrar al sistema.
	created, err := svc.EnsureInitialAdmin(ctx, cfg.AdminUser, cfg.AdminPassword)
	if err != nil {
		logger.Error("no se pudo crear el usuario inicial", "err", err)
		os.Exit(1)
	}
	if created {
		logger.Warn("usuario inicial creado; cambia la contraseña al entrar",
			"usuario", cfg.AdminUser,
			"detalle", "por defecto admin/admin; credencial débil para LAN/VPN, no expongas el servidor sin TLS")
	} else if cfg.AdminPassword != "" {
		logger.Info("ya existen cuentas: SURGISTOCK_ADMIN_PASSWORD no se aplica",
			"detalle", "usa /usuarios para resetear o /seguridad/password para cambiarla")
	}
	if n, err := svc.PurgeExpiredSessions(ctx); err == nil && n > 0 {
		logger.Info("sesiones vencidas eliminadas", "cantidad", n)
	}

	if *seedFlag {
		logger.Info("verificando datos de demostración (seed)")
		if err := svc.SeedDemo(ctx); err != nil {
			logger.Error("error al cargar datos de demostración", "err", err)
			os.Exit(1)
		}
	}

	// Categoría "General": destino por defecto de los productos sin categoría.
	if _, err := svc.EnsureGeneralCategory(ctx); err != nil {
		logger.Error("no se pudo preparar la categoría General", "err", err)
		os.Exit(1)
	}

	// Importaciones interrumpidas por un cierre previo quedan reintentables.
	if _, err := svc.RecoverStaleImports(ctx); err != nil {
		logger.Error("no se pudieron recuperar importaciones interrumpidas", "err", err)
		os.Exit(1)
	}

	server, err := web.NewServer(svc, cfg.UploadsDir, cfg.BackupsDir, logger)
	if err != nil {
		logger.Error("no se pudo inicializar el servidor web", "err", err)
		os.Exit(1)
	}
	server.WithAllowedOrigins(cfg.AllowedOrigins)

	appCtx, appCancel := context.WithCancel(context.Background())
	defer appCancel()

	if cfg.BackupEnabled {
		go runBackups(appCtx, svc, cfg, logger)
	} else {
		logger.Warn("respaldos automáticos desactivados (SURGISTOCK_BACKUP=false)")
	}

	httpServer := &http.Server{
		Addr:           *addrFlag,
		Handler:        server.Handler(),
		ReadTimeout:    15 * time.Second,
		WriteTimeout:   30 * time.Second,
		IdleTimeout:    60 * time.Second,
		MaxHeaderBytes: 1 << 20,
	}

	if !isLoopback(*addrFlag) {
		logger.Warn("el servidor escucha fuera de loopback; expón solo a través de Caddy con TLS",
			"addr", *addrFlag)
	}

	shutdownErrors := make(chan error, 1)
	go func() {
		logger.Info("iniciando servidor web", "addr", *addrFlag)
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			shutdownErrors <- err
		}
	}()

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)

	select {
	case err := <-shutdownErrors:
		logger.Error("error fatal en el servidor", "err", err)
		appCancel()
		os.Exit(1)
	case sig := <-sigChan:
		logger.Info("señal de apagado recibida", "signal", sig.String())
	}

	appCancel()

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()

	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		logger.Error("error durante el apagado elegante", "err", err)
		_ = httpServer.Close()
	}

	logger.Info("SurgiStock detenido correctamente")
}

// runBackups crea un respaldo cifrado al arrancar y luego una vez al día.
func runBackups(ctx context.Context, svc *service.Service, cfg config.Config, logger *slog.Logger) {
	run := func() {
		backupCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		path, created, err := svc.MaybeBackup(backupCtx, cfg.BackupsDir, 24*time.Hour)
		if err != nil {
			logger.Error("respaldos: fallo al crear la copia", "err", err)
			return
		}
		if created {
			logger.Info("respaldos: copia diaria creada", "path", path)
		}
	}

	run()
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			run()
		}
	}
}

func isLoopback(addr string) bool {
	host := addr
	if i := strings.LastIndex(addr, ":"); i >= 0 {
		host = addr[:i]
	}
	host = strings.Trim(host, "[]")
	switch strings.ToLower(host) {
	case "", "127.0.0.1", "localhost", "::1":
		return true
	}
	return false
}
