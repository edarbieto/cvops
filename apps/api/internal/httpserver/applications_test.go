package httpserver

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/edarbieto/cvops/apps/api/internal/auth"
	"github.com/edarbieto/cvops/apps/api/internal/config"
)

type jobBody struct {
	ID              string  `json:"id"`
	CvID            string  `json:"cv_id"`
	CvTitle         string  `json:"cv_title"`
	Version         *int    `json:"version"`
	Locale          *string `json:"locale"`
	Company         string  `json:"company"`
	Title           string  `json:"title"`
	URL             *string `json:"url"`
	Status          string  `json:"status"`
	StatusChangedAt string  `json:"status_changed_at"`
	Notes           *string `json:"notes"`
}

// cvWithVersions creates a CV whose "en" draft is saved as versions 1..n.
func (hs *harness) cvWithVersions(n int) string {
	hs.t.Helper()
	cvID := hs.newCV("v1")
	for i := 1; i <= n; i++ {
		d := decode[draftBody](hs.t, hs.api("GET", "/api/v1/cvs/"+cvID+"/drafts/en", ""), http.StatusOK)
		if i > 1 {
			d = decode[draftBody](hs.t, hs.api("PUT", "/api/v1/cvs/"+cvID+"/drafts/en",
				`{"content":"v`+strconv.Itoa(i)+`","if_revision":`+strconv.FormatInt(d.Revision, 10)+`}`), http.StatusOK)
		}
		hs.api("POST", "/api/v1/cvs/"+cvID+"/versions", `{"locale":"en","message":"m","if_revision":`+strconv.FormatInt(d.Revision, 10)+`}`)
	}
	return cvID
}

func TestJobDescriptionLifecycle(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cvID := hs.cvWithVersions(2)

	saved := decode[jobBody](t, hs.api("POST", "/api/v1/job-descriptions",
		`{"cv_id":"`+cvID+`","company":" Acme ","title":"Backend engineer","url":"https://jobs.example.org/1"}`), http.StatusCreated)
	if saved.Status != "saved" || saved.Version != nil || saved.Locale != nil || saved.Company != "Acme" || saved.CvTitle != "Backend Dev" {
		t.Fatalf("saved: %+v", saved)
	}

	// Moving past saved needs the version sent.
	if rec := hs.api("PATCH", "/api/v1/job-descriptions/"+saved.ID, `{"status":"applied"}`); !strings.Contains(rec.Body.String(), "VERSION_REQUIRED") {
		t.Fatalf("applied without version: %d %s", rec.Code, rec.Body)
	}
	applied := decode[jobBody](t, hs.api("PATCH", "/api/v1/job-descriptions/"+saved.ID, `{"status":"applied","version":2,"locale":"en"}`), http.StatusOK)
	if applied.Status != "applied" || *applied.Version != 2 || *applied.Locale != "en" || applied.StatusChangedAt == saved.StatusChangedAt {
		t.Fatalf("applied: %+v", applied)
	}

	// Editing other fields keeps the version and the status timestamp.
	noted := decode[jobBody](t, hs.api("PATCH", "/api/v1/job-descriptions/"+saved.ID, `{"notes":"call Friday","url":""}`), http.StatusOK)
	if *noted.Version != 2 || noted.StatusChangedAt != applied.StatusChangedAt || *noted.Notes != "call Friday" || noted.URL != nil {
		t.Fatalf("noted: %+v", noted)
	}
	// Unlinking the version is refused past saved.
	if rec := hs.api("PATCH", "/api/v1/job-descriptions/"+saved.ID, `{"version":null}`); !strings.Contains(rec.Body.String(), "VERSION_REQUIRED") {
		t.Fatalf("unlink: %d %s", rec.Code, rec.Body)
	}

	versions := decode[struct {
		Items []struct{ Number, Applications int }
	}](t, hs.api("GET", "/api/v1/cvs/"+cvID+"/versions", ""), http.StatusOK)
	if versions.Items[0].Number != 2 || versions.Items[0].Applications != 1 || versions.Items[1].Applications != 0 {
		t.Fatalf("version counts: %+v", versions.Items)
	}

	got := decode[jobBody](t, hs.api("GET", "/api/v1/job-descriptions/"+saved.ID, ""), http.StatusOK)
	if got.ID != saved.ID || *got.Version != 2 {
		t.Fatalf("get: %+v", got)
	}
	if rec := hs.api("DELETE", "/api/v1/job-descriptions/"+saved.ID, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", rec.Code)
	}
	if rec := hs.api("GET", "/api/v1/job-descriptions/"+saved.ID, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("get deleted: %d", rec.Code)
	}
}

