package pipeline

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"ocr-cli/internal/merge"
)

// Las fotos privadas no se distribuyen. Las dos versiones de un mismo
// documento permiten comprobar estabilidad sin guardar identificadores.
func TestOriginalesPDF(t *testing.T) {
	if os.Getenv("OCR_TEST_PDF") != "1" {
		t.Skip("requiere OCR_TEST_PDF=1 y las fotos locales")
	}
	for _, tc := range []struct{ formato, carpeta, numero, prefijo string }{
		{"azul", "cedulasAzules", "3", "original-"},
		{"amarilla", "cedulasAmarillas", "1", "original-"},
		{"guayaquil", "cedulasGuayaquil", "1", "orginal-"},
	} {
		t.Run(tc.formato, func(t *testing.T) {
			dir := filepath.Join("..", "..", "cedulas_prueba", tc.carpeta)
			read := func(front, back string) merge.CedulaFinal {
				t.Helper()
				res, err := Procesar(context.Background(), Request{
					Formato: tc.formato, SoloOCR: true, Lang: "spa+eng",
					Anverso: filepath.Join(dir, front+"anverso"+tc.numero+".png"),
					Reverso: filepath.Join(dir, back+"reverso"+tc.numero+".png"),
				})
				if err != nil {
					t.Fatalf("falló la extracción sin forzar: %v", err)
				}
				expected := 14
				if tc.formato == "amarilla" {
					expected = 15
				}
				if len(res.Procedencia) != expected || res.Web != nil || res.MRZChecks != 0 {
					t.Errorf("campos: %d, esperados: %d; comprobar fuentes", len(res.Procedencia), expected)
				}
				for field, source := range res.Procedencia {
					if source != "ocr" {
						t.Errorf("fuente inesperada para %s", field)
					}
				}
				if res.Cedula.FechaEmision == "" || res.Cedula.FechaEmision >= res.Cedula.FechaVencimiento {
					t.Error("vigencia incoherente")
				}
				return res.Cedula
			}
			original := read(tc.prefijo, "original-")
			if tc.formato != "guayaquil" && original != read("", "") {
				t.Error("la extracción del original difiere de la versión de mayor resolución")
			}
		})
	}
}
