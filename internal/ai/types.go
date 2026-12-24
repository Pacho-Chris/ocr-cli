// Package ai integra de forma opcional un OCR basado en un modelo local
// servido por Ollama. No depende de servicios externos y siempre puede
// quedar desactivado sin afectar el pipeline de Tesseract.
package ai

import (
	"image"
	"os"
	"strings"
	"time"

	"ocr-cli/internal/cedula"
	"ocr-cli/internal/format"
)

const (
	ModeOff     = "off"
	ModeAuto    = "auto"
	ModeNombres = "nombres"
	ModeTodos   = "todos"
	ModeMotor   = "motor"
)

const (
	defaultURL     = "http://127.0.0.1:11434"
	defaultModel   = "glm-ocr:latest"
	defaultTimeout = 120 * time.Second
	recipeVersion  = "campos-v1"
)

// Options configura el OCR local opcional.
type Options struct {
	Mode      string
	URL       string
	Model     string
	Timeout   time.Duration
	KeepAlive string
	Prompt    string
	// Debugf, si está definido, recibe el texto devuelto por el modelo. Solo
	// se asigna en modo debug explícito; no se incluye en la salida JSON.
	Debugf func(format string, args ...any)
}

// DefaultOptions usa variables de entorno para URL y modelo y deja el modo
// desactivado salvo que OCR_AI_MODE esté definido.
func DefaultOptions() Options {
	o := Options{
		Mode:      strings.TrimSpace(os.Getenv("OCR_AI_MODE")),
		URL:       strings.TrimSpace(os.Getenv("OCR_AI_URL")),
		Model:     strings.TrimSpace(os.Getenv("OCR_AI_MODEL")),
		Timeout:   defaultTimeout,
		KeepAlive: "5m",
		Prompt:    "extrae todo el texto de la imagen",
	}
	if o.Mode == "" {
		o.Mode = ModeOff
	}
	if o.URL == "" {
		if host := strings.TrimSpace(os.Getenv("OLLAMA_HOST")); host != "" {
			if !strings.Contains(host, "://") {
				host = "http://" + host
			}
			o.URL = host
		}
	}
	return o.withDefaults()
}

func (o Options) withDefaults() Options {
	if strings.TrimSpace(o.Mode) == "" {
		o.Mode = ModeOff
	}
	if strings.TrimSpace(o.URL) == "" {
		o.URL = defaultURL
	}
	if strings.TrimSpace(o.Model) == "" {
		o.Model = defaultModel
	}
	if o.Timeout <= 0 {
		o.Timeout = defaultTimeout
	}
	if strings.TrimSpace(o.KeepAlive) == "" {
		o.KeepAlive = "5m"
	}
	if strings.TrimSpace(o.Prompt) == "" {
		o.Prompt = "extrae todo el texto de la imagen"
	}
	o.URL = strings.TrimRight(strings.TrimSpace(o.URL), "/")
	o.Model = strings.TrimSpace(o.Model)
	o.Mode = strings.ToLower(strings.TrimSpace(o.Mode))
	return o
}

// NormalizeMode valida y normaliza un modo de IA.
func NormalizeMode(mode string) (string, bool) {
	m := strings.ToLower(strings.TrimSpace(mode))
	switch m {
	case "", ModeOff:
		return ModeOff, true
	case ModeAuto, ModeNombres, ModeTodos, ModeMotor:
		return m, true
	default:
		return "", false
	}
}

// Info resume la ejecución de IA para el diagnóstico JSON.
type Info struct {
	Modo         string   `json:"modo,omitempty"`
	Modelo       string   `json:"modelo,omitempty"`
	Ejecutado    bool     `json:"ejecutado"`
	Omitido      string   `json:"omitido,omitempty"`
	Receta       string   `json:"receta,omitempty"`
	Campos       []string `json:"campos,omitempty"`
	DuracionMS   int64    `json:"duracion_ms,omitempty"`
	PromptTokens int      `json:"prompt_tokens,omitempty"`
	EvalTokens   int      `json:"eval_tokens,omitempty"`
	PromptMS     int64    `json:"prompt_ms,omitempty"`
	EvalMS       int64    `json:"eval_ms,omitempty"`
	Error        string   `json:"error,omitempty"`
}

// Source es una imagen preparada y los recortes de sus campos disponibles.
// ExpectedFields lista los campos que deben estar cubiertos en este lado; si
// se omite, se toman los campos de Regions en su orden.
type Source struct {
	Side           string // "anverso" o "reverso" para el modo motor
	Image          image.Image
	Regions        []format.AIRegion
	ExpectedFields []string
	LowQuality     bool
}

// Request agrupa las fuentes y el estado OCR ya obtenido para decidir si
// conviene ejecutar el modelo local.
type Request struct {
	Options          Options
	Sources          []Source
	Anverso          *cedula.Anverso
	Reverso          *cedula.Reverso
	ConfianzaAnverso map[string]float64
	ConfianzaReverso map[string]float64
}

// Outcome contiene los candidatos de IA y su diagnóstico. Los mapas están
// separados por lado para conservar la misma estructura que usa merge.
type Outcome struct {
	Anverso map[string]string
	Reverso map[string]string
	Info    Info
	Avisos  []string
}
