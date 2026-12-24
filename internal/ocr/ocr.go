// Package ocr encapsula el motor Tesseract mediante gosseract, reutilizando
// clientes inicializados para evitar recargar los modelos en cada consulta.
package ocr

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/otiai10/gosseract/v2"
)

// PSM válidos de Tesseract (0-13).
const (
	PSMAuto          = int(gosseract.PSM_AUTO)            // 3
	PSMSingleBlock   = int(gosseract.PSM_SINGLE_BLOCK)    // 6
	PSMSingleLine    = int(gosseract.PSM_SINGLE_LINE)     // 7
	PSMSparseText    = int(gosseract.PSM_SPARSE_TEXT)     // 11
	PSMSparseTextOSD = int(gosseract.PSM_SPARSE_TEXT_OSD) // 12
	PSMRawLine       = int(gosseract.PSM_RAW_LINE)        // 13
	maxPSM           = 13
)

// Options configura una ejecución del OCR.
type Options struct {
	// Lang son idiomas separados por "+", por ejemplo "spa+eng".
	Lang string
	// PSM es el Page Segmentation Mode de Tesseract (0-13).
	PSM int
	// Whitelist restringe los caracteres permitidos ("" = sin restricción).
	Whitelist string
}

// Word es una palabra reconocida con su caja y confianza (0-100).
type Word struct {
	Text       string
	Box        image.Rectangle
	Confidence float64
	Block      int
	Par        int
	Line       int
	WordNum    int
}

// ValidatePSM verifica que el modo esté en el rango soportado.
func ValidatePSM(psm int) error {
	if psm < 0 || psm > maxPSM {
		return fmt.Errorf("psm inválido %d: debe estar entre 0 y %d", psm, maxPSM)
	}
	return nil
}

func encodePNG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	// El PNG se consume en memoria inmediatamente; evitar comprimir cada recorte.
	enc := png.Encoder{CompressionLevel: png.NoCompression}
	if err := enc.Encode(&buf, img); err != nil {
		return nil, fmt.Errorf("no se pudo codificar la imagen: %w", err)
	}
	return buf.Bytes(), nil
}

func splitLangs(lang string) []string {
	parts := strings.Split(lang, "+")
	langs := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			langs = append(langs, p)
		}
	}
	return langs
}

func normalizeOptions(opt Options) Options {
	if opt.Lang == "" {
		opt.Lang = "eng"
	}
	return opt
}

var langCache struct {
	once  sync.Once
	langs map[string]bool
}

func parseLanguageList(output string) map[string]bool {
	langs := map[string]bool{}
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.ContainsAny(line, " :") {
			continue
		}
		langs[strings.ToLower(line)] = true
	}
	return langs
}

// HasLanguage informa si Tesseract tiene instalado el modelo de idioma
// indicado (por ejemplo "ocrb"). Se consulta una sola vez por proceso.
func HasLanguage(name string) bool {
	langCache.once.Do(func() {
		out, err := exec.Command("tesseract", "--list-langs").CombinedOutput()
		if err != nil {
			langCache.langs = map[string]bool{}
			return
		}
		langCache.langs = parseLanguageList(string(out))
	})
	return langCache.langs[strings.ToLower(strings.TrimSpace(name))]
}

// Engine reutiliza clientes de Tesseract por combinación de idioma/PSM/whitelist.
type Engine struct {
	mu      sync.Mutex
	clients map[string]*gosseract.Client
}

// NewEngine crea un motor de OCR con caché de clientes.
func NewEngine() *Engine {
	return &Engine{clients: make(map[string]*gosseract.Client)}
}

// Close cierra todos los clientes del motor.
func (e *Engine) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	for k, c := range e.clients {
		_ = c.Close()
		delete(e.clients, k)
	}
}

