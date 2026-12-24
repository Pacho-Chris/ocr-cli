// Comando ocr-cli extrae los datos de una cédula de identidad del Ecuador.
// La invocación principal recibe una o dos imágenes, según -lado, y el resto
// de las fuentes se utilizan automáticamente.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"strings"

	"ocr-cli/internal/ai"
	"ocr-cli/internal/merge"
	"ocr-cli/internal/output"
	"ocr-cli/internal/pipeline"
)

func formatIDs() string {
	ids := make([]string, 0, 3)
	for _, p := range pipeline.Formats() {
		ids = append(ids, p.ID)
	}
	return strings.Join(ids, ", ")
}

func usageText() string {
	return `Uso:
  ocr-cli -formato <azul|amarilla|guayaquil> [opciones] <anverso> [reverso]
  ocr-cli mejorar <imagen>...
  ocr-cli calidad <imagen>...
  ocr-cli serve [opciones]
  ocr-cli -h

Formatos disponibles: ` + formatIDs() + `

Opciones principales:
  -formato string    formato de la cédula (obligatorio)
  -motor string      ocr (Tesseract) o ia (GLM-OCR local) (default ocr)
  -lado string       ambos, anverso o reverso (default ambos)
  -salida string     json, datos, detallado o texto (default json)
  -o string          guarda la salida en un archivo con permisos privados
  -h, -help          muestra esta ayuda

Con -lado ambos (default) se pasan exactamente 2 imágenes: primero el
anverso y después el reverso. Con -lado anverso o -lado reverso se pasa
exactamente 1 imagen. Si una foto no cumple el control de calidad, el
comando pregunta si querés continuar igual. Para la cédula azul, si hay un
QR oficial, la consulta al Registro Civil se intenta automáticamente.

Comandos de utilidad:
  ocr-cli mejorar    recorta y mejora fotos sin ejecutar OCR
  ocr-cli calidad    evalúa resolución, nitidez, brillo y encuadre
  ocr-cli serve      levanta la interfaz web local

Soporte (uso técnico):
  ocr-cli ia doctor
  ocr-cli benchmark <casos.json>
  ocr-cli formatos
`
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usageText())
		return 2
	}
	switch args[0] {
	case "-h", "-help", "--help", "help":
		fmt.Fprint(stdout, usageText())
		return 0
	case "calidad":
		return runCalidad(args[1:], stdout, stderr)
	case "mejorar":
		return runMejorar(args[1:], stdout, stderr)
	case "formatos":
		return runFormatos(stdout)
	case "ia":
		return runIA(args[1:], stdout, stderr)
	case "benchmark":
		return runBenchmark(args[1:], stdout, stderr)
	case "serve":
		return runServe(args[1:], stdout, stderr)
	}
	return runExtraer(args, os.Stdin, stdout, stderr)
}

// splitArgs separa flags y argumentos posicionales permitiendo banderas
// intercaladas (el paquete flag de Go se detiene en el primer posicional).
func splitArgs(args []string, valueFlags map[string]bool) (flagArgs, pos []string) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			flagArgs = append(flagArgs, a)
			name := strings.TrimLeft(a, "-")
			if eq := strings.Index(name, "="); eq >= 0 {
				continue
			}
			if valueFlags[name] && i+1 < len(args) {
				flagArgs = append(flagArgs, args[i+1])
				i++
			}
			continue
		}
		pos = append(pos, a)
	}
	return flagArgs, pos
}

func checkTesseract(stderr io.Writer) bool {
	if _, err := exec.LookPath("tesseract"); err != nil {
		fmt.Fprintln(stderr, `error: no se encontró el binario "tesseract" en PATH.
Instalalo con:
  sudo pacman -S tesseract tesseract-data-spa tesseract-data-eng`)
		return false
	}
	return true
}

func debugLogger(enabled bool, stderr io.Writer) func(string, ...any) {
	return func(format string, a ...any) {
		if enabled {
			fmt.Fprintf(stderr, "debug: "+format+"\n", a...)
		}
	}
}

func runFormatos(stdout io.Writer) int {
	for _, p := range pipeline.Formats() {
		fmt.Fprintf(stdout, "%-10s %s — %s\n", p.ID, p.Name, p.Years)
	}
	return 0
}

func confirmarCalidad(mensaje string, stdin io.Reader, stderr io.Writer) bool {
	fmt.Fprintln(stderr, mensaje)
	fmt.Fprint(stderr, "¿Continuar de todos modos? [s/N]: ")
	reader := bufio.NewReader(stdin)
	line, _ := reader.ReadString('\n')
	answer := strings.ToLower(strings.TrimSpace(line))
	return answer == "s" || answer == "si" || answer == "sí"
}

