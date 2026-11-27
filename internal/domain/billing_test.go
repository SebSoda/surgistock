package domain

import "testing"

func TestNormalizeRIF(t *testing.T) {
	cases := map[string]string{
		"j-12345678-5":   "J-12345678-5",
		"J 12345678 5":   "J-12345678-5",
		"j123456785":     "J-12345678-5",
		"V.12.345.678.0": "V-12345678-0",
	}
	for raw, want := range cases {
		if got := NormalizeRIF(raw); got != want {
			t.Errorf("NormalizeRIF(%q) = %q, esperado %q", raw, got, want)
		}
	}
}

func TestRIFValid(t *testing.T) {
	// Dígito verificador calculado: J-12345678-5.
	if !RIFValid("J-12345678-5") {
		t.Error("J-12345678-5 debía ser válido")
	}
	if RIFValid("J-12345678-9") {
		t.Error("J-12345678-9 no debía ser válido")
	}
	if RIFValid("X-12345678-5") {
		t.Error("una letra no permitida no debía validar")
	}
	if !RIFWellFormed("V-12345678-9") {
		t.Error("la estructura debía aceptarse aunque el dígito no cuadre")
	}
	if RIFWellFormed("V-1234-9") {
		t.Error("una estructura incompleta no debía aceptarse")
	}
}
