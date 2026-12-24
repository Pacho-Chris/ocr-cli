// Package format define los perfiles de los distintos diseños de cédula.
// Cada perfil agrupa únicamente lo específico del formato (etiquetas,
// plantillas y capacidades); el OCR, el layout, la fusión y la salida son
// compartidos.
package format

import (
	"sort"
	"strings"

	"ocr-cli/internal/cedula"
	"ocr-cli/internal/merge"
)

// TemplateField define un campo por su posición fija (normalizada 0..1) en la
// tarjeta ya rectificada.
type TemplateField struct {
	Field string
	Kind  string
	Rect  [4]float64 // x0, y0, x1, y1 normalizados
	Multi bool       // bloque de varias líneas (apellidos, lugar de nacimiento)
	// BlueFirst prueba primero el canal azul (útil en el reverso, donde el
	// texto está sobre el fondo azul del mapa).
	BlueFirst bool
}

// AIRegion define el recorte de los valores de un campo para el OCR local
// opcional. Las coordenadas son normalizadas sobre la tarjeta rectificada.
type AIRegion struct {
	Field string
	Rect  [4]float64
}

// Profile describe un diseño de cédula.
type Profile struct {
	ID    string
	Name  string
	Years string

	AnversoSpecs     []cedula.LabelSpec
	ReversoSpecs     []cedula.LabelSpec
	AnversoTemplates []TemplateField
	ReversoTemplates []TemplateField

	AnversoAIRegions []AIRegion
	ReversoAIRegions []AIRegion

	// AnversoAIFields y ReversoAIFields declaran los campos que el modo IA
	// debe poder recortar de cada lado. Si falta una región, el modo IA se
	// omite en lugar de enviar la tarjeta completa.
	AnversoAIFields []string
	ReversoAIFields []string

	// Capacidades del formato. Permiten que el pipeline omita etapas que no
	// existen en diseños más antiguos.
	HasMRZ     bool
	HasQR      bool
	HasCode128 bool

	// Policy define qué campos aplican y qué fuentes se exigen para la
	// verificación de este formato.
	Policy merge.Policy

	// ParseAnverso y ParseReverso permiten proveer un parser específico para
	// diseños que no encajan en el parser genérico por etiquetas. Si son nil,
	// se usa el parser genérico con AnversoSpecs/ReversoSpecs.
	ParseAnverso func(layout *cedula.Layout) (*cedula.Anverso, map[string]float64, []string)
	ParseReverso func(layout *cedula.Layout, mrz *cedula.MRZData) (*cedula.Reverso, map[string]float64, []string)
}

// Registry mantiene los perfiles disponibles.
type Registry struct {
	byID map[string]Profile
}

// NewRegistry construye un registro con los perfiles indicados.
func NewRegistry(profiles ...Profile) *Registry {
	r := &Registry{byID: make(map[string]Profile, len(profiles))}
	for _, p := range profiles {
		r.byID[strings.ToLower(strings.TrimSpace(p.ID))] = p
	}
	return r
}

// Get busca un perfil por ID (sin distinguir mayúsculas).
func (r *Registry) Get(id string) (Profile, bool) {
	p, ok := r.byID[strings.ToLower(strings.TrimSpace(id))]
	return p, ok
}

// All devuelve los perfiles disponibles ordenados por ID.
func (r *Registry) All() []Profile {
	ids := make([]string, 0, len(r.byID))
	for id := range r.byID {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]Profile, 0, len(ids))
	for _, id := range ids {
		out = append(out, r.byID[id])
	}
	return out
}
