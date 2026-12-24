package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"strings"
	"time"
)

// Client llama a la API local de Ollama.
type Client struct {
	opts Options
	http *http.Client
}

func NewClient(opts Options) *Client {
	opts = opts.withDefaults()
	return &Client{opts: opts, http: &http.Client{Timeout: opts.Timeout}}
}

func (c *Client) Options() Options { return c.opts }

type RecognizeResult struct {
	Text           string
	TotalDuration  int64
	PromptTokens   int
	EvalTokens     int
	PromptDuration int64
	EvalDuration   int64
}

type ollamaGenerateRequest struct {
	Model     string   `json:"model"`
	Prompt    string   `json:"prompt"`
	Images    []string `json:"images,omitempty"`
	Stream    bool     `json:"stream"`
	KeepAlive string   `json:"keep_alive,omitempty"`
}

type ollamaGenerateResponse struct {
	Response           string `json:"response"`
	Error              string `json:"error"`
	TotalDuration      int64  `json:"total_duration"`
	LoadDuration       int64  `json:"load_duration"`
	PromptEvalCount    int    `json:"prompt_eval_count"`
	PromptEvalDuration int64  `json:"prompt_eval_duration"`
	EvalCount          int    `json:"eval_count"`
	EvalDuration       int64  `json:"eval_duration"`
}

// Recognize envía una imagen compacta en una solicitud independiente. No se
// usa una conversación ni se acumulan imágenes en el contexto del modelo.
func (c *Client) Recognize(ctx context.Context, img image.Image) (RecognizeResult, error) {
	if img == nil {
		return RecognizeResult{}, fmt.Errorf("imagen vacía para OCR local")
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return RecognizeResult{}, fmt.Errorf("no se pudo codificar la imagen para IA: %w", err)
	}
	payload := ollamaGenerateRequest{
		Model:     c.opts.Model,
		Prompt:    c.opts.Prompt,
		Images:    []string{base64.StdEncoding.EncodeToString(buf.Bytes())},
		Stream:    false,
		KeepAlive: c.opts.KeepAlive,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return RecognizeResult{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.opts.URL+"/api/generate", bytes.NewReader(body))
	if err != nil {
		return RecognizeResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return RecognizeResult{}, fmt.Errorf("no se pudo conectar con Ollama local: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return RecognizeResult{}, fmt.Errorf("no se pudo leer la respuesta de Ollama: %w", err)
	}
	var out ollamaGenerateResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return RecognizeResult{}, fmt.Errorf("respuesta de Ollama inválida (%s): %w", resp.Status, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if out.Error != "" {
			return RecognizeResult{}, fmt.Errorf("Ollama: %s", out.Error)
		}
		return RecognizeResult{}, fmt.Errorf("Ollama respondió %s", resp.Status)
	}
	if out.Error != "" {
		return RecognizeResult{}, fmt.Errorf("Ollama: %s", out.Error)
	}
	text := strings.TrimSpace(out.Response)
	if text == "" {
		return RecognizeResult{}, fmt.Errorf("Ollama no devolvió texto")
	}
	return RecognizeResult{
		Text:           text,
		TotalDuration:  out.TotalDuration,
		PromptTokens:   out.PromptEvalCount,
		EvalTokens:     out.EvalCount,
		PromptDuration: out.PromptEvalDuration,
		EvalDuration:   out.EvalDuration,
	}, nil
}

type Status struct {
	Disponible bool   `json:"disponible"`
	Version    string `json:"version,omitempty"`
	Modelo     string `json:"modelo,omitempty"`
	Digest     string `json:"digest,omitempty"`
	Tamano     int64  `json:"tamano,omitempty"`
	Error      string `json:"error,omitempty"`
}

type ollamaTag struct {
	Name   string `json:"name"`
	Model  string `json:"model"`
	Digest string `json:"digest"`
	Size   int64  `json:"size"`
}

type ollamaTagsResponse struct {
	Models []ollamaTag `json:"models"`
}

type ollamaVersionResponse struct {
	Version string `json:"version"`
}

func (c *Client) getJSON(ctx context.Context, path string, dst any) error {
	limit := c.opts.Timeout
	if limit > 5*time.Second {
		limit = 5 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.opts.URL+path, nil)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Ollama respondió %s en %s", resp.Status, path)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(dst)
}

// Status comprueba versión, modelo instalado y digest sin generar texto.
func (c *Client) Status(ctx context.Context) Status {
	st := Status{Modelo: c.opts.Model}
	var ver ollamaVersionResponse
	if err := c.getJSON(ctx, "/api/version", &ver); err != nil {
		st.Error = err.Error()
		return st
	}
	st.Version = ver.Version
	var tags ollamaTagsResponse
	if err := c.getJSON(ctx, "/api/tags", &tags); err != nil {
		st.Error = err.Error()
		return st
	}
	for _, m := range tags.Models {
		if m.Name == c.opts.Model || m.Model == c.opts.Model {
			st.Disponible = true
			st.Digest = m.Digest
			st.Tamano = m.Size
			return st
		}
	}
	st.Error = fmt.Sprintf("modelo %q no instalado en Ollama", c.opts.Model)
	return st
}
