// Package pipeline contiene el procesamiento completo de una cédula a partir
// de las rutas de sus imágenes: control de calidad, detección de lado, OCR,
// MRZ/códigos, verificación web oficial y fusión. Lo comparten el CLI y el
// servidor web.
package pipeline

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"ocr-cli/internal/ai"
	"ocr-cli/internal/cedula"
	"ocr-cli/internal/format"
	"ocr-cli/internal/format/amarilla"
	"ocr-cli/internal/format/azul"
	"ocr-cli/internal/format/guayaquil"
	"ocr-cli/internal/merge"
	"ocr-cli/internal/quality"
	"ocr-cli/internal/scan"
	"ocr-cli/internal/webcheck"
)

// DefaultFormat es el formato usado cuando no se especifica uno.
const DefaultFormat = "azul"

var formatRegistry = format.NewRegistry(azul.Profile, amarilla.Profile, guayaquil.Profile)

// Formats devuelve los perfiles de cédula disponibles.
func Formats() []format.Profile {
	return formatRegistry.All()
}

// ResolveFormat resuelve el ID de un formato. El formato debe indicarse de
// forma explícita; no hay detección automática.
func ResolveFormat(id string) (format.Profile, error) {
	id = strings.ToLower(strings.TrimSpace(id))
	available := make([]string, 0, 4)
	for _, p := range formatRegistry.All() {
		available = append(available, p.ID)
	}
	if id == "" {
		return format.Profile{}, userError(fmt.Sprintf("se requiere indicar el formato de cédula; disponibles: %s", strings.Join(available, ", ")))
	}
	if p, ok := formatRegistry.Get(id); ok {
		return p, nil
	}
	return format.Profile{}, userError(fmt.Sprintf("formato de cédula no disponible %q; disponibles: %s", id, strings.Join(available, ", ")))
}

// Request describe las imágenes y opciones para procesar una cédula.
//
// Las imágenes se pueden indicar de tres formas: Anverso y Reverso explícitos;
// dos rutas en Imagenes (se detecta el lado automáticamente); o un lado
// explícito y una ruta en Imagenes.
type Request struct {
	Anverso  string
	Reverso  string
	Imagenes []string
	Formato  string // vacío = azul
	SinWeb   bool
	SoloOCR  bool
	// Lado permite procesar solo un lado; vacío/ambos conserva ambos.
	Lado   string
	AI     ai.Options
	Forzar bool
	// ConfirmarCalidad permite a la CLI preguntar antes de continuar cuando
	// una foto no supera el control de calidad, sin usar un flag de forzado.
	ConfirmarCalidad func(mensaje string) bool
	Timeout          time.Duration
	Lang             string
	Debug            bool
	DebugDir         string
	Debugf           func(format string, args ...any)
	// Quads manuales opcionales (coordenadas normalizadas 0..1, TL,TR,BR,BL).
	AnversoQuad *scan.Quad
	ReversoQuad *scan.Quad
}

// Error es un fallo de procesamiento con un mensaje pensado para el usuario
// final (puede incluir varias líneas).
type Error struct {
	Message string
}

func (e *Error) Error() string { return e.Message }

func userError(msg string, lines ...string) *Error {
	if len(lines) == 0 {
		return &Error{Message: msg}
	}
	return &Error{Message: msg + "\n  - " + strings.Join(lines, "\n  - ")}
}

type qualityTarget struct {
	nombre, path string
	quad         *scan.Quad
}

func mensajeCalidad(nombre string, rep quality.Report) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "la foto (%s) no tiene calidad suficiente:\n", nombre)
	for _, is := range rep.Problemas {
		fmt.Fprintf(&sb, "  - %s\n", is.Mensaje)
		for _, sug := range is.Sugerencias {
			fmt.Fprintf(&sb, "    · %s\n", sug)
		}
	}
	sb.WriteString("Corregí la foto o confirmá que querés continuar igual.")
	return sb.String()
}

