package httpserver

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/edarbieto/cvops/apps/api/internal/config"
	"github.com/edarbieto/cvops/apps/api/internal/cvs"
)

var tinyPDF = []byte("%PDF-1.4\n1 0 obj << /Type /Catalog >> endobj\ntrailer << /Root 1 0 R >>\n%%EOF\n")

// upload posts a multipart AI import of data under the given locale.
func (hs *harness) upload(data []byte, locale string) *httptest.ResponseRecorder {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	if locale != "" {
		_ = mw.WriteField("locale", locale)
	}
	if data != nil {
		fw, _ := mw.CreateFormFile("file", "cv.pdf")
		_, _ = fw.Write(data)
	}
	_ = mw.Close()
	return hs.doBody("POST", "/api/v1/cvs/import/ai", body.String(), map[string]string{
		"Origin": publicURL, "Content-Type": mw.FormDataContentType(),
	})
}

func TestAIImportQueuesTheFile(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	if rec := hs.upload(tinyPDF, "es"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", rec.Code)
	}
	hs.login("good")

	created := decode[struct {
		TaskID string `json:"task_id"`
	}](t, hs.upload(tinyPDF, "es"), http.StatusAccepted)
	var kind string
	var payload []byte
	if err := hs.pool.QueryRow(context.Background(),
		`SELECT kind, payload FROM tasks WHERE id = $1`, created.TaskID).Scan(&kind, &payload); err != nil {
		t.Fatal(err)
	}
	var p map[string]string
	_ = json.Unmarshal(payload, &p)
	if file, _ := base64.StdEncoding.DecodeString(p["file"]); kind != "import" ||
		!bytes.Equal(file, tinyPDF) || p["media_type"] != "application/pdf" || p["locale"] != "es" {
		t.Fatalf("task: %s %v", kind, p)
	}

	// One import at a time.
	if rec := hs.upload(tinyPDF, "es"); rec.Code != http.StatusTooManyRequests || !strings.Contains(rec.Body.String(), "IMPORT_IN_PROGRESS") {
		t.Fatalf("second import: %d %s", rec.Code, rec.Body)
	}
	// The result reaches the user through the task, YAML included.
	if _, err := hs.pool.Exec(context.Background(),
		`UPDATE tasks SET status = 'done', result = '{"tokens": 10, "yaml": "cv: {}", "valid": true}' WHERE id = $1`,
		created.TaskID); err != nil {
		t.Fatal(err)
	}
	task := decode[struct {
		Status string         `json:"status"`
		Result map[string]any `json:"result"`
	}](t, hs.api("GET", "/api/v1/tasks/"+created.TaskID, ""), http.StatusOK)
	if task.Status != "done" || task.Result["yaml"] != "cv: {}" {
		t.Fatalf("task: %+v", task)
	}
	decode[map[string]any](t, hs.upload([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"), "en"), http.StatusAccepted)
}

func TestAIImportRejects(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	for name, c := range map[string]struct {
		data   []byte
		locale string
		status int
		code   string
	}{
		"text file":    {[]byte("cv:\n  name: Jane\n"), "en", http.StatusUnsupportedMediaType, "FILE_UNSUPPORTED"},
		"empty file":   {[]byte{}, "en", http.StatusUnsupportedMediaType, "FILE_UNSUPPORTED"},
		"no file":      {nil, "en", http.StatusBadRequest, "REQUEST_INVALID"},
		"bad locale":   {tinyPDF, "xx", http.StatusUnprocessableEntity, "LOCALE"},
		"too large":    {append(append([]byte{}, tinyPDF...), make([]byte, cvs.MaxImportFileBytes)...), "en", http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE"},
		"slightly big": {append(append([]byte{}, tinyPDF...), make([]byte, cvs.MaxImportFileBytes-len(tinyPDF)+1)...), "en", http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE"},
	} {
		rec := hs.upload(c.data, c.locale)
		if rec.Code != c.status || !strings.Contains(rec.Body.String(), c.code) {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}

	// Over the monthly AI quota (1000 tokens in the harness).
	if _, err := hs.pool.Exec(context.Background(), `
		INSERT INTO tasks (id, user_id, kind, payload, status, result)
		SELECT gen_random_uuid(), id, 'import', '{}', 'done', '{"tokens": 1000}' FROM users`); err != nil {
		t.Fatal(err)
	}
	if rec := hs.upload(tinyPDF, "en"); rec.Code != http.StatusTooManyRequests || !strings.Contains(rec.Body.String(), "AI_QUOTA_EXCEEDED") {
		t.Fatalf("over quota: %d %s", rec.Code, rec.Body)
	}
}

func TestAIImportDisabled(t *testing.T) {
	prev := newTranslation
	newTranslation = func() cvs.Translation { return cvs.Translation{} }
	t.Cleanup(func() { newTranslation = prev })
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	if rec := hs.upload(tinyPDF, "en"); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "AI_DISABLED") {
		t.Fatalf("disabled: %d %s", rec.Code, rec.Body)
	}
	info := decode[struct {
		AI struct {
			Enabled bool `json:"enabled"`
		} `json:"ai"`
	}](t, hs.api("GET", "/api/v1/instance", ""), http.StatusOK)
	if info.AI.Enabled {
		t.Fatal("instance says AI is on")
	}
}
