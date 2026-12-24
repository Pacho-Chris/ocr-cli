package main

import (
	"testing"

	"ocr-cli/internal/output"
)

func TestEvaluateFields(t *testing.T) {
	name, surname := "ANA MARIA", "LOPEZ"
	values, err := benchmarkValues(output.Datos{Nombres: &name, Apellidos: &surname})
	if err != nil {
		t.Fatal(err)
	}
	stats := map[string]fieldStats{}
	if evaluateFields(stats, map[string]string{"nombres": name, "apellidos": "LOPEZ ROJAS", "madre": "MARIA"}, values) {
		t.Fatal("no detectó campos incompletos")
	}
	if !evaluateFields(stats, map[string]string{"nombres": name}, values) || stats["nombres"].Correctos != 2 || stats["apellidos"].Incorrectos != 1 || stats["madre"].Vacios != 1 {
		t.Fatalf("estadísticas: %+v", stats)
	}
}
