package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/disintegration/imaging"

	"ocr-cli/internal/card"
)

func writeTestCardPNG(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 800, 600))
	for y := 0; y < 600; y++ {
		for x := 0; x < 800; x++ {
			c := color.RGBA{25, 20, 15, 255}
			if x >= 100 && x < 580 && y >= 120 && y < 423 {
				c = color.RGBA{235, 232, 225, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestRunMejorarErroresDeUso(t *testing.T) {
	cases := [][]string{
		{"mejorar"},
		{"mejorar", "a.png", "b.png", "-o", "salida.png"},
		{"mejorar", "a.png", "-o", "salida.png", "-dir", "salida"},
		{"mejorar", "a.png", "-calidad", "0"},
		{"mejorar", "a.png", "-contraste", "101"},
		{"mejorar", "a.png", "-ancho", "-1"},
	}
	for _, args := range cases {
		var out, errb bytes.Buffer
		if code := run(args, &out, &errb); code != 2 {
			t.Errorf("run(%v) = %d, quiero 2 (stderr=%q)", args, code, errb.String())
		}
	}
}

func TestRunMejorarEndToEnd(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "foto.png")
	out := filepath.Join(dir, "salida.png")
	writeTestCardPNG(t, in)

	var stdout, stderr bytes.Buffer
	code := run([]string{"mejorar", in, "-o", out, "-ancho", "300"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("código %d, stderr=%q", code, stderr.String())
	}
	if got := strings.TrimSpace(stdout.String()); got != out {
		t.Fatalf("stdout = %q, quiero %q", got, out)
	}
	if !strings.Contains(stderr.String(), "tarjeta recortada") {
		t.Errorf("stderr sin confirmación de recorte: %q", stderr.String())
	}
	info, err := os.Stat(out)
	if err != nil {
		t.Fatalf("no se creó la salida: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("permisos = %o, quiero 600", info.Mode().Perm())
	}
	saved, err := imaging.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	wantH := int(math.Round(300 / card.AspectRatio))
	if b := saved.Bounds(); b.Dx() != 300 || b.Dy() != wantH {
		t.Errorf("tamaño guardado %dx%d, esperado 300x%d", b.Dx(), b.Dy(), wantH)
	}
}

func TestRunMejorarNombresUnicosYJPEG(t *testing.T) {
	dir := t.TempDir()
	in1 := filepath.Join(dir, "uno", "foto.png")
	in2 := filepath.Join(dir, "dos", "foto.png")
	outDir := filepath.Join(dir, "salida")
	writeTestCardPNG(t, in1)
	writeTestCardPNG(t, in2)

	var stdout, stderr bytes.Buffer
	code := run([]string{"mejorar", in1, in2, "-dir", outDir, "-ancho", "300"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("código %d, stderr=%q", code, stderr.String())
	}
	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("se esperaban 2 salidas, obtenido %q", stdout.String())
	}
	if lines[0] == lines[1] {
		t.Fatalf("las salidas colisionaron: %q", lines[0])
	}
	if filepath.Base(lines[0]) != "foto-cedula.png" || filepath.Base(lines[1]) != "foto-cedula-2.png" {
		t.Errorf("nombres inesperados: %q y %q", lines[0], lines[1])
	}
	for _, p := range lines {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("falta la salida %s: %v", p, err)
		}
	}

	jpg := filepath.Join(dir, "salida.jpg")
	stdout.Reset()
	stderr.Reset()
	code = run([]string{"mejorar", in1, "-o", jpg, "-ancho", "300", "-calidad", "85"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("JPEG: código %d, stderr=%q", code, stderr.String())
	}
	if _, err := imaging.Open(jpg); err != nil {
		t.Errorf("JPEG inválido: %v", err)
	}
}
