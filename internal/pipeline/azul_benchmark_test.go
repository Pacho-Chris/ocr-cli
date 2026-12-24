package pipeline

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// BenchmarkAzul incluye MRZ y códigos, sin enviar datos al Registro Civil.
// No se imprimen ni se guardan los campos personales.
func BenchmarkAzul(b *testing.B) {
	dir := filepath.Join("..", "..", "cedulas_prueba", "cedulasAzules")
	for i, ext := range []string{"jpg", "png", "png", "jpeg", "jpg", "jpg"} {
		b.Run(fmt.Sprintf("caso%d", i+1), func(b *testing.B) {
			path := func(side string) string {
				return filepath.Join(dir, fmt.Sprintf("%s%d.%s", side, i+1, ext))
			}
			req := Request{
				Formato: "azul", Anverso: path("anverso"), Reverso: path("reverso"),
				SinWeb: true, Forzar: true,
			}
			for _, file := range []string{req.Anverso, req.Reverso} {
				if _, err := os.Stat(file); os.IsNotExist(err) {
					b.Skip("requiere las fotos locales")
				}
			}
			b.ResetTimer()
			for n := 0; n < b.N; n++ {
				if _, err := Procesar(context.Background(), req); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
