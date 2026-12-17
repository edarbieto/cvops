package httpserver

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/edarbieto/cvops/apps/api/internal/auth"
	"github.com/edarbieto/cvops/apps/api/internal/config"
)

func readZip(t *testing.T, body []byte) map[string]string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatalf("not a zip: %v", err)
	}
	out := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(rc)
		_ = rc.Close()
		out[f.Name] = string(b)
	}
	return out
}

func TestAccountExport(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cvID := hs.cvWithVersions(2)
	hs.api("POST", "/api/v1/cvs/"+cvID+"/versions/2/translations", `{"locale":"de","method":"copy"}`)
	hs.api("POST", "/api/v1/cvs/"+cvID+"/share-links", `{"locale":"en","version":null}`)
	hs.api("POST", "/api/v1/job-descriptions", `{"cv_id":"`+cvID+`","company":"Acme","title":"Backend engineer"}`)

	rec := hs.do("GET", "/api/v1/me/export", nil)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/zip" ||
		!strings.HasPrefix(rec.Header().Get("Content-Disposition"), `attachment; filename="cvops-export-`) {
		t.Fatalf("export: %d %v", rec.Code, rec.Header())
	}
	files := readZip(t, rec.Body.Bytes())
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	dir := "cvs/backend-dev-" + cvID[:8]
	want := []string{"account.json", dir + "/cv.json", dir + "/draft.yaml", dir + "/v1.en.yaml", dir + "/v2.de.yaml", dir + "/v2.en.yaml"}
	if strings.Join(names, " ") != strings.Join(want, " ") {
		t.Fatalf("files:\n got %v\nwant %v", names, want)
	}
	if files[dir+"/v2.de.yaml"] != "v2" || files[dir+"/draft.yaml"] != "v2" {
		t.Fatalf("contents: %q %q", files[dir+"/v2.de.yaml"], files[dir+"/draft.yaml"])
	}

	var account struct {
		User struct {
			Email string `json:"email"`
		} `json:"user"`
		Identities   []map[string]any `json:"identities"`
		Applications []map[string]any `json:"applications"`
	}
	if err := json.Unmarshal([]byte(files["account.json"]), &account); err != nil {
		t.Fatal(err)
	}
	if account.User.Email != "octo@example.org" || len(account.Identities) != 1 || account.Identities[0]["provider"] != "github" ||
		len(account.Applications) != 1 || account.Applications[0]["company"] != "Acme" {
		t.Fatalf("account.json: %s", files["account.json"])
	}
	if _, leaked := account.Applications[0]["user_id"]; leaked {
		t.Fatal("account.json leaks internal ids")
	}

	var cv struct {
		Title    string `json:"title"`
		Versions []struct {
			Number  int `json:"number"`
			Locales []struct {
				Locale string `json:"locale"`
				Origin string `json:"origin"`
			} `json:"locales"`
		} `json:"versions"`
		ShareLinks []map[string]any `json:"share_links"`
	}
	if err := json.Unmarshal([]byte(files[dir+"/cv.json"]), &cv); err != nil {
		t.Fatal(err)
	}
	if cv.Title != "Backend Dev" || len(cv.Versions) != 2 || len(cv.Versions[1].Locales) != 2 ||
		cv.Versions[1].Locales[0].Origin != "base" || cv.Versions[1].Locales[1].Origin != "manual" || len(cv.ShareLinks) != 1 {
		t.Fatalf("cv.json: %s", files[dir+"/cv.json"])
	}

	// Another user's export holds only their own data.
	hs.cookie = map[string]*http.Cookie{}
	hs.idp.id = auth.Identity{Subject: "43", Email: "mallory@example.org", EmailVerified: true, Name: "Mallory"}
	hs.login("good")
	other := readZip(t, hs.do("GET", "/api/v1/me/export", nil).Body.Bytes())
	if len(other) != 1 || !strings.Contains(other["account.json"], "mallory@example.org") || !strings.Contains(other["account.json"], `"applications": []`) {
		t.Fatalf("other user's export: %v", other)
	}
}

