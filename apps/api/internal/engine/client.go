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

// errUnprocessable is the engine refusing a request's values (HTTP 422).
var errUnprocessable = errors.New("engine refused the request")

// ErrThemeInvalid is returned when a sample is asked for in a theme the engine lacks.
var ErrThemeInvalid = errors.New("unknown theme")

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

// ValidateResult is the engine's answer for /internal/validate.
type ValidateResult struct {
	Valid         bool            `json:"valid"`
	Diagnostics   json.RawMessage `json:"diagnostics"`
	EngineVersion string          `json:"engine_version"`
	// Content is the validated text in the canonical layout: what is stored when it is
	// saved (the text unchanged when it is not valid YAML).
	Content string `json:"content"`
}

// Formatted is the canonical text of what was validated; content itself from an engine
// that does not return it.
func (v ValidateResult) Formatted(content string) string {
	if v.Content == "" {
		return content
	}
	return v.Content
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

// Format returns content in the canonical layout every saved CV text is stored in (the
// text unchanged when it is not valid YAML).
func (c *Client) Format(ctx context.Context, content string) (string, error) {
	var out struct{ Content string }
	err := c.post(ctx, "/internal/format", content, &out)
	return out.Content, err
}

// Sample returns starter CV YAML for a new CV in the given locale and rendercv theme
// ("" is the engine's default). ErrThemeInvalid for a theme the engine does not have.
func (c *Client) Sample(ctx context.Context, name, locale, theme string) (string, error) {
	var out struct{ Content string }
	in := map[string]string{"name": name, "locale": locale}
	if theme != "" {
		in["theme"] = theme
	}
	err := c.post(ctx, "/internal/sample", in, &out)
	if errors.Is(err, errUnprocessable) {
		return "", ErrThemeInvalid
	}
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
	case http.StatusUnprocessableEntity:
		return errUnprocessable
	default:
		return fmt.Errorf("engine %s: status %d", path, resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("engine %s: decode: %w", path, err)
	}
	return nil
}
