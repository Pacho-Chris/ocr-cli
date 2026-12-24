package pipeline

import (
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestValidationErrors(t *testing.T) {
	ctx := context.Background()

	_, err := Procesar(ctx, Request{Formato: "azul", Anverso: "a.jpg", Reverso: "b.jpg", Imagenes: []string{"c.jpg"}})
	if err == nil || !strings.Contains(err.Error(), "no se pasan imágenes posicionales") {
		t.Errorf("error = %v", err)
	}

	_, err = Procesar(ctx, Request{Formato: "azul"})
	if err == nil || !strings.Contains(err.Error(), "2 imágenes") {
		t.Errorf("error = %v", err)
	}

	_, err = Procesar(ctx, Request{Formato: "azul", Anverso: "a.jpg"})
	if err == nil || !strings.Contains(err.Error(), "falta la imagen del otro lado") {
		t.Errorf("error = %v", err)
	}

	_, err = Procesar(ctx, Request{Formato: "azul", Lado: "arriba"})
	if err == nil || !strings.Contains(err.Error(), "-lado inválido") {
		t.Errorf("lado inválido error = %v", err)
	}

	_, err = Procesar(ctx, Request{Formato: "azul", Lado: "anverso"})
	if err == nil || !strings.Contains(err.Error(), "1 imagen") {
		t.Errorf("lado sin imagen error = %v", err)
	}
}

func TestResolveFormat(t *testing.T) {
	if _, err := ResolveFormat(""); err == nil || !strings.Contains(err.Error(), "se requiere indicar") {
		t.Fatalf("format vacío err = %v, quiero error por formato obligatorio", err)
	}
	if p, err := ResolveFormat("AZUL"); err != nil || p.ID != "azul" {
		t.Fatalf("format AZUL = %q, %v", p.ID, err)
	}
	if _, err := ResolveFormat("inexistente"); err == nil || !strings.Contains(err.Error(), "azul") {
		t.Fatalf("format desconocido err = %v", err)
	}
	ids := map[string]bool{}
	for _, p := range Formats() {
		ids[p.ID] = true
	}
	if !ids["azul"] || !ids["amarilla"] || !ids["guayaquil"] {
		t.Errorf("Formats() = %+v, quiero azul, amarilla y guayaquil", Formats())
	}
}

func TestCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := Procesar(ctx, Request{Anverso: "a.jpg", Reverso: "b.jpg"})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, quiero context.Canceled", err)
	}
}

func TestLowQualityRejected(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "chica.png")
	img := image.NewRGBA(image.Rect(0, 0, 100, 80))
	for y := 0; y < 80; y++ {
		for x := 0; x < 100; x++ {
			img.Set(x, y, color.RGBA{R: 120, G: 130, B: 140, A: 255})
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
	f.Close()

	_, err = Procesar(context.Background(), Request{
		Anverso: path, Reverso: path, Formato: "azul", SinWeb: true, Timeout: 5 * time.Second,
	})
	var pe *Error
	if !errors.As(err, &pe) {
		t.Fatalf("err = %v, quiero *pipeline.Error", err)
	}
	if !strings.Contains(pe.Message, "no tiene calidad suficiente") {
		t.Errorf("mensaje = %q", pe.Message)
	}
	if !strings.Contains(pe.Message, "Acercate") {
		t.Errorf("el mensaje debería incluir sugerencias para mejorar la foto: %q", pe.Message)
	}

	// En modo de un lado, la confirmación permite continuar sin -forzar.
	confirmed := false
	_, err = Procesar(context.Background(), Request{
		Formato: "azul", Lado: "anverso", Anverso: path,
		ConfirmarCalidad: func(msg string) bool { confirmed = true; return false },
	})
	if !confirmed || !errors.As(err, &pe) || !strings.Contains(pe.Message, "cancelado") {
		t.Errorf("confirmación rechazada: confirmed=%v err=%v", confirmed, err)
	}
}