func TestDeleteAccount(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cvID := hs.cvWithVersions(1)
	ctx := context.Background()

	// A file only this user exported, and one another user's task also points at.
	mine, shared := uuid.New(), uuid.New()
	for _, id := range []uuid.UUID{mine, shared} {
		if _, err := hs.pool.Exec(ctx, `
			INSERT INTO artifacts (id, content_sha256, format, engine_version, path, media_type, size_bytes, expires_at)
			VALUES ($1, sha256(convert_to($2, 'UTF8')), 'pdf', '9.9', $2, 'application/pdf', 1, now() + interval '1 day')`, id, id.String()); err != nil {
			t.Fatal(err)
		}
	}
	task := func(user any, artifact uuid.UUID) {
		if _, err := hs.pool.Exec(ctx, `
			INSERT INTO tasks (id, user_id, kind, payload, status, result)
			VALUES ($1, $2, 'export', '{}', 'done', jsonb_build_object('artifact_id', $3::text))`, uuid.New(), user, artifact); err != nil {
			t.Fatal(err)
		}
	}
	var userID uuid.UUID
	if err := hs.pool.QueryRow(ctx, "SELECT id FROM users WHERE email = 'octo@example.org'").Scan(&userID); err != nil {
		t.Fatal(err)
	}
	task(userID, mine)
	task(userID, shared)
	task(nil, shared)

	for _, body := range []string{`{}`, `{"confirm":"someone@example.org"}`} {
		if rec := hs.api("DELETE", "/api/v1/me", body); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "CONFIRMATION_INVALID") {
			t.Fatalf("delete with %s: %d %s", body, rec.Code, rec.Body)
		}
	}
	if rec := hs.do("DELETE", "/api/v1/me", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin delete: %d", rec.Code)
	}

	rec := hs.api("DELETE", "/api/v1/me", `{"confirm":" OCTO@example.org "}`)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if c := rec.Result().Cookies(); len(c) != 1 || c[0].Name != "cvops_session" || c[0].MaxAge >= 0 {
		t.Fatalf("session cookie not cleared: %v", c)
	}
	if rec := hs.do("GET", "/api/v1/me", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("me after delete: %d", rec.Code)
	}

	var users, cvs, sessions, tasks int
	if err := hs.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM users), (SELECT count(*) FROM cvs WHERE id = $1),
		(SELECT count(*) FROM sessions), (SELECT count(*) FROM tasks WHERE user_id IS NOT NULL)`, cvID).Scan(&users, &cvs, &sessions, &tasks); err != nil {
		t.Fatal(err)
	}
	if users != 0 || cvs != 0 || sessions != 0 || tasks != 0 {
		t.Fatalf("left behind: users=%d cvs=%d sessions=%d tasks=%d", users, cvs, sessions, tasks)
	}
	var mineExpired, sharedExpired bool
	if err := hs.pool.QueryRow(ctx, `SELECT (SELECT expires_at <= now() FROM artifacts WHERE id = $1),
		(SELECT expires_at <= now() FROM artifacts WHERE id = $2)`, mine, shared).Scan(&mineExpired, &sharedExpired); err != nil {
		t.Fatal(err)
	}
	if !mineExpired || sharedExpired {
		t.Fatalf("artifact expiry: mine=%v shared=%v", mineExpired, sharedExpired)
	}

	// Signing in again starts a new, empty account.
	hs.login("good")
	list := decode[struct {
		Items []any `json:"items"`
	}](t, hs.api("GET", "/api/v1/cvs", ""), http.StatusOK)
	if len(list.Items) != 0 {
		t.Fatalf("new account has CVs: %v", list.Items)
	}
}

func TestUpdateInterfaceLanguage(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	uiLocale := func(rec *httptest.ResponseRecorder) any {
		t.Helper()
		var me map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &me); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("me: %d %s", rec.Code, rec.Body)
		}
		v, ok := me["ui_locale"]
		if !ok {
			t.Fatalf("me has no ui_locale: %s", rec.Body)
		}
		return v
	}

	if v := uiLocale(hs.do("GET", "/api/v1/me", nil)); v != nil {
		t.Fatalf("new account ui_locale = %v, want null", v)
	}
	if v := uiLocale(hs.api("PATCH", "/api/v1/me", `{"ui_locale":"es"}`)); v != "es" {
		t.Fatalf("after PATCH es: %v", v)
	}
	if v := uiLocale(hs.do("GET", "/api/v1/me", nil)); v != "es" {
		t.Fatalf("GET after PATCH es: %v", v)
	}

	for body, want := range map[string]string{
		`{"ui_locale":"de"}`: "LOCALE_UNSUPPORTED", // a CV language, not an interface one
		`{"ui_locale":"xx"}`: "LOCALE_UNSUPPORTED",
		`{"ui_locale":5}`:    "REQUEST_INVALID",
		`{}`:                 "REQUEST_INVALID",
	} {
		rec := hs.api("PATCH", "/api/v1/me", body)
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("PATCH %s: %d %s, want %s", body, rec.Code, rec.Body, want)
		}
	}
	if rec := hs.do("PATCH", "/api/v1/me", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin PATCH: %d", rec.Code)
	}
	if v := uiLocale(hs.do("GET", "/api/v1/me", nil)); v != "es" {
		t.Fatalf("rejected PATCHes changed ui_locale to %v", v)
	}

	if v := uiLocale(hs.api("PATCH", "/api/v1/me", `{"ui_locale":null}`)); v != nil {
		t.Fatalf("after PATCH null: %v", v)
	}
}

func TestUpdateEditorPreferences(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	me := func(rec *httptest.ResponseRecorder) map[string]any {
		t.Helper()
		var m map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("me: %d %s", rec.Code, rec.Body)
		}
		return m
	}

	if m := me(hs.do("GET", "/api/v1/me", nil)); m["editor_view"] != "yaml" || m["yaml_wrap"] != false || m["diff_view"] != "split" {
		t.Fatalf("defaults: %v %v", m["editor_view"], m["yaml_wrap"])
	}
	hs.api("PATCH", "/api/v1/me", `{"ui_locale":"es"}`)
	// Each field on its own; the others keep their value.
	if m := me(hs.api("PATCH", "/api/v1/me", `{"editor_view":"form"}`)); m["editor_view"] != "form" || m["yaml_wrap"] != false || m["ui_locale"] != "es" {
		t.Fatalf("after editor_view: %v", m)
	}
	if m := me(hs.api("PATCH", "/api/v1/me", `{"yaml_wrap":true}`)); m["editor_view"] != "form" || m["yaml_wrap"] != true || m["ui_locale"] != "es" {
		t.Fatalf("after yaml_wrap: %v", m)
	}
	if m := me(hs.api("PATCH", "/api/v1/me", `{"diff_view":"unified"}`)); m["diff_view"] != "unified" || m["yaml_wrap"] != true {
		t.Fatalf("after diff_view: %v", m)
	}
	if m := me(hs.do("GET", "/api/v1/me", nil)); m["editor_view"] != "form" || m["yaml_wrap"] != true {
		t.Fatalf("GET after PATCHes: %v", m)
	}

	for _, body := range []string{
		`{"editor_view":"preview"}`,
		`{"editor_view":null}`,
		`{"yaml_wrap":"yes"}`,
		`{"yaml_wrap":null}`,
		`{"diff_view":"inline"}`,
		`{"editor_view":"yaml","yaml_wrap":1}`, // one bad field rejects the whole request
	} {
		if rec := hs.api("PATCH", "/api/v1/me", body); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "REQUEST_INVALID") {
			t.Fatalf("PATCH %s: %d %s", body, rec.Code, rec.Body)
		}
	}
	if m := me(hs.do("GET", "/api/v1/me", nil)); m["editor_view"] != "form" || m["yaml_wrap"] != true {
		t.Fatalf("rejected PATCHes changed preferences: %v", m)
	}
}
