package httpserver

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/edarbieto/cvops/apps/api/internal/auth"
	"github.com/edarbieto/cvops/apps/api/internal/config"
)

type exportResp struct {
	TaskID   string `json:"task_id"`
	Artifact *struct {
		ID          string `json:"id"`
		Filename    string `json:"filename"`
		DownloadURL string `json:"download_url"`
	} `json:"artifact"`
}

type taskResp struct {
	Status      string         `json:"status"`
	Kind        string         `json:"kind"`
	Error       string         `json:"error"`
	Result      map[string]any `json:"result"`
	DownloadURL string         `json:"download_url"`
}

// finishExport does what engine-worker does for an export task: writes the file, records
// the artifact, marks the task done and notifies tasks_done. Returns the artifact id.
func (hs *harness) finishExport(taskID, body string) string {
	hs.t.Helper()
	ctx := context.Background()
	id := uuid.New()
	rel := "ab/" + id.String() + ".pdf"
	if err := os.MkdirAll(filepath.Join(hs.artifactsDir, "ab"), 0o755); err != nil {
		hs.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hs.artifactsDir, rel), []byte(body), 0o644); err != nil {
		hs.t.Fatal(err)
	}
	_, err := hs.pool.Exec(ctx, `
		INSERT INTO artifacts (id, content_sha256, format, engine_version, path, media_type, size_bytes, task_id, expires_at)
		SELECT $1, decode(payload->>'content_sha256', 'hex'), payload->>'format', '9.9', $2, 'application/pdf', $3, id, now() + interval '1 day'
		FROM tasks WHERE id = $4`, id, rel, len(body), taskID)
	if err != nil {
		hs.t.Fatal(err)
	}
	_, err = hs.pool.Exec(ctx, `
		WITH t AS (UPDATE tasks SET status = 'done', result = jsonb_build_object('artifact_id', $1::text)
		           WHERE id = $2 RETURNING id)
		SELECT pg_notify('tasks_done', id::text) FROM t`, id.String(), taskID)
	if err != nil {
		hs.t.Fatal(err)
	}
	return id.String()
}

func (hs *harness) newCV(content string) string {
	cv := decode[cvBody](hs.t, hs.api("POST", "/api/v1/cvs", `{"title":"Backend Dev","primary_locale":"en","content":"`+content+`"}`), http.StatusCreated)
	return cv.ID
}

func exportBody(cvID, version, format string) string {
	return `{"cv_id":"` + cvID + `","version":` + version + `,"locale":"en","format":"` + format + `"}`
}

// readEvent returns the next "event:" name and its data line from an SSE stream.
func readEvent(t *testing.T, r *bufio.Reader) (string, string) {
	t.Helper()
	var name string
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			t.Fatalf("read sse: %v", err)
		}
		line = strings.TrimRight(line, "\n")
		switch {
		case strings.HasPrefix(line, "event: "):
			name = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: ") && name != "":
			return name, strings.TrimPrefix(line, "data: ")
		}
	}
}

func TestExportQueuedThenStreamedAndDownloaded(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cvID := hs.newCV("v1")
	select {
	case <-hs.events.Ready():
	case <-time.After(5 * time.Second):
		t.Fatal("task events listener did not start")
	}

	// Open the SSE stream on a real server so events are flushed as they happen.
	srv := httptest.NewServer(hs.h)
	defer srv.Close()
	req, _ := http.NewRequest("GET", srv.URL+"/api/v1/tasks/events", nil)
	req.AddCookie(hs.cookie["cvops_session"])
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("sse: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	stream := bufio.NewReader(resp.Body)
	if line, _ := stream.ReadString('\n'); line != ": connected\n" {
		t.Fatalf("sse preamble = %q", line)
	}

	queued := decode[exportResp](t, hs.api("POST", "/api/v1/exports", exportBody(cvID, `"draft"`, "pdf")), http.StatusAccepted)
	if queued.TaskID == "" || queued.Artifact != nil {
		t.Fatalf("queued: %+v", queued)
	}
	task := decode[taskResp](t, hs.api("GET", "/api/v1/tasks/"+queued.TaskID, ""), http.StatusOK)
	if task.Status != "queued" || task.Kind != "export" {
		t.Fatalf("task: %+v", task)
	}

	artifactID := hs.finishExport(queued.TaskID, "%PDF-fake")

	name, data := readEvent(t, stream)
	if name != "task.completed" || !strings.Contains(data, `"download_url":"/api/v1/artifacts/`+artifactID+`"`) {
		t.Fatalf("event %s: %s", name, data)
	}

	rec := hs.api("GET", "/api/v1/artifacts/"+artifactID, "")
	if rec.Code != http.StatusOK || rec.Body.String() != "%PDF-fake" {
		t.Fatalf("download: %d %q", rec.Code, rec.Body)
	}
	if cd := rec.Header().Get("Content-Disposition"); cd != `attachment; filename="Backend-Dev-draft-en.pdf"` {
		t.Fatalf("content-disposition = %q", cd)
	}
	if rec.Header().Get("Content-Type") != "application/pdf" {
		t.Fatalf("content-type = %q", rec.Header().Get("Content-Type"))
	}

	// The same content is now served from cache, and recorded as a task of its own.
	cached := decode[exportResp](t, hs.api("POST", "/api/v1/exports", exportBody(cvID, `"draft"`, "pdf")), http.StatusOK)
	if cached.Artifact == nil || cached.Artifact.ID != artifactID || cached.TaskID == queued.TaskID {
		t.Fatalf("cached: %+v", cached)
	}
	if task := decode[taskResp](t, hs.api("GET", "/api/v1/tasks/"+cached.TaskID, ""), http.StatusOK); task.Status != "done" {
		t.Fatalf("cached task: %+v", task)
	}

	// A different format is a different artifact.
	decode[exportResp](t, hs.api("POST", "/api/v1/exports", exportBody(cvID, `"draft"`, "html")), http.StatusAccepted)
}

func TestExportOfVersionAndValidation(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cvID := hs.newCV("v1")
	decode[struct{ Number int }](t, hs.api("POST", "/api/v1/cvs/"+cvID+"/versions", `{"message":"m","if_revision":1}`), http.StatusCreated)

	decode[exportResp](t, hs.api("POST", "/api/v1/exports", exportBody(cvID, "1", "markdown")), http.StatusAccepted)

	cases := []struct {
		body string
		code int
		err  string
	}{
		{exportBody(cvID, "2", "pdf"), http.StatusNotFound, "VERSION_NOT_FOUND"},
		{exportBody(cvID, "0", "pdf"), http.StatusBadRequest, "REQUEST_INVALID"},
		{exportBody(cvID, `"latest"`, "pdf"), http.StatusBadRequest, "REQUEST_INVALID"},
		{exportBody(cvID, "1", "docx"), http.StatusUnprocessableEntity, "FORMAT_INVALID"},
		{exportBody(uuid.NewString(), `"draft"`, "pdf"), http.StatusNotFound, "DRAFT_NOT_FOUND"},
	}
	for _, c := range cases {
		rec := hs.api("POST", "/api/v1/exports", c.body)
		if rec.Code != c.code || !strings.Contains(rec.Body.String(), c.err) {
			t.Errorf("%s → %d %s, want %d %s", c.body, rec.Code, rec.Body, c.code, c.err)
		}
	}

	bad := hs.newCV("bad")
	rec := hs.api("POST", "/api/v1/exports", exportBody(bad, `"draft"`, "pdf"))
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "CV_INVALID") {
		t.Fatalf("invalid cv: %d %s", rec.Code, rec.Body)
	}
}