func evaluarCalidad(ctx context.Context, req Request, targets []qualityTarget, opt scan.Options) ([]string, []*scan.Prepared, error) {
	var avisos []string
	var sides []*scan.Prepared
	for _, item := range targets {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		opt.Quad = item.quad
		side, err := scan.Prepare(item.path, opt)
		if err != nil {
			return nil, nil, &Error{Message: err.Error()}
		}
		sides = append(sides, side)
		rep := side.Report()
		if rep.Apto {
			continue
		}
		mensaje := mensajeCalidad(item.nombre, rep)
		if req.Forzar {
			mensajes := make([]string, 0, len(rep.Problemas))
			for _, is := range rep.Problemas {
				mensajes = append(mensajes, is.Mensaje)
			}
			avisos = append(avisos, fmt.Sprintf("calidad baja en %s (forzado): %s", item.nombre, strings.Join(mensajes, "; ")))
			continue
		}
		if req.ConfirmarCalidad != nil {
			if req.ConfirmarCalidad(mensaje) {
				mensajes := make([]string, 0, len(rep.Problemas))
				for _, is := range rep.Problemas {
					mensajes = append(mensajes, is.Mensaje)
				}
				avisos = append(avisos, fmt.Sprintf("calidad baja en %s (confirmado): %s", item.nombre, strings.Join(mensajes, "; ")))
				continue
			}
			return nil, nil, &Error{Message: "proceso cancelado por el usuario"}
		}
		return nil, nil, &Error{Message: mensaje}
	}
	return avisos, sides, nil
}

func verificarWebQR(ctx context.Context, req Request, qr string) (*webcheck.Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if qr == "" {
		return &webcheck.Result{Error: "no se pudo leer el código QR del reverso", Codigo: webcheck.CodigoQRNoLeido}, nil
	}
	valid, ok := webcheck.ValidateURL(qr)
	if !ok {
		return &webcheck.Result{Error: "el QR no contiene una URL oficial válida del Registro Civil", Codigo: webcheck.CodigoURLNoOficial}, nil
	}
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	r := webcheck.Consultar(ctx, valid, timeout)
	return &r, nil
}