func (e *Engine) client(opt Options) (*gosseract.Client, error) {
	key := opt.Lang + "|" + strconv.Itoa(opt.PSM) + "|" + opt.Whitelist
	if c, ok := e.clients[key]; ok {
		return c, nil
	}
	client := gosseract.NewClient()
	// Silencia mensajes informativos de Tesseract por stderr.
	_ = client.DisableOutput()
	if err := client.SetLanguage(splitLangs(opt.Lang)...); err != nil {
		client.Close()
		return nil, fmt.Errorf("no se pudo configurar el idioma %q (¿instalaste tesseract-data-*?): %w", opt.Lang, err)
	}
	// gosseract v2.4.1 llama a TessBaseAPI::SetPageSegMode antes de Init() y la
	// inicialización lo pierde; lo pasamos como variable para que se aplique
	// después de Init().
	if err := client.SetVariable(gosseract.SettableVariable("tessedit_pageseg_mode"), strconv.Itoa(opt.PSM)); err != nil {
		client.Close()
		return nil, fmt.Errorf("no se pudo configurar el psm %d: %w", opt.PSM, err)
	}
	if opt.Whitelist != "" {
		if err := client.SetWhitelist(opt.Whitelist); err != nil {
			client.Close()
			return nil, fmt.Errorf("no se pudo configurar la whitelist: %w", err)
		}
	}
	e.clients[key] = client
	return client, nil
}

// Recognize extrae el texto plano de la imagen usando Tesseract.
func (e *Engine) Recognize(img image.Image, opt Options) (string, error) {
	opt = normalizeOptions(opt)
	if err := ValidatePSM(opt.PSM); err != nil {
		return "", err
	}
	data, err := encodePNG(img)
	if err != nil {
		return "", err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	client, err := e.client(opt)
	if err != nil {
		return "", err
	}
	if err := client.SetImageFromBytes(data); err != nil {
		return "", fmt.Errorf("tesseract no pudo leer la imagen: %w", err)
	}
	text, err := client.Text()
	if err != nil {
		return "", fmt.Errorf("falló el OCR: %w", err)
	}
	return strings.TrimSpace(text), nil
}

// RecognizeWords extrae las palabras reconocidas con su caja y confianza.
func (e *Engine) RecognizeWords(img image.Image, opt Options) ([]Word, error) {
	opt = normalizeOptions(opt)
	if err := ValidatePSM(opt.PSM); err != nil {
		return nil, err
	}
	data, err := encodePNG(img)
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	client, err := e.client(opt)
	if err != nil {
		return nil, err
	}
	if err := client.SetImageFromBytes(data); err != nil {
		return nil, fmt.Errorf("tesseract no pudo leer la imagen: %w", err)
	}
	// GetBoundingBoxes dispara el reconocimiento internamente (api->Recognize).
	boxes, err := client.GetBoundingBoxes(gosseract.RIL_WORD)
	if err != nil {
		return nil, fmt.Errorf("no se pudieron obtener las cajas de texto: %w", err)
	}
	words := make([]Word, 0, len(boxes))
	for _, b := range boxes {
		text := strings.TrimSpace(b.Word)
		if text == "" {
			continue
		}
		words = append(words, Word{
			Text:       text,
			Box:        b.Box,
			Confidence: b.Confidence,
			Block:      b.BlockNum,
			Par:        b.ParNum,
			Line:       b.LineNum,
			WordNum:    b.WordNum,
		})
	}
	return words, nil
}

// Varios motores independientes permiten leer lados y variantes en paralelo.
// El límite es por proceso, también cuando llegan solicitudes al servidor.
func enginePoolSize() int {
	n := runtime.GOMAXPROCS(0) / 4
	if n < 2 {
		return 2
	}
	if n > 4 {
		return 4
	}
	return n
}

var engineSlots = func() chan *Engine {
	n := enginePoolSize()
	slots := make(chan *Engine, n)
	for i := 0; i < n; i++ {
		slots <- NewEngine()
	}
	return slots
}()

// Recognize usa el motor por defecto.
func Recognize(img image.Image, opt Options) (string, error) {
	e := <-engineSlots
	defer func() { engineSlots <- e }()
	return e.Recognize(img, opt)
}

// RecognizeWords usa el motor por defecto.
func RecognizeWords(img image.Image, opt Options) ([]Word, error) {
	e := <-engineSlots
	defer func() { engineSlots <- e }()
	return e.RecognizeWords(img, opt)
}
