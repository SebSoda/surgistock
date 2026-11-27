package service_test

import (
	"context"
	"errors"
	"testing"

	"surgistock/internal/domain"
	"surgistock/internal/service"
	"surgistock/internal/store"
)

func TestEnsureInitialAdminSeedsDefaultCredentials(t *testing.T) {
	svc := setupTestDB(t)
	ctx := context.Background()

	created, err := svc.EnsureInitialAdmin(ctx, "", "")
	if err != nil {
		t.Fatalf("EnsureInitialAdmin: %v", err)
	}
	if !created {
		t.Fatal("se esperaba la creación del administrador inicial")
	}

	user, err := svc.Authenticate(ctx, "admin", "admin")
	if err != nil {
		t.Fatalf("autenticar admin/admin: %v", err)
	}
	if user.Role != domain.RoleSocio {
		t.Fatalf("rol = %q, esperado socio", user.Role)
	}
	if !user.IsActive {
		t.Fatal("el administrador inicial debe estar activo")
	}

	// La segunda llamada no duplica ni pisa la cuenta.
	created, err = svc.EnsureInitialAdmin(ctx, "", "")
	if err != nil {
		t.Fatalf("segunda llamada: %v", err)
	}
	if created {
		t.Fatal("no debe crear otra cuenta si ya existen usuarios")
	}
}

func TestEnsureInitialAdminDoesNotTouchExistingUsers(t *testing.T) {
	svc := setupTestDB(t)
	ctx := context.Background()

	if _, _, err := svc.CreateUser(ctx, service.CreateUserInput{
		Username:    "socio",
		DisplayName: "Socio existente",
		Role:        domain.RoleSocio,
		Password:    "clave-larga-123",
	}); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	created, err := svc.EnsureInitialAdmin(ctx, "admin", "admin")
	if err != nil {
		t.Fatalf("EnsureInitialAdmin: %v", err)
	}
	if created {
		t.Fatal("no debe crear admin cuando ya hay cuentas")
	}
	if _, err := svc.UserByID(ctx, "usr_inexistente"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("consulta inesperada: %v", err)
	}
	if _, err := svc.Store().UserByUsername(ctx, "admin"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("admin no debe existir en una base con usuarios: %v", err)
	}
}