func TestJobDescriptionValidation(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cvID := hs.cvWithVersions(1)
	body := func(extra string) string {
		return `{"cv_id":"` + cvID + `","company":"Acme","title":"Dev"` + extra + `}`
	}
	cases := []struct {
		body string
		code int
		err  string
	}{
		{body(`,"company":""`), http.StatusUnprocessableEntity, "COMPANY_INVALID"},
		{body(`,"title":"` + strings.Repeat("x", 201) + `"`), http.StatusUnprocessableEntity, "TITLE_INVALID"},
		{body(`,"status":"hired"`), http.StatusUnprocessableEntity, "STATUS_INVALID"},
		{body(`,"url":"javascript:alert(1)"`), http.StatusUnprocessableEntity, "URL_INVALID"},
		{body(`,"url":"https://"`), http.StatusUnprocessableEntity, "URL_INVALID"},
		{body(`,"status":"applied"`), http.StatusUnprocessableEntity, "VERSION_REQUIRED"},
		{body(`,"version":1`), http.StatusUnprocessableEntity, "LOCALE_INVALID"},
		{body(`,"version":1,"locale":"es"`), http.StatusUnprocessableEntity, "LOCALE_INVALID"},
		{body(`,"version":9,"locale":"en"`), http.StatusNotFound, "VERSION_NOT_FOUND"},
		{body(`,"version":0,"locale":"en"`), http.StatusBadRequest, "REQUEST_INVALID"},
		{body(`,"description":"` + strings.Repeat("x", 50*1024+1) + `"`), http.StatusRequestEntityTooLarge, "CONTENT_TOO_LARGE"},
		{`{"cv_id":"` + uuid.NewString() + `","company":"Acme","title":"Dev"}`, http.StatusNotFound, "CV_NOT_FOUND"},
		{`{"company":"Acme","title":"Dev"}`, http.StatusBadRequest, "REQUEST_INVALID"},
	}
	for _, c := range cases {
		rec := hs.api("POST", "/api/v1/job-descriptions", c.body)
		if rec.Code != c.code || !strings.Contains(rec.Body.String(), c.err) {
			t.Errorf("%.60s → %d %s, want %d %s", c.body, rec.Code, rec.Body, c.code, c.err)
		}
	}
	decode[jobBody](t, hs.api("POST", "/api/v1/job-descriptions", body(`,"status":"offer","version":1,"locale":"en"`)), http.StatusCreated)
}

func TestJobDescriptionListFilters(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	a, b := hs.cvWithVersions(1), hs.cvWithVersions(1)
	create := func(cv, company, status string) jobBody {
		return decode[jobBody](t, hs.api("POST", "/api/v1/job-descriptions",
			`{"cv_id":"`+cv+`","company":"`+company+`","title":"Engineer","status":"`+status+`","version":1,"locale":"en"}`), http.StatusCreated)
	}
	first := create(a, "Acme", "applied")
	create(a, "Globex 100%", "rejected")
	create(b, "Initech", "applied")

	list := func(query string) []string {
		res := decode[struct{ Items []jobBody }](t, hs.api("GET", "/api/v1/job-descriptions"+query, ""), http.StatusOK)
		out := []string{}
		for _, j := range res.Items {
			out = append(out, j.Company)
		}
		return out
	}
	for query, want := range map[string]string{
		"":                       "Initech,Globex 100%,Acme",
		"?cv_id=" + a:            "Globex 100%,Acme",
		"?status=applied":        "Initech,Acme",
		"?q=glob":                "Globex 100%",
		"?q=100%25":              "Globex 100%",
		"?q=%25":                 "Globex 100%",
		"?q=_":                   "",
		"?status=applied&q=INIT": "Initech",
	} {
		if got := strings.Join(list(query), ","); got != want {
			t.Errorf("list%s = %q, want %q", query, got, want)
		}
	}
	// Other edits keep the order; a status change moves the job to the top.
	hs.api("PATCH", "/api/v1/job-descriptions/"+first.ID, `{"company":"Acme Corp"}`)
	if got := strings.Join(list(""), ","); got != "Initech,Globex 100%,Acme Corp" {
		t.Errorf("after edit = %s", got)
	}
	hs.api("PATCH", "/api/v1/job-descriptions/"+first.ID, `{"status":"interviewing"}`)
	if got := list("")[0]; got != "Acme Corp" {
		t.Errorf("first after status change = %s", got)
	}
	for _, q := range []string{"?status=hired", "?cv_id=nope"} {
		if rec := hs.api("GET", "/api/v1/job-descriptions"+q, ""); rec.Code < 400 {
			t.Errorf("list%s = %d", q, rec.Code)
		}
	}
}

func TestJobDescriptionsAreIsolatedAndDeletedWithTheirCV(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cvID := hs.cvWithVersions(1)
	job := decode[jobBody](t, hs.api("POST", "/api/v1/job-descriptions",
		`{"cv_id":"`+cvID+`","company":"Acme","title":"Dev","status":"applied","version":1,"locale":"en"}`), http.StatusCreated)

	owner := hs.cookie
	hs.cookie = map[string]*http.Cookie{}
	hs.idp.id = auth.Identity{Subject: "43", Email: "mallory@example.org", EmailVerified: true, Name: "Mallory"}
	hs.login("good")
	for _, c := range []struct{ method, path, body string }{
		{"GET", "/api/v1/job-descriptions/" + job.ID, ""},
		{"PATCH", "/api/v1/job-descriptions/" + job.ID, `{"notes":"x"}`},
		{"DELETE", "/api/v1/job-descriptions/" + job.ID, ""},
		{"POST", "/api/v1/job-descriptions", `{"cv_id":"` + cvID + `","company":"A","title":"B"}`},
		{"GET", "/api/v1/job-descriptions/not-a-uuid", ""},
	} {
		if rec := hs.api(c.method, c.path, c.body); rec.Code != http.StatusNotFound {
			t.Errorf("%s %s = %d", c.method, c.path, rec.Code)
		}
	}
	if res := decode[struct{ Items []jobBody }](t, hs.api("GET", "/api/v1/job-descriptions", ""), http.StatusOK); len(res.Items) != 0 {
		t.Errorf("other user sees %d jobs", len(res.Items))
	}

	hs.cookie = owner
	if rec := hs.api("DELETE", "/api/v1/cvs/"+cvID, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete cv: %d %s", rec.Code, rec.Body)
	}
	var left int
	if err := hs.pool.QueryRow(context.Background(), "SELECT count(*) FROM job_descriptions").Scan(&left); err != nil || left != 0 {
		t.Fatalf("job descriptions left: %d %v", left, err)
	}
}
