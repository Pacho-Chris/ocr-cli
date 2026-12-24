// Package quality mide si las fotos de la cédula tienen calidad suficiente
// (resolución, nitidez e iluminación) antes de confiar en la extracción y
// devuelve un diagnóstico estructurado con sugerencias para mejorar la foto.
package quality

import (
	"fmt"
	"image"
	"math"

	"github.com/disintegration/imaging"

	"ocr-cli/internal/preprocess"
)

// Límites de calidad. Se pueden ajustar según las pruebas con fotos reales.
const (
	MinWidth      = 1100
	MinHeight     = 650
	RecommendedW  = 2000
	MinSharpness  = 100.0
	MinBrightness = 40.0
	MaxBrightness = 238.0
)

// Estados del informe de calidad.
const (
	EstadoOK        = "ok"
	EstadoAviso     = "aviso"
	EstadoRechazada = "rechazada"
)

// Severidades de los problemas detectados.
const (
	SeveridadError   = "error"
	SeveridadWarning = "warning"
)

// Códigos estables de problemas de imagen.
const (
	CodigoResolucionInsuficiente = "RESOLUCION_INSUFICIENTE"
	CodigoResolucionBaja         = "RESOLUCION_BAJA"
	CodigoTarjetaNoDetectada     = "TARJETA_NO_DETECTADA"
	CodigoImagenOscura           = "IMAGEN_OSCURA"
	CodigoImagenSobreexpuesta    = "IMAGEN_SOBREEXPUESTA"
	CodigoImagenBorrosa          = "IMAGEN_BORROSA"
	CodigoImagenInvalida         = "IMAGEN_INVALIDA"
)

// Metrics resume la calidad de una imagen de cédula.
type Metrics struct {
	Ancho   int      `json:"ancho"`
	Alto    int      `json:"alto"`
	Nitidez float64  `json:"nitidez"`
	Brillo  float64  `json:"brillo"`
	Apto    bool     `json:"apto"`
	Avisos  []string `json:"avisos,omitempty"`
}

// Issue describe un problema concreto de la imagen y cómo mejorarlo.
type Issue struct {
	Codigo      string   `json:"codigo"`
	Severidad   string   `json:"severidad"`
	Mensaje     string   `json:"mensaje"`
	Sugerencias []string `json:"sugerencias"`
}

// Report es el diagnóstico de calidad de una imagen, separado del contrato
// JSON de la cédula.
type Report struct {
	Apto      bool    `json:"apto"`
	Estado    string  `json:"estado"`
	Metricas  Metrics `json:"metricas"`
	Problemas []Issue `json:"problemas"`
}

// Evaluate mide calidad y devuelve solo las métricas (compatibilidad con el
// modo detallado del CLI). card es la imagen ya rectificada (o la original si
// no se detectó tarjeta); origW/origH son las dimensiones de la foto original.
func Evaluate(card image.Image, origW, origH int, rectified bool) Metrics {
	return EvaluateReport(card, origW, origH, rectified).Metricas
}