// Procesar ejecuta el pipeline completo y devuelve el resultado consolidado.
func Procesar(ctx context.Context, req Request) (merge.Resultado, error) {
	if err := ctx.Err(); err != nil {
		return merge.Resultado{}, err
	}
	profile, err := ResolveFormat(req.Formato)
	if err != nil {
		return merge.Resultado{}, err
	}

	opt := scan.Options{
		SoloOCR:  req.SoloOCR,
		Lang:     req.Lang,
		Debug:    req.Debug || req.DebugDir != "",
		DebugDir: req.DebugDir,
		Format:   profile,
		Debugf:   req.Debugf,
	}

	lado := strings.ToLower(strings.TrimSpace(req.Lado))
	switch lado {
	case "anverso", "reverso":
		return procesarLado(ctx, req, profile, opt, lado)
	case "", "ambos":
	default:
		return merge.Resultado{}, userError(fmt.Sprintf("valor de -lado inválido %q (usá ambos, anverso o reverso)", req.Lado))
	}

	anvPath, revPath := req.Anverso, req.Reverso
	pos := req.Imagenes

	switch {
	case anvPath != "" && revPath != "":
		if len(pos) > 0 {
			return merge.Resultado{}, userError("si se usan -anverso y -reverso no se pasan imágenes posicionales")
		}
	case anvPath == "" && revPath == "":
		if len(pos) != 2 {
			return merge.Resultado{}, userError("se requieren exactamente 2 imágenes (anverso y reverso)")
		}
	case (anvPath == "") != (revPath == ""):
		if len(pos) != 1 {
			return merge.Resultado{}, userError("falta la imagen del otro lado")
		}
	default:
		return merge.Resultado{}, userError("argumentos inválidos")
	}

	// Control de calidad antes de gastar OCR/detección de lado.
	var qualityTargets []qualityTarget
	switch {
	case anvPath != "" && revPath != "":
		qualityTargets = []qualityTarget{
			{"anverso", anvPath, req.AnversoQuad},
			{"reverso", revPath, req.ReversoQuad},
		}
	case anvPath == "" && revPath == "":
		qualityTargets = []qualityTarget{{"imagen 1", pos[0], nil}, {"imagen 2", pos[1], nil}}
	default:
		if anvPath != "" {
			qualityTargets = []qualityTarget{{"anverso", anvPath, req.AnversoQuad}, {"imagen adicional", pos[0], nil}}
		} else {
			qualityTargets = []qualityTarget{{"reverso", revPath, req.ReversoQuad}, {"imagen adicional", pos[0], nil}}
		}
	}
	avisos, sides, err := evaluarCalidad(ctx, req, qualityTargets, opt)
	if err != nil {
		return merge.Resultado{}, err
	}

	// Resolver qué imagen es cada lado (anverso/reverso) si hace falta.
	if anvPath != "" && revPath != "" {
		// ya definidos
	} else if len(pos) == 2 {
		if err := ctx.Err(); err != nil {
			return merge.Resultado{}, err
		}
		l1, err1 := sides[0].DetectSide(opt)
		l2, err2 := sides[1].DetectSide(opt)
		if err1 != nil || err2 != nil || l1 == l2 {
			var lines []string
			if err1 != nil {
				lines = append(lines, fmt.Sprintf("%s: %v", pos[0], err1))
			}
			if err2 != nil {
				lines = append(lines, fmt.Sprintf("%s: %v", pos[1], err2))
			}
			msg := "no se pudo distinguir automáticamente anverso y reverso; usá -anverso y -reverso"
			if len(lines) > 0 {
				msg += "\n  - " + strings.Join(lines, "\n  - ")
			}
			return merge.Resultado{}, &Error{Message: msg}
		}
		if l1 == "anverso" {
			anvPath, revPath = pos[0], pos[1]
		} else {
			anvPath, revPath = pos[1], pos[0]
			sides[0], sides[1] = sides[1], sides[0]
		}
	} else {
		if err := ctx.Err(); err != nil {
			return merge.Resultado{}, err
		}
		p := pos[0]
		lado, err := sides[1].DetectSide(opt)
		if err != nil {
			return merge.Resultado{}, &Error{
				Message: fmt.Sprintf("no se pudo determinar el lado de %s; usá -anverso y -reverso", p),
			}
		}
		if lado == "anverso" && anvPath == "" {
			anvPath = p
			sides[0], sides[1] = sides[1], sides[0]
		} else if lado == "reverso" && revPath == "" {
			revPath = p
		} else {
			return merge.Resultado{}, &Error{
				Message: fmt.Sprintf("%s parece ser %s y ese lado ya está indicado", p, lado),
			}
		}
	}

	if err := ctx.Err(); err != nil {
		return merge.Resultado{}, err
	}
	// En la detección automática recién ahora sabemos a qué imagen aplicar
	// cada ajuste manual.
	if len(pos) > 0 {
		for i, q := range []*scan.Quad{req.AnversoQuad, req.ReversoQuad} {
			if q == nil || (i == 0 && req.Anverso != "") || (i == 1 && req.Reverso != "") {
				continue
			}
			o := opt
			o.Quad = q
			sides[i], err = scan.Prepare([]string{anvPath, revPath}[i], o)
			if err != nil {
				return merge.Resultado{}, &Error{Message: err.Error()}
			}
		}
	}
	var web *webcheck.Result
	var webErr error
	checkWeb := !req.SoloOCR && !req.SinWeb && profile.HasQR
	var done chan struct{}
	var cancel context.CancelFunc
	if checkWeb && !opt.Debug {
		done = make(chan struct{})
		var webCtx context.Context
		webCtx, cancel = context.WithCancel(ctx)
		defer cancel()
		go func() {
			defer close(done)
			web, webErr = verificarWebQR(webCtx, req, sides[1].QR(opt))
		}()
	}
	anvRes, revRes, err := scan.Both(ctx, sides[0], sides[1], opt)
	if done != nil {
		if err != nil {
			cancel()
		}
		<-done
	}
	if err != nil {
		if EsCancelacion(err) {
			return merge.Resultado{}, err
		}
		return merge.Resultado{}, &Error{Message: err.Error()}
	}
	avisos = append(avisos, anvRes.Avisos...)
	avisos = append(avisos, revRes.Avisos...)
	avisos = append(avisos, anvRes.Calidad.Avisos...)
	avisos = append(avisos, revRes.Calidad.Avisos...)

	// Verificación web oficial con el QR del reverso (si el formato tiene QR).
	if checkWeb && done == nil {
		web, webErr = verificarWebQR(ctx, req, revRes.Reverso.QR)
	}
	if webErr != nil {
		return merge.Resultado{}, webErr
	}

	// OCR local opcional: solo recibe recortes preparados y nunca reemplaza
	// por sí solo el resultado si no devuelve campos válidos.
	aiOpts := req.AI
	if req.Debug && aiOpts.Debugf == nil {
		aiOpts.Debugf = req.Debugf
	}
	aiOut := ai.Enhance(ctx, ai.Request{
		Options: aiOpts,
		Sources: []ai.Source{
			{Side: "anverso", Image: anvRes.Base, Regions: profile.AnversoAIRegions, ExpectedFields: profile.AnversoAIFields, LowQuality: !anvRes.Calidad.Apto},
			{Side: "reverso", Image: revRes.Base, Regions: profile.ReversoAIRegions, ExpectedFields: profile.ReversoAIFields, LowQuality: !revRes.Calidad.Apto},
		},
		Anverso:          anvRes.Anverso,
		Reverso:          revRes.Reverso,
		ConfianzaAnverso: anvRes.Confianza,
		ConfianzaReverso: revRes.Confianza,
	})
	avisos = append(avisos, aiOut.Avisos...)

	resultado := merge.Build(merge.Entrada{
		Anverso:   anvRes.Anverso,
		Reverso:   revRes.Reverso,
		Web:       web,
		AIAnverso: aiOut.Anverso,
		AIReverso: aiOut.Reverso,
		IA:        toMergeAIInfo(aiOut.Info),
		Calidad:   map[string]quality.Metrics{"anverso": anvRes.Calidad, "reverso": revRes.Calidad},
		Policy:    profile.Policy,
		Avisos:    avisos,
		Ahora:     time.Now(),
	})
	resultado.ConfianzaOCR = map[string]map[string]float64{
		"anverso": anvRes.Confianza,
		"reverso": revRes.Confianza,
	}
	if err := ctx.Err(); err != nil {
		return merge.Resultado{}, err
	}
	return resultado, nil
}

