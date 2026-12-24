package main

import (
	"errors"
	"flag"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/disintegration/imaging"

	"ocr-cli/internal/photo"
	"ocr-cli/internal/preprocess"
)

const mejorarUsage = `Uso:
  ocr-cli mejorar <imagen>... [opciones]

Detecta la cédula en la foto, recorta solo la tarjeta (corrigiendo la
perspectiva), mejora la iluminación, el contraste y la nitidez, y guarda la
imagen resultante. No ejecuta OCR ni necesita Tesseract.

Opciones:
  -o string          archivo de salida (solo con 1 imagen); por defecto se
                     guarda "<nombre>-cedula.png" junto a la original
  -dir string        directorio de salida para una o varias imágenes
  -gris              convierte el resultado a escala de grises
  -bn                binariza en blanco y negro (para impresión)
  -ancho int         ancho del resultado en píxeles (0 = automático)
  -calidad int       calidad JPEG (1-100, default 90)
  -contraste int     contraste a aplicar (-100 a 100, default 15)
  -sin-iluminacion   no normaliza la iluminación ni las sombras
  -sin-nitidez       no aplica enfoque
  -sin-mejora        solo recorta y endereza, sin mejorar la imagen
  -sin-recorte       no recorta la tarjeta; mejora la foto completa
  -forzar            si no se detecta la tarjeta, mejora la foto completa
  -h, -help          muestra esta ayuda

Formatos de salida: PNG por defecto; JPEG si el archivo termina en .jpg o
.jpeg. Los archivos se escriben con permisos 0600. Las rutas guardadas se
imprimen por stdout (una por línea) y los detalles van por stderr.
`

func runMejorar(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("ocr-cli mejorar", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, mejorarUsage) }

	outPath := fs.String("o", "", "archivo de salida")
	outDir := fs.String("dir", "", "directorio de salida")
	gris := fs.Bool("gris", false, "escala de grises")
	bn := fs.Bool("bn", false, "binarizar en blanco y negro")
	ancho := fs.Int("ancho", 0, "ancho del resultado en píxeles")
	calidad := fs.Int("calidad", 90, "calidad JPEG")
	contraste := fs.Int("contraste", int(photo.DefaultContrast), "contraste (-100 a 100)")
	sinIlum := fs.Bool("sin-iluminacion", false, "no normalizar iluminación")
	sinNitidez := fs.Bool("sin-nitidez", false, "no aplicar enfoque")
	sinMejora := fs.Bool("sin-mejora", false, "solo recortar y enderezar")
	sinRecorte := fs.Bool("sin-recorte", false, "no recortar la tarjeta")
	forzar := fs.Bool("forzar", false, "continuar si no se detecta la tarjeta")

	valueFlags := map[string]bool{
		"o": true, "dir": true, "ancho": true, "calidad": true, "contraste": true,
	}
	flagArgs, pos := splitArgs(args, valueFlags)
	if err := fs.Parse(flagArgs); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if len(pos) == 0 {
		fmt.Fprintln(stderr, "error: se requiere al menos 1 imagen")
		fmt.Fprint(stderr, mejorarUsage)
		return 2
	}
	if *outPath != "" && *outDir != "" {
		fmt.Fprintln(stderr, "error: -o y -dir no se pueden usar juntos")
		return 2
	}
	if *outPath != "" && len(pos) > 1 {
		fmt.Fprintln(stderr, "error: -o solo se puede usar con 1 imagen")
		return 2
	}
	if *ancho < 0 {
		fmt.Fprintln(stderr, "error: -ancho no puede ser negativo")
		return 2
	}
	if *calidad < 1 || *calidad > 100 {
		fmt.Fprintln(stderr, "error: -calidad debe estar entre 1 y 100")
		return 2
	}
	if *contraste < -100 || *contraste > 100 {
		fmt.Fprintln(stderr, "error: -contraste debe estar entre -100 y 100")
		return 2
	}

	opt := photo.DefaultOptions()
	opt.Rectify = !*sinRecorte
	opt.Force = *forzar
	opt.Width = *ancho
	opt.Grayscale = *gris
	opt.Binarize = *bn
	if *sinMejora {
		opt.Normalize = false
		opt.Contrast = 0
		opt.Sharpen = false
	} else {
		opt.Normalize = !*sinIlum
		opt.Contrast = float64(*contraste)
		opt.Sharpen = !*sinNitidez
	}

	if *outDir != "" {
		if err := os.MkdirAll(*outDir, 0o700); err != nil {
			fmt.Fprintf(stderr, "error: no se pudo crear el directorio %q: %v\n", *outDir, err)
			return 1
		}
	}

	failed := false
	used := make(map[string]bool)
	for _, in := range pos {
		out := *outPath
		if out == "" {
			base := strings.TrimSuffix(filepath.Base(in), filepath.Ext(in))
			dir := filepath.Dir(in)
			if *outDir != "" {
				dir = *outDir
			}
			out = uniqueOutputPath(filepath.Join(dir, base+"-cedula.png"), used)
		}
		if err := processPhotoFile(in, out, opt, *calidad, stdout, stderr); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			failed = true
		}
	}
	if failed {
		return 1
	}
	return 0
}

func uniqueOutputPath(path string, used map[string]bool) string {
	clean := filepath.Clean(path)
	if !used[clean] {
		used[clean] = true
		return path
	}
	ext := filepath.Ext(clean)
	base := strings.TrimSuffix(clean, ext)
	for i := 2; ; i++ {
		cand := fmt.Sprintf("%s-%d%s", base, i, ext)
		if !used[cand] {
			used[cand] = true
			return cand
		}
	}
}

func processPhotoFile(in, out string, opt photo.Options, jpegQuality int, stdout, stderr io.Writer) error {
	img, err := preprocess.Open(in)
	if err != nil {
		return err
	}
	res, err := photo.Process(img, opt)
	if errors.Is(err, photo.ErrCardNotFound) {
		return fmt.Errorf("%s: no se detectó la tarjeta (usá -sin-recorte o -forzar para mejorar la foto completa)", in)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", in, err)
	}
	if err := savePhoto(out, res.Image, jpegQuality); err != nil {
		return err
	}
	estado := "foto completa"
	if res.Rectified {
		estado = "tarjeta recortada"
	}
	fmt.Fprintf(stderr, "%s → %s (%dx%d, %s)\n", in, out, res.Width, res.Height, estado)
	fmt.Fprintln(stdout, out)
	return nil
}

func savePhoto(path string, img image.Image, jpegQuality int) error {
	var format imaging.Format
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png":
		format = imaging.PNG
	case ".jpg", ".jpeg":
		format = imaging.JPEG
	default:
		return fmt.Errorf("extensión de salida no soportada %q (usá .png, .jpg o .jpeg)", filepath.Ext(path))
	}

	// Son imágenes personales: se crean con permisos privados.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("no se pudo escribir %q: %w", path, err)
	}
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return fmt.Errorf("no se pudieron ajustar los permisos de %q: %w", path, err)
	}
	var opts []imaging.EncodeOption
	if format == imaging.JPEG {
		opts = append(opts, imaging.JPEGQuality(jpegQuality))
	}
	if err := imaging.Encode(f, img, format, opts...); err != nil {
		f.Close()
		return fmt.Errorf("no se pudo guardar %q: %w", path, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("no se pudo cerrar %q: %w", path, err)
	}
	return nil
}
