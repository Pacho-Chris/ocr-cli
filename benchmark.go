package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ocr-cli/internal/ai"
	"ocr-cli/internal/output"
	"ocr-cli/internal/pipeline"
)

type benchmarkCase struct {
	Formato  string            `json:"formato"`
	Anverso  string            `json:"anverso"`
	Reverso  string            `json:"reverso"`
	Esperado map[string]string `json:"esperado"`
}

type fieldStats struct {
	Correctos   int `json:"correctos"`
	Incorrectos int `json:"incorrectos"`
	Vacios      int `json:"vacios"`
}

// Se comparan los mismos datos que recibe el consumidor del JSON público.
func benchmarkValues(data output.Datos) (map[string]*string, error) {
	buf, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	var values map[string]*string
	err = json.Unmarshal(buf, &values)
	return values, err
}

func evaluateFields(stats map[string]fieldStats, expected map[string]string, got map[string]*string) bool {
	exact := true
	for field, want := range expected {
		s := stats[field]
		switch v := got[field]; {
		case v == nil || *v == "":
			s.Vacios++
			exact = false
		case *v == want:
			s.Correctos++
		default:
			s.Incorrectos++
			exact = false
		}
		stats[field] = s
	}
	return exact
}

func runBenchmark(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("ocr-cli benchmark", flag.ContinueOnError)
	fs.SetOutput(stderr)
	motor := fs.String("motor", "ocr", "motor de texto: ocr o ia")
	valueFlags := map[string]bool{"motor": true}
	flagArgs, pos := splitArgs(args, valueFlags)
	if err := fs.Parse(flagArgs); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if len(pos) != 1 {
		fmt.Fprintln(stderr, "uso: ocr-cli benchmark <casos.json> [-motor ocr|ia]")
		return 2
	}
	args = pos
	aiOpts := ai.DefaultOptions()
	switch strings.ToLower(strings.TrimSpace(*motor)) {
	case "", "ocr":
		aiOpts.Mode = ai.ModeOff
	case "ia":
		aiOpts.Mode = ai.ModeMotor
	default:
		fmt.Fprintf(stderr, "error: valor de -motor inválido %q (usá ocr o ia)\n", *motor)
		return 2
	}
	raw, err := os.ReadFile(args[0])
	if err != nil {
		fmt.Fprintln(stderr, "no se pudo leer el archivo de casos")
		return 1
	}
	var cases []benchmarkCase
	if json.Unmarshal(raw, &cases) != nil || len(cases) == 0 {
		fmt.Fprintln(stderr, "se requiere una lista JSON de casos")
		return 2
	}
	keys, err := benchmarkValues(output.Datos{})
	if err != nil {
		return 1
	}
	for i, c := range cases {
		if _, err := pipeline.ResolveFormat(c.Formato); err != nil || c.Formato == "" || c.Anverso == "" || c.Reverso == "" || filepath.IsAbs(c.Anverso) || filepath.IsAbs(c.Reverso) {
			fmt.Fprintf(stderr, "caso %d: indicá formato y rutas relativas de anverso y reverso\n", i+1)
			return 2
		}
		for field, value := range c.Esperado {
			if _, ok := keys[field]; !ok || strings.TrimSpace(value) == "" {
				fmt.Fprintf(stderr, "caso %d: campo desconocido o valor vacío\n", i+1)
				return 2
			}
		}
	}
	dir := filepath.Dir(args[0])
	report := struct {
		Casos     int                   `json:"casos"`
		Evaluados int                   `json:"casos_con_referencia"`
		Presentes map[string]int        `json:"campos_presentes"`
		Exactos   int                   `json:"casos_exactos"`
		Errores   int                   `json:"errores_procesamiento"`
		Campos    map[string]fieldStats `json:"campos"`
		Segundos  float64               `json:"segundos"`
	}{Casos: len(cases), Campos: map[string]fieldStats{}, Presentes: map[string]int{}}
	start := time.Now()
	for i, c := range cases {
		r, err := pipeline.Procesar(context.Background(), pipeline.Request{
			Formato: c.Formato, Anverso: filepath.Join(dir, c.Anverso), Reverso: filepath.Join(dir, c.Reverso),
			SoloOCR: true, AI: aiOpts, Forzar: true, Lang: "spa+eng",
		})
		if err != nil {
			fmt.Fprintf(stderr, "caso %d: error de procesamiento\n", i+1)
			report.Errores++
			continue
		}
		values, err := benchmarkValues(output.Estandar(r).Datos)
		if err != nil {
			return 1
		}
		for field, v := range values {
			if v != nil && *v != "" {
				report.Presentes[field]++
			}
		}
		if len(c.Esperado) > 0 {
			report.Evaluados++
			if evaluateFields(report.Campos, c.Esperado, values) {
				report.Exactos++
			}
		}
	}
	report.Segundos = time.Since(start).Seconds()
	if json.NewEncoder(stdout).Encode(report) != nil || report.Errores > 0 {
		return 1
	}
	return 0
}
