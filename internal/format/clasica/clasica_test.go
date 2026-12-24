package clasica

import "testing"

func TestCivilConRuido(t *testing.T) {
	for input, expected := range map[string]string{
		"SOLTERA A TE L":    "SOLTERA",
		"DIVORCIADO X AE H": "DIVORCIADO",
		"UNION DE HECHO":    "UNION DE HECHO",
	} {
		if got := normalizeCivil(input); got != expected {
			t.Errorf("%q: resultado %q, esperado %q", input, got, expected)
		}
	}
}
