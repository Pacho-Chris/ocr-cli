package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRunRequiereFormato(t *testing.T) {
	for _, args := range [][]string{
		{"a.jpg", "b.jpg"},
		{"-motor", "ia", "a.jpg", "b.jpg"},
	} {
		var out, errb bytes.Buffer
		if code := run(args, &out, &errb); code != 2 {
			t.Errorf("run(%v) = %d, quiero 2 (stderr=%q)", args, code, errb.String())
		}
		if !strings.Contains(errb.String(), "se requiere -formato") {
			t.Errorf("stderr inesperado para %v: %q", args, errb.String())
		}
	}
}

func TestRunValidacionOpciones(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"-formato", "verde", "a.jpg", "b.jpg"}, "formato"},
		{[]string{"-formato", "azul", "-motor", "magia", "a.jpg", "b.jpg"}, "motor"},
		{[]string{"-formato", "azul", "-lado", "arriba", "a.jpg"}, "lado"},
		{[]string{"-formato", "azul", "-salida", "xml", "a.jpg", "b.jpg"}, "salida"},
		{[]string{"-formato", "azul", "a.jpg"}, "2 imágenes"},
		{[]string{"-formato", "azul", "-lado", "ambos", "a.jpg"}, "2 imágenes"},
		{[]string{"-formato", "azul", "-lado", "anverso", "a.jpg", "b.jpg"}, "1 imagen"},
		{[]string{"-formato", "azul", "-lado", "reverso"}, "1 imagen"},
	}
	for _, tc := range cases {
		var out, errb bytes.Buffer
		if code := run(tc.args, &out, &errb); code != 2 {
			t.Errorf("run(%v) = %d, quiero 2 (stderr=%q)", tc.args, code, errb.String())
		}
		if !strings.Contains(errb.String(), tc.want) {
			t.Errorf("run(%v) stderr=%q, quiero mención a %q", tc.args, errb.String(), tc.want)
		}
	}
}

func TestAyudaSimplificada(t *testing.T) {
	help := usageText()
	for _, want := range []string{
		"ocr-cli -formato <azul|amarilla|guayaquil>",
		"-motor string",
		"-lado string",
		"-salida string",
		"ocr-cli mejorar",
		"ocr-cli calidad",
		"ocr-cli serve",
	} {
		if !strings.Contains(help, want) {
			t.Errorf("la ayuda no contiene %q:\n%s", want, help)
		}
	}
	for _, legacy := range []string{"cedula-azul", "cedula-amarilla", "ocr-cli anverso", "ocr-cli reverso", "-forzar", "-ia string"} {
		if strings.Contains(help, legacy) {
			t.Errorf("la ayuda todavía expone %q:\n%s", legacy, help)
		}
	}
}

func TestConfirmarCalidad(t *testing.T) {
	for input, want := range map[string]bool{
		"s\n": true, "S\n": true, "si\n": true, "sí\n": true,
		"n\n": false, "\n": false, "": false, "no\n": false,
	} {
		var errb bytes.Buffer
		got := confirmarCalidad("la foto no tiene calidad suficiente", strings.NewReader(input), &errb)
		if got != want {
			t.Errorf("confirmarCalidad(%q) = %v, quiero %v", input, got, want)
		}
		if !strings.Contains(errb.String(), "¿Continuar de todos modos?") {
			t.Errorf("falta la pregunta de confirmación: %q", errb.String())
		}
	}
}

func TestComandosDeUtilidad(t *testing.T) {
	for _, args := range [][]string{
		{"calidad", "-h"},
		{"mejorar", "-h"},
		{"serve", "-h"},
		{"ia", "doctor", "-h"},
		{"benchmark", "-h"},
	} {
		var out, errb bytes.Buffer
		if code := run(args, &out, &errb); code != 0 {
			t.Errorf("run(%v) = %d, quiero 0 (stderr=%q)", args, code, errb.String())
		}
	}
}