// EvaluateReport mide calidad y devuelve métricas más problemas y sugerencias.
func EvaluateReport(card image.Image, origW, origH int, rectified bool) Report {
	m := Metrics{Ancho: origW, Alto: origH, Apto: true}
	issues := make([]Issue, 0)

	add := func(codigo, severidad, mensaje string, sugerencias ...string) {
		if sugerencias == nil {
			sugerencias = []string{}
		}
		issues = append(issues, Issue{
			Codigo: codigo, Severidad: severidad, Mensaje: mensaje, Sugerencias: sugerencias,
		})
	}

	if origW < MinWidth || origH < MinHeight {
		add(CodigoResolucionInsuficiente, SeveridadError,
			fmt.Sprintf("resolución insuficiente (%dx%d); se requiere al menos %dx%d y se recomienda %d px de ancho", origW, origH, MinWidth, MinHeight, RecommendedW),
			"Acercate más a la cédula o usá la cámara en su resolución máxima.",
			fmt.Sprintf("Se requieren al menos %dx%d px; para mejores resultados usá %d px de ancho.", MinWidth, MinHeight, RecommendedW),
			"Si es una captura o archivo reenviado, buscá la versión original de mayor tamaño.",
		)
	} else if origW < RecommendedW {
		add(CodigoResolucionBaja, SeveridadWarning,
			fmt.Sprintf("resolución aceptable pero baja (%dx%d); se recomienda al menos %d px de ancho", origW, origH, RecommendedW),
			fmt.Sprintf("Para mejores resultados usá una imagen de al menos %d px de ancho.", RecommendedW),
		)
	}
	if !rectified {
		add(CodigoTarjetaNoDetectada, SeveridadWarning,
			"no se detectó la tarjeta en la imagen; se procesó completa",
			"Apoyá la cédula sobre una superficie plana y con contraste (fondo liso).",
			"Evitá dedos, sombras o reflejos sobre los bordes de la tarjeta.",
			"Que la cédula ocupe la mayor parte del cuadro, sin cortar sus bordes.",
		)
	}
	if card == nil {
		add(CodigoImagenInvalida, SeveridadError, "no se pudo leer la imagen",
			"Verificá que el archivo sea una foto o captura válida en JPG, PNG u otro formato soportado.",
		)
		m.Apto = false
		return finishReport(m, issues)
	}

	b := card.Bounds()
	if b.Dx() == 0 || b.Dy() == 0 {
		add(CodigoImagenInvalida, SeveridadError, "imagen vacía",
			"Volvé a tomar o elegir la foto de la cédula.",
		)
		m.Apto = false
		return finishReport(m, issues)
	}

	// Normalizamos el ancho a 1000 px para que la nitidez sea comparable entre
	// fotos de distinta resolución.
	gray := imaging.Grayscale(card)
	if gray.Bounds().Dx() != 1000 {
		gray = imaging.Resize(gray, 1000, 0, imaging.Lanczos)
	}
	g := preprocess.ToGray(gray)
	w, h := g.Bounds().Dx(), g.Bounds().Dy()

	// Brillo medio.
	sum := 0.0
	for _, v := range g.Pix {
		sum += float64(v)
	}
	m.Brillo = math.Round(sum/float64(len(g.Pix))*10) / 10
	if m.Brillo < MinBrightness {
		add(CodigoImagenOscura, SeveridadError,
			fmt.Sprintf("imagen demasiado oscura (brillo medio %.1f, mínimo %.0f)", m.Brillo, MinBrightness),
			"Buscá una fuente de luz frontal y evitá sombras sobre la cédula.",
			"Acercate a una ventana o encendé más luz ambiental.",
		)
	} else if m.Brillo > MaxBrightness {
		add(CodigoImagenSobreexpuesta, SeveridadError,
			fmt.Sprintf("imagen sobreexpuesta (brillo medio %.1f, máximo %.0f)", m.Brillo, MaxBrightness),
			"Evitá el flash directo y los reflejos fuertes sobre el plástico.",
			"Sacá la foto desde otro ángulo para que la luz no rebote en la cédula.",
		)
	}

	// Nitidez: varianza del laplaciano.
	if w > 2 && h > 2 {
		var s, sq float64
		n := 0
		for y := 1; y < h-1; y++ {
			for x := 1; x < w-1; x++ {
				c := float64(g.Pix[y*w+x])
				lap := 4*c - float64(g.Pix[(y-1)*w+x]) - float64(g.Pix[(y+1)*w+x]) -
					float64(g.Pix[y*w+x-1]) - float64(g.Pix[y*w+x+1])
				s += lap
				sq += lap * lap
				n++
			}
		}
		mean := s / float64(n)
		variance := sq/float64(n) - mean*mean
		if variance < 0 {
			variance = 0
		}
		m.Nitidez = math.Round(variance*100) / 100
	}
	if m.Nitidez < MinSharpness {
		add(CodigoImagenBorrosa, SeveridadError,
			fmt.Sprintf("imagen borrosa o desenfocada (nitidez %.1f, mínimo %.0f)", m.Nitidez, MinSharpness),
			"Apoyá la cédula o los codos antes de disparar y mantené el teléfono firme.",
			"Tocá la pantalla para enfocar la cédula y esperá a que la cámara enfoque.",
			"Asegurate de que haya buena luz y limpiá la lente de la cámara.",
		)
	}

	m.Apto = true
	for _, is := range issues {
		if is.Severidad == SeveridadError {
			m.Apto = false
			break
		}
	}
	return finishReport(m, issues)
}

// AcceptReadableText convierte únicamente el rechazo por nitidez en aviso.
func (r *Report) AcceptReadableText() {
	m := r.Metricas
	m.Apto = true
	for i := range r.Problemas {
		is := &r.Problemas[i]
		if is.Codigo == CodigoImagenBorrosa {
			is.Severidad = SeveridadWarning
			is.Mensaje = fmt.Sprintf("nitidez baja (%.1f); se detectó texto legible por OCR", m.Nitidez)
		}
		if is.Severidad == SeveridadError {
			m.Apto = false
		}
	}
	*r = finishReport(m, r.Problemas)
}

func finishReport(m Metrics, issues []Issue) Report {
	if issues == nil {
		issues = []Issue{}
	}
	m.Avisos = make([]string, 0, len(issues))
	for _, is := range issues {
		m.Avisos = append(m.Avisos, is.Mensaje)
	}
	if len(m.Avisos) == 0 {
		m.Avisos = nil
	}
	estado := EstadoOK
	if !m.Apto {
		estado = EstadoRechazada
	} else if len(issues) > 0 {
		estado = EstadoAviso
	}
	return Report{Apto: m.Apto, Estado: estado, Metricas: m, Problemas: issues}
}