// procesarLado ejecuta solo un lado de la cédula. Se usa con -lado anverso o
// -lado reverso; no intenta detectar ni completar el otro lado.
func procesarLado(ctx context.Context, req Request, profile format.Profile, opt scan.Options, lado string) (merge.Resultado, error) {
	var path string
	var quad *scan.Quad
	if lado == "anverso" {
		path, quad = req.Anverso, req.AnversoQuad
	} else {
		path, quad = req.Reverso, req.ReversoQuad
	}
	if path == "" && len(req.Imagenes) == 1 && len(req.Anverso) == 0 && len(req.Reverso) == 0 {
		path = req.Imagenes[0]
		quad = nil
	} else if len(req.Imagenes) > 0 {
		return merge.Resultado{}, userError("para -lado anverso/reverso se pasa exactamente 1 imagen")
	}
	if path == "" {
		return merge.Resultado{}, userError(fmt.Sprintf("se requiere exactamente 1 imagen para -lado %s", lado))
	}
	avisos, sides, err := evaluarCalidad(ctx, req, []qualityTarget{{lado, path, quad}}, opt)
	if err != nil {
		return merge.Resultado{}, err
	}

	var anvRes, revRes *scan.SideResult
	if lado == "anverso" {
		o := opt
		o.Quad = quad
		anvRes, err = sides[0].Anverso(o)
		if err != nil {
			return merge.Resultado{}, &Error{Message: fmt.Sprintf("procesando anverso: %v", err)}
		}
	} else {
		o := opt
		o.Quad = quad
		revRes, err = sides[0].Reverso(o)
		if err != nil {
			return merge.Resultado{}, &Error{Message: fmt.Sprintf("procesando reverso: %v", err)}
		}
	}
	if err := ctx.Err(); err != nil {
		return merge.Resultado{}, err
	}

	var anv *cedula.Anverso
	var rev *cedula.Reverso
	var anvConf, revConf map[string]float64
	sources := make([]ai.Source, 0, 1)
	calidad := make(map[string]quality.Metrics)
	if anvRes != nil {
		anv, anvConf = anvRes.Anverso, anvRes.Confianza
		avisos = append(avisos, anvRes.Avisos...)
		avisos = append(avisos, anvRes.Calidad.Avisos...)
		calidad["anverso"] = anvRes.Calidad
		sources = append(sources, ai.Source{Side: "anverso", Image: anvRes.Base, Regions: profile.AnversoAIRegions, ExpectedFields: profile.AnversoAIFields, LowQuality: !anvRes.Calidad.Apto})
	}
	if revRes != nil {
		rev, revConf = revRes.Reverso, revRes.Confianza
		avisos = append(avisos, revRes.Avisos...)
		avisos = append(avisos, revRes.Calidad.Avisos...)
		calidad["reverso"] = revRes.Calidad
		sources = append(sources, ai.Source{Side: "reverso", Image: revRes.Base, Regions: profile.ReversoAIRegions, ExpectedFields: profile.ReversoAIFields, LowQuality: !revRes.Calidad.Apto})
	}

	var web *webcheck.Result
	if rev != nil && !req.SoloOCR && !req.SinWeb && profile.HasQR {
		web, err = verificarWebQR(ctx, req, rev.QR)
		if err != nil {
			return merge.Resultado{}, err
		}
	}

	aiOpts := req.AI
	if req.Debug && aiOpts.Debugf == nil {
		aiOpts.Debugf = req.Debugf
	}
	aiOut := ai.Enhance(ctx, ai.Request{
		Options:          aiOpts,
		Sources:          sources,
		Anverso:          anv,
		Reverso:          rev,
		ConfianzaAnverso: anvConf,
		ConfianzaReverso: revConf,
	})
	avisos = append(avisos, aiOut.Avisos...)

	resultado := merge.Build(merge.Entrada{
		Anverso:   anv,
		Reverso:   rev,
		Web:       web,
		AIAnverso: aiOut.Anverso,
		AIReverso: aiOut.Reverso,
		IA:        toMergeAIInfo(aiOut.Info),
		Calidad:   calidad,
		Policy:    profile.Policy,
		Avisos:    avisos,
		Ahora:     time.Now(),
	})
	conf := map[string]map[string]float64{}
	if anvConf != nil {
		conf["anverso"] = anvConf
	}
	if revConf != nil {
		conf["reverso"] = revConf
	}
	resultado.ConfianzaOCR = conf
	return resultado, nil
}

// EsCancelacion informa si el error corresponde a un contexto cancelado o
// agotado.
func EsCancelacion(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

func toMergeAIInfo(in ai.Info) *merge.AIInfo {
	if in.Modo == "" || in.Modo == ai.ModeOff {
		return nil
	}
	return &merge.AIInfo{
		Modo:         in.Modo,
		Modelo:       in.Modelo,
		Ejecutado:    in.Ejecutado,
		Omitido:      in.Omitido,
		Receta:       in.Receta,
		Campos:       in.Campos,
		DuracionMS:   in.DuracionMS,
		PromptTokens: in.PromptTokens,
		EvalTokens:   in.EvalTokens,
		PromptMS:     in.PromptMS,
		EvalMS:       in.EvalMS,
		Error:        in.Error,
	}
}
