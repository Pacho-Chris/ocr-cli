package cedula

import "testing"

func TestNormalizeEstadoCivil(t *testing.T) {
	cases := []struct{ raw, sexo, want string }{
		{"SOLTERO", "HOMBRE", "SOLTERO"},
		{"SOLTERD", "HOMBRE", "SOLTERO"},
		{"SOLTERD", "MUJER", "SOLTERA"},
		{"AY SOLTERO", "HOMBRE", "SOLTERO"},
		{"CASADA", "MUJER", "CASADA"},
		{"UNION DE HECHO", "MUJER", "UNION DE HECHO"},
		{"LN Y", "HOMBRE", "LN Y"},
	}
	for _, tc := range cases {
		if got := NormalizeEstadoCivil(tc.raw, tc.sexo); got != tc.want {
			t.Errorf("NormalizeEstadoCivil(%q, %q) = %q, quiero %q", tc.raw, tc.sexo, got, tc.want)
		}
	}
}
