// Package webcheck consulta la página oficial de validación del Registro Civil
// a partir del enlace codificado en el QR del reverso, usando playwright-cli.
package webcheck

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Data contiene los campos oficiales que muestra la página de validación.
type Data struct {
	Nombres         string `json:"nombres,omitempty"`
	Apellidos       string `json:"apellidos,omitempty"`
	FechaNacimiento string `json:"fecha_nacimiento,omitempty"`
	Condicion       string `json:"condicion,omitempty"`
	LugarExpedicion string `json:"lugar_expedicion,omitempty"`
	FechaExpedicion string `json:"fecha_expedicion,omitempty"`
	Documento       string `json:"documento,omitempty"`
	EstadoDocumento string `json:"estado_documento,omitempty"`
	Vigente         *bool  `json:"vigente,omitempty"`
}

// Códigos estructurados de fallo de la verificación web.
const (
	CodigoQRNoLeido              = "QR_NO_LEIDO"
	CodigoURLNoOficial           = "QR_URL_NO_OFICIAL"
	CodigoPlaywrightNoDisponible = "WEB_PLAYWRIGHT_NO_DISPONIBLE"
	CodigoWebNoDisponible        = "WEB_NO_DISPONIBLE"
	CodigoWebTiempoAgotado       = "WEB_TIEMPO_AGOTADO"
	CodigoWebSinContenido        = "WEB_SIN_CONTENIDO"
	CodigoWebSinDatos            = "WEB_SIN_DATOS"
)

// Result es el resultado de la verificación web. URL es un dato interno con
// el token del documento y no debe serializarse en la salida pública.
type Result struct {
	Consultado bool   `json:"consultado"`
	URL        string `json:"url,omitempty"`
	OK         bool   `json:"ok"`
	Datos      *Data  `json:"datos,omitempty"`
	Error      string `json:"error,omitempty"`
	Codigo     string `json:"codigo,omitempty"`
}

// ValidateURL verifica que el enlace sea del dominio oficial del Registro Civil
// por HTTPS. Evita abrir URLs arbitrarias provenientes de un QR.
func ValidateURL(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil {
		return "", false
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return "", false
	}
	host := strings.ToLower(u.Hostname())
	if host != "qr.registrocivil.gob.ec" && !strings.HasSuffix(host, ".registrocivil.gob.ec") {
		return "", false
	}
	return u.String(), true
}

// Consultar abre la URL con playwright-cli, extrae el texto de la página y
// parsea los datos oficiales. Siempre cierra la sesión del navegador.
func Consultar(parent context.Context, rawURL string, timeout time.Duration) Result {
	valid, ok := ValidateURL(rawURL)
	if !ok {
		return Result{
			URL:    rawURL,
			Error:  "la URL del QR no pertenece al dominio oficial del Registro Civil",
			Codigo: CodigoURLNoOficial,
		}
	}
	res := Result{URL: valid}
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()

	cli, err := exec.LookPath("playwright-cli")
	if err != nil {
		res.Error = "playwright-cli no está instalado o no está en PATH"
		res.Codigo = CodigoPlaywrightNoDisponible
		return res
	}
	browser := os.Getenv("OCRCLI_PLAYWRIGHT_BROWSER")
	if browser == "" {
		browser = "chromium"
	}
	session := fmt.Sprintf("ocrcli-%d-%d", os.Getpid(), time.Now().UnixNano())
	baseArgs := []string{"-s=" + session}

	// Garantiza cerrar la sesión del navegador aunque falle algo.
	defer func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer closeCancel()
		_ = exec.CommandContext(closeCtx, cli, append(baseArgs, "close")...).Run()
	}()

	openCmd := exec.CommandContext(ctx, cli, append(baseArgs, "open", valid, "--browser", browser)...)
	if out, err := openCmd.CombinedOutput(); err != nil {
		res.Error = fmt.Sprintf("no se pudo abrir la página: %v (%s)", err, lastLine(string(out)))
		res.Codigo = CodigoWebNoDisponible
		return res
	}
	res.Consultado = true

	var text string
	for attempt := 0; attempt < 3; attempt++ {
		out, err := exec.CommandContext(ctx, cli, append(baseArgs, "eval", "() => document.body.innerText")...).CombinedOutput()
		if err == nil {
			if t := extractEvalText(string(out)); strings.TrimSpace(t) != "" {
				text = t
				if strings.Contains(strings.ToUpper(t), "NOMBRES") || strings.Contains(strings.ToUpper(t), "DOCUMENTO") {
					break
				}
			}
		}
		select {
		case <-ctx.Done():
			res.Error = "tiempo de espera agotado consultando la página"
			res.Codigo = CodigoWebTiempoAgotado
			return res
		case <-time.After(1200 * time.Millisecond):
		}
	}
	if strings.TrimSpace(text) == "" {
		res.Error = "no se pudo obtener el contenido de la página"
		res.Codigo = CodigoWebSinContenido
		return res
	}
	data := ParseText(text)
	if data.Nombres == "" && data.Apellidos == "" && data.Documento == "" {
		res.Datos = data
		res.Error = "la página no devolvió datos reconocibles"
		res.Codigo = CodigoWebSinDatos
		return res
	}
	res.Datos = data
	res.OK = true
	return res
}

