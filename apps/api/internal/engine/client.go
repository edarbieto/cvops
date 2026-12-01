// Package engine is the API's client for the internal Python engine (ADR-004).
package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"
)

// MaxContentBytes mirrors the engine's limit on CV YAML size.
const MaxContentBytes = 256 * 1024

// ErrContentTooLarge is returned when the engine refuses the content size.
var ErrContentTooLarge = errors.New("content too large")

// Client calls engine-http over the internal network.
type Client struct {
	baseURL string
	http    *http.Client
}

// New creates a client for the engine at baseURL (e.g. http://engine-http:8000).
func New(baseURL string) *Client {
	return &Client{baseURL: baseURL, http: &http.Client{Timeout: 15 * time.Second}}
}

// RenderResult is the engine's answer for /internal/render/typst. Diagnostics are passed
// through untouched (see docs/contracts/api.md, "Rendering").
type RenderResult struct {
	Typst       *string         `json:"typst"`
	Diagnostics json.RawMessage `json:"diagnostics"`
}

// ValidateResult is the engine's answer for /internal/validate. Structure is set only
// when a primary locale's content was given and the content is valid.
type ValidateResult struct {
	Valid         bool            `json:"valid"`
	Diagnostics   json.RawMessage `json:"diagnostics"`
	EngineVersion string          `json:"engine_version"`
	Structure     *Structure      `json:"structure"`
}

// Structure is the locale structural invariant check (ADR-007).
type Structure struct {
	Valid        bool            `json:"valid"`
	Diagnostics  json.RawMessage `json:"diagnostics"`
	Translations []Translation   `json:"translations"`
}

// Translation is a translatable leaf whose text differs from the primary locale's.
type Translation struct {
	Path       string `json:"path"`
	SourceText string `json:"source_text"`
	SourceHash string `json:"source_hash"` // hex SHA-256 of the normalized source text
	Text       string `json:"text"`
}

// RenderTypst converts CV YAML into Typst source.
func (c *Client) RenderTypst(ctx context.Context, content string) (RenderResult, error) {
	var out RenderResult
	err := c.post(ctx, "/internal/render/typst", content, &out)
	return out, err
}

// Validate checks CV YAML without rendering.
func (c *Client) Validate(ctx context.Context, content string) (ValidateResult, error) {
	var out ValidateResult
	err := c.post(ctx, "/internal/validate", content, &out)
	return out, err
}

// ValidateLocale checks a secondary locale's CV YAML and its structure against the
// primary locale's content.
func (c *Client) ValidateLocale(ctx context.Context, content, primaryContent string) (ValidateResult, error) {
	var out ValidateResult
	err := c.post(ctx, "/internal/validate", map[string]string{"content": content, "primary_content": primaryContent}, &out)
	if err == nil && out.Valid && out.Structure == nil {
		err = errors.New("engine returned no structure check")
	}
	return out, err
}

// Sample returns starter CV YAML for a new CV in the given locale.
func (c *Client) Sample(ctx context.Context, name, locale string) (string, error) {
	var out struct{ Content string }
	err := c.post(ctx, "/internal/sample", map[string]string{"name": name, "locale": locale}, &out)
	return out.Content, err
}

func (c *Client) post(ctx context.Context, path string, in, out any) error {
	if content, ok := in.(string); ok {
		in = map[string]string{"content": content}
	}
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("engine %s: %w", path, err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusRequestEntityTooLarge:
		return ErrContentTooLarge
	default:
		return fmt.Errorf("engine %s: status %d", path, resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("engine %s: decode: %w", path, err)
	}
	return nil
}
