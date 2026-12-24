package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"ocr-cli/internal/web"
)

func runServe(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("ocr-cli serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprint(stderr, `Uso:
  ocr-cli serve [opciones]

Levanta una interfaz web local para subir el anverso y el reverso de una
cédula y ver el resultado. Por defecto escucha solo en 127.0.0.1.

Opciones:
  -addr string   dirección de escucha (default "127.0.0.1:8080")
  -lang string   idiomas para Tesseract (default "spa+eng")
  -debug         información de depuración por stderr
  -h, -help      muestra esta ayuda
`)
	}
	addr := fs.String("addr", "127.0.0.1:8080", "dirección de escucha")
	lang := fs.String("lang", "spa+eng", "idiomas para Tesseract")
	debug := fs.Bool("debug", false, "información de depuración")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintln(stderr, "error: argumentos inválidos")
		fs.Usage()
		return 2
	}
	if !checkTesseract(stderr) {
		return 1
	}

	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		fmt.Fprintf(stderr, "error: no se pudo escuchar en %q: %v\n", *addr, err)
		return 1
	}

	handler := web.New(web.Config{
		Lang:   *lang,
		Debug:  *debug,
		Debugf: debugLogger(*debug, stderr),
	})
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	fmt.Fprintf(stderr, "servidor web escuchando en http://%s\n", ln.Addr().String())
	if tcpAddr, ok := ln.Addr().(*net.TCPAddr); ok && !tcpAddr.IP.IsLoopback() {
		fmt.Fprintln(stderr, "advertencia: el servidor no está limitado a localhost; expone datos personales en la red.")
	}
	fmt.Fprintln(stderr, "presioná Ctrl+C para detenerlo")

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Serve(ln)
	}()

	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			fmt.Fprintf(stderr, "error al cerrar el servidor: %v\n", err)
			return 1
		}
	}
	return 0
}
