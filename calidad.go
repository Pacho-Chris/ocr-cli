package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"ocr-cli/internal/quality"
	"ocr-cli/internal/scan"
)

const calidadUsage = `Uso:
  ocr-cli calidad <imagen> [<imagen>...] [opciones]

Revisa si una o más fotos de cédula cumplen los requisitos de calidad
(resolución, nitidez, iluminación y detección de tarjeta) y sugiere cómo
mejorarlas. No ejecuta OCR ni la verificación web.

Opciones:
  -texto        imprime un resumen legible en vez de JSON
  -h, -help     muestra esta ayuda

Códigos de salida:
  0  todas las imágenes cumplen (pueden tener avisos no bloqueantes)
  1  alguna imagen no cumple los requisitos o no se pudo leer
  2  error de uso
`

type calidadImagen struct {
	Archivo string `json:"archivo"`
	quality.Report
}

type calidadSalida struct {
	Version  int             `json:"version"`
	Tipo     string          `json:"tipo"`
	Imagenes []calidadImagen `json:"imagenes"`
}

func runCalidad(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("ocr-cli calidad", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, calidadUsage) }
	asText := fs.Bool("texto", false, "salida legible")

	flagArgs, pos := splitArgs(args, map[string]bool{})
	if err := fs.Parse(flagArgs); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if len(pos) == 0 {
		fmt.Fprintln(stderr, "error: se requiere al menos 1 imagen")
		fmt.Fprint(stderr, calidadUsage)
		return 2
	}

	items := make([]calidadImagen, 0, len(pos))
	allOK := true
	for _, path := range pos {
		rep, err := scan.QualityReport(path)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		if !rep.Apto {
			allOK = false
		}
		items = append(items, calidadImagen{Archivo: path, Report: rep})
	}

	if *asText {
		fmt.Fprint(stdout, formatCalidadText(items))
	} else {
		out, err := json.MarshalIndent(calidadSalida{
			Version:  1,
			Tipo:     "calidad",
			Imagenes: items,
		}, "", "  ")
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		fmt.Fprint(stdout, string(out)+"\n")
	}
	if !allOK {
		return 1
	}
	return 0
}

func formatCalidadText(items []calidadImagen) string {
	var sb strings.Builder
	for i, it := range items {
		if i > 0 {
			sb.WriteString("\n")
		}
		estado := "OK"
		switch it.Estado {
		case quality.EstadoAviso:
			estado = "OK con avisos"
		case quality.EstadoRechazada:
			estado = "NO CUMPLE"
		}
		fmt.Fprintf(&sb, "%s: %s\n", it.Archivo, estado)
		m := it.Metricas
		fmt.Fprintf(&sb, "  %dx%d px · nitidez %.1f · brillo %.1f\n", m.Ancho, m.Alto, m.Nitidez, m.Brillo)
		for _, is := range it.Problemas {
			fmt.Fprintf(&sb, "  - %s\n", is.Mensaje)
			for _, sug := range is.Sugerencias {
				fmt.Fprintf(&sb, "      · %s\n", sug)
			}
		}
	}
	return sb.String()
}