// extractEvalText saca el resultado de la salida de `playwright-cli eval`.
func extractEvalText(out string) string {
	s := out
	if idx := strings.Index(s, "### Result"); idx >= 0 {
		s = s[idx+len("### Result"):]
	}
	if idx := strings.Index(s, "\n### "); idx >= 0 {
		s = s[:idx]
	}
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "\"") {
		var decoded string
		if err := json.Unmarshal([]byte(s), &decoded); err == nil {
			return decoded
		}
	}
	return s
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) == 0 {
		return ""
	}
	line := strings.TrimSpace(lines[len(lines)-1])
	if len(line) > 200 {
		line = line[:200]
	}
	return line
}

var (
	digitDateRe = regexp.MustCompile(`^(\d{1,2})[-/](\d{1,2})[-/](\d{4})$`)
	docInTextRe = regexp.MustCompile(`(?i)documento\s+([0-9O]{6,12})`)
)

// ParseText interpreta el texto plano de la página del Registro Civil.
func ParseText(text string) *Data {
	d := &Data{}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		key, rest, hasColon := splitColon(line)
		if !hasColon {
			continue
		}
		val := strings.TrimSpace(rest)
		if val == "" && i+1 < len(lines) {
			val = strings.TrimSpace(lines[i+1])
			if val != "" {
				i++
			}
		}
		switch normalizeLabel(key) {
		case "NOMBRES":
			d.Nombres = cleanValue(val)
		case "APELLIDOS":
			d.Apellidos = cleanValue(val)
		case "FECHANACIMIENTO":
			d.FechaNacimiento = normalizeDMY(val)
		case "CONDICIONDECEDULADO", "CONDICION":
			d.Condicion = cleanValue(val)
		case "LUGARDEEXPEDICION", "LUGAREXPEDICION":
			d.LugarExpedicion = cleanValue(val)
		case "FECHADEEXPEDICION", "FECHAEXPEDICION":
			d.FechaExpedicion = normalizeDMY(val)
		case "ESTADODEDOCUMENTO":
			parseState(val, d)
		}
	}
	return d
}

func splitColon(line string) (string, string, bool) {
	idx := strings.Index(line, ":")
	if idx < 0 {
		return line, "", false
	}
	return strings.TrimSpace(line[:idx]), line[idx+1:], true
}

func normalizeLabel(s string) string {
	s = strings.ToUpper(s)
	repl := strings.NewReplacer("Á", "A", "É", "E", "Í", "I", "Ó", "O", "Ú", "U", " ", "", ".", "")
	return repl.Replace(s)
}

func cleanValue(s string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
}

func normalizeDMY(s string) string {
	s = strings.TrimSpace(s)
	m := digitDateRe.FindStringSubmatch(s)
	if m == nil {
		return s
	}
	day, _ := strconv.Atoi(m[1])
	month, _ := strconv.Atoi(m[2])
	year, _ := strconv.Atoi(m[3])
	if day < 1 || day > 31 || month < 1 || month > 12 || year < 1900 || year > 2100 {
		return s
	}
	t := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
	if t.Day() != day || int(t.Month()) != month || t.Year() != year {
		return s
	}
	return fmt.Sprintf("%04d-%02d-%02d", year, month, day)
}

func parseState(val string, d *Data) {
	if m := docInTextRe.FindStringSubmatch(val); m != nil {
		d.Documento = strings.ReplaceAll(m[1], "O", "0")
	}
	low := strings.ToLower(val)
	neg := strings.Contains(low, "no se encuentra vigente") || strings.Contains(low, "no vigente") ||
		strings.Contains(low, "caducad") || strings.Contains(low, "vencid") || strings.Contains(low, "anulado")
	if strings.Contains(low, "vigente") && !neg {
		v := true
		d.Vigente = &v
		d.EstadoDocumento = "VIGENTE"
		return
	}
	if neg {
		v := false
		d.Vigente = &v
		d.EstadoDocumento = "NO VIGENTE"
	}
}