func TestExportsAreIsolatedBetweenUsers(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cvID := hs.newCV("same")
	queued := decode[exportResp](t, hs.api("POST", "/api/v1/exports", exportBody(cvID, `"draft"`, "pdf")), http.StatusAccepted)
	artifactID := hs.finishExport(queued.TaskID, "%PDF-octo")

	hs.cookie = map[string]*http.Cookie{}
	hs.idp.id = auth.Identity{Subject: "43", Email: "mallory@example.org", EmailVerified: true, Name: "Mallory"}
	hs.login("good")

	for _, path := range []string{"/api/v1/tasks/" + queued.TaskID, "/api/v1/artifacts/" + artifactID} {
		if rec := hs.api("GET", path, ""); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d", path, rec.Code)
		}
	}
	if rec := hs.api("POST", "/api/v1/exports", exportBody(cvID, `"draft"`, "pdf")); rec.Code != http.StatusNotFound {
		t.Errorf("export of another user's CV = %d", rec.Code)
	}

	// Identical content of her own reaches the shared artifact through her own task.
	own := hs.newCV("same")
	cached := decode[exportResp](t, hs.api("POST", "/api/v1/exports", exportBody(own, `"draft"`, "pdf")), http.StatusOK)
	if cached.Artifact == nil || cached.Artifact.ID != artifactID {
		t.Fatalf("cached: %+v", cached)
	}
	rec := hs.api("GET", "/api/v1/artifacts/"+artifactID, "")
	body, _ := io.ReadAll(rec.Body)
	if rec.Code != http.StatusOK || string(body) != "%PDF-octo" {
		t.Fatalf("download own cached artifact: %d %s", rec.Code, body)
	}
}

func TestExpiredOrMissingArtifactIsExportedAgain(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cvID := hs.newCV("v1")
	queued := decode[exportResp](t, hs.api("POST", "/api/v1/exports", exportBody(cvID, `"draft"`, "pdf")), http.StatusAccepted)
	artifactID := hs.finishExport(queued.TaskID, "%PDF")

	if _, err := hs.pool.Exec(context.Background(), "UPDATE artifacts SET expires_at = now() + interval '5 minutes'"); err != nil {
		t.Fatal(err)
	}
	decode[exportResp](t, hs.api("POST", "/api/v1/exports", exportBody(cvID, `"draft"`, "pdf")), http.StatusAccepted)

	if _, err := hs.pool.Exec(context.Background(), "UPDATE artifacts SET expires_at = now() + interval '1 day'"); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(hs.artifactsDir, "ab")); err != nil {
		t.Fatal(err)
	}
	decode[exportResp](t, hs.api("POST", "/api/v1/exports", exportBody(cvID, `"draft"`, "pdf")), http.StatusAccepted)
	if rec := hs.api("GET", "/api/v1/artifacts/"+artifactID, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("download of a missing file = %d", rec.Code)
	}
}

func TestExportQueueCapPerUser(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cvID := hs.newCV("Capped")
	formats := []string{"pdf", "png", "html", "markdown", "typst"}
	for _, f := range formats {
		decode[exportResp](t, hs.api("POST", "/api/v1/exports", exportBody(cvID, `"draft"`, f)), http.StatusAccepted)
	}
	rec := hs.api("POST", "/api/v1/exports", exportBody(hs.newCV("Other"), `"draft"`, "pdf"))
	if rec.Code != http.StatusTooManyRequests || !strings.Contains(rec.Body.String(), "TOO_MANY_TASKS") {
		t.Fatalf("6th active export = %d %s", rec.Code, rec.Body)
	}
}
