package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"ocr-cli/internal/ai"
)

func runIA(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "doctor" {
		fmt.Fprintln(stderr, "uso: ocr-cli ia doctor [-url http://127.0.0.1:11434] [-modelo glm-ocr:latest]")
		return 2
	}
	fs := flag.NewFlagSet("ocr-cli ia doctor", flag.ContinueOnError)
	fs.SetOutput(stderr)
	url := fs.String("url", "", "URL de Ollama")
	model := fs.String("modelo", "", "modelo de Ollama")
	timeout := fs.Int("timeout", 5, "segundos máximos para la comprobación")
	valueFlags := map[string]bool{"url": true, "modelo": true, "timeout": true}
	flagArgs, pos := splitArgs(args[1:], valueFlags)
	if err := fs.Parse(flagArgs); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if len(pos) != 0 {
		fmt.Fprintln(stderr, "error: ia doctor no acepta argumentos posicionales")
		return 2
	}
	opts := ai.DefaultOptions()
	if *url != "" {
		opts.URL = *url
	}
	if *model != "" {
		opts.Model = *model
	}
	if *timeout > 0 {
		opts.Timeout = time.Duration(*timeout) * time.Second
	}
	status := ai.NewClient(opts).Status(context.Background())
	b, err := json.MarshalIndent(status, "", "  ")
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, string(b))
	if !status.Disponible {
		return 1
	}
	return 0
}
