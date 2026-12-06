package domain

import "testing"

func TestNormalizeRIF(t *testing.T) {
	cases := map[string]string{
		"j-12345678-5":   "J-12345678-5",
		"J 12345678 5":   "J-12345678-5",
		"j123456785":     "J-12345678-5",
		"V.12.345.678.0": "V-12345678-0",
		"v30120382":      "V-30120382",
		"V.30.120.382":   "V-30120382",
		"V-3012038":      "V-3012038",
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
	if !RIFValid("V-30120382") {
		t.Error("una cédula de 8 dígitos debía ser válida")
	}
	if !RIFValid("E-3012038") {
		t.Error("una cédula de 7 dígitos debía ser válida")
	}
	if !RIFValid("V-301203") {
		t.Error("una cédula de 6 dígitos debía ser válida")
	}
	if !RIFValid("J-30120382") {
		t.Error("un documento de 8 dígitos debía aceptarse sin dígito verificador")
	}
	if !RIFWellFormed("V-12345678-9") {
		t.Error("la estructura debía aceptarse aunque el dígito no cuadre")
	}
	if !RIFWellFormed("V-30120382") {
		t.Error("la cédula de 8 dígitos debía tener estructura válida")
	}
	if RIFWellFormed("V-1234-9") {
		t.Error("una estructura incompleta no debía aceptarse")
	}
	if RIFWellFormed("V-12345") {
		t.Error("un número de 5 dígitos no debía aceptarse")
	}
}
