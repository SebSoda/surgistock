package auth

import "testing"

func TestPasswordHashAndVerify(t *testing.T) {
	hash, err := HashPassword("correcto-horse-battery")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if !VerifyPassword(hash, "correcto-horse-battery") {
		t.Fatal("la contraseña correcta no validó")
	}
	if VerifyPassword(hash, "incorrecta") {
		t.Fatal("una contraseña incorrecta validó")
	}
	if VerifyPassword("basura", "x") {
		t.Fatal("un hash malformado validó")
	}
	if VerifyPassword("", "") {
		t.Fatal("un hash vacío validó")
	}
}

func TestPasswordHashesAreSalted(t *testing.T) {
	a, err := HashPassword("misma-contraseña")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	b, err := HashPassword("misma-contraseña")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if a == b {
		t.Fatal("dos hashes de la misma contraseña no deben coincidir")
	}
}

func TestValidatePassword(t *testing.T) {
	if err := ValidatePassword("corta"); err == nil {
		t.Fatal("se esperaba error con contraseña corta")
	}
	if err := ValidatePassword("diez-caracteres"); err != nil {
		t.Fatalf("contraseña válida rechazada: %v", err)
	}
}

func TestRandomTokenIsHashed(t *testing.T) {
	token, err := RandomToken(32)
	if err != nil {
		t.Fatalf("RandomToken: %v", err)
	}
	if len(token) < 40 {
		t.Fatalf("token demasiado corto: %q", token)
	}
	if HashToken(token) == token {
		t.Fatal("el token se guardó sin hash")
	}
}