// runExtraer implementa la acción principal del CLI.
func runExtraer(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("ocr-cli", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, usageText()) }

	formato := fs.String("formato", "", "formato de la cédula (obligatorio)")
	motor := fs.String("motor", "ocr", "motor de texto: ocr o ia")
	lado := fs.String("lado", "ambos", "lado a leer: ambos, anverso o reverso")
	salida := fs.String("salida", "json", "formato de salida: json, datos, detallado o texto")
	outPath := fs.String("o", "", "archivo de salida")

	valueFlags := map[string]bool{"formato": true, "motor": true, "lado": true, "salida": true, "o": true}
	flagArgs, pos := splitArgs(args, valueFlags)
	if err := fs.Parse(flagArgs); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	if strings.TrimSpace(*formato) == "" {
		fmt.Fprintf(stderr, "error: se requiere -formato (%s)\n", formatIDs())
		return 2
	}
	profile, err := pipeline.ResolveFormat(*formato)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}

	motorVal := strings.ToLower(strings.TrimSpace(*motor))
	aiOpts := ai.DefaultOptions()
	switch motorVal {
	case "", "ocr":
		aiOpts.Mode = ai.ModeOff
	case "ia":
		aiOpts.Mode = ai.ModeMotor
	default:
		fmt.Fprintf(stderr, "error: valor de -motor inválido %q (usá ocr o ia)\n", *motor)
		return 2
	}

	ladoVal := strings.ToLower(strings.TrimSpace(*lado))
	if ladoVal == "" {
		ladoVal = "ambos"
	}
	var anvPath, revPath string
	switch ladoVal {
	case "ambos":
		if len(pos) != 2 {
			fmt.Fprintln(stderr, "error: para -lado ambos se requieren exactamente 2 imágenes: anverso y reverso")
			return 2
		}
		anvPath, revPath = pos[0], pos[1]
	case "anverso":
		if len(pos) != 1 {
			fmt.Fprintln(stderr, "error: para -lado anverso se requiere exactamente 1 imagen")
			return 2
		}
		anvPath = pos[0]
	case "reverso":
		if len(pos) != 1 {
			fmt.Fprintln(stderr, "error: para -lado reverso se requiere exactamente 1 imagen")
			return 2
		}
		revPath = pos[0]
	default:
		fmt.Fprintf(stderr, "error: valor de -lado inválido %q (usá ambos, anverso o reverso)\n", *lado)
		return 2
	}

	salidaVal := strings.ToLower(strings.TrimSpace(*salida))
	if salidaVal == "" {
		salidaVal = "json"
	}
	switch salidaVal {
	case "json", "datos", "detallado", "texto":
	default:
		fmt.Fprintf(stderr, "error: valor de -salida inválido %q (usá json, datos, detallado o texto)\n", *salida)
		return 2
	}

	if !checkTesseract(stderr) {
		return 1
	}

	resultado, err := pipeline.Procesar(context.Background(), pipeline.Request{
		Anverso: anvPath,
		Reverso: revPath,
		Formato: profile.ID,
		Lado:    ladoVal,
		AI:      aiOpts,
		ConfirmarCalidad: func(mensaje string) bool {
			return confirmarCalidad(mensaje, stdin, stderr)
		},
	})
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	var out string
	if salidaVal == "texto" {
		out = formatCedulaText(resultado)
	} else {
		var payload any
		switch salidaVal {
		case "datos":
			payload = output.SoloDatosDe(resultado)
		case "detallado":
			payload = output.Detallado(resultado)
		default:
			payload = output.Estandar(resultado)
		}
		b, err := json.MarshalIndent(payload, "", "  ")
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		out = string(b) + "\n"
	}
	return writeOutput(out, *outPath, stdout, stderr)
}

func writeOutput(out, outPath string, stdout, stderr io.Writer) int {
	if outPath != "" {
		// Los datos son personales: el archivo se crea con permisos privados.
		f, err := os.OpenFile(outPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
		if err != nil {
			fmt.Fprintf(stderr, "error: no se pudo escribir %q: %v\n", outPath, err)
			return 1
		}
		if err := f.Chmod(0o600); err != nil {
			f.Close()
			fmt.Fprintf(stderr, "error: no se pudieron ajustar los permisos de %q: %v\n", outPath, err)
			return 1
		}
		if _, err := f.WriteString(out); err != nil {
			f.Close()
			fmt.Fprintf(stderr, "error: no se pudo escribir %q: %v\n", outPath, err)
			return 1
		}
		if err := f.Close(); err != nil {
			fmt.Fprintf(stderr, "error: no se pudo cerrar %q: %v\n", outPath, err)
			return 1
		}
		fmt.Fprintf(stderr, "guardado en %s\n", outPath)
		return 0
	}
	fmt.Fprint(stdout, out)
	return 0
}

func formatCedulaText(r merge.Resultado) string {
	var sb strings.Builder
	c := r.Cedula
	rows := [][2]string{
		{"numero_cedula", c.NumeroCedula},
		{"nombres", c.Nombres}, {"apellidos", c.Apellidos},
		{"sexo", c.Sexo}, {"nacionalidad", c.Nacionalidad},
		{"fecha_nacimiento", c.FechaNacimiento}, {"lugar_nacimiento", c.LugarNacimiento},
		{"estado_civil", c.EstadoCivil}, {"padre", c.Padre}, {"madre", c.Madre},
		{"conyuge", c.Conyuge},
		{"lugar_emision", c.LugarEmision}, {"fecha_emision", c.FechaEmision},
		{"fecha_vencimiento", c.FechaVencimiento},
		{"codigo_dactilar", c.CodigoDactilar}, {"instruccion", c.Instruccion},
	}
	for _, row := range rows {
		if row[1] != "" {
			fmt.Fprintf(&sb, "%s: %s\n", row[0], row[1])
		}
	}
	if len(r.Discrepancias) > 0 {
		sb.WriteString("\nDiscrepancias:\n")
		for _, d := range r.Discrepancias {
			fmt.Fprintf(&sb, "  %-20s usa %s (%s); valores:", d.Campo, d.FuenteUsada, d.ValorUsado)
			keys := make([]string, 0, len(d.Valores))
			for k := range d.Valores {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				fmt.Fprintf(&sb, " %s=%q", k, d.Valores[k])
			}
			sb.WriteString("\n")
		}
	}
	return sb.String()
}
