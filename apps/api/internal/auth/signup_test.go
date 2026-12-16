package auth

import (
	"testing"

	"github.com/edarbieto/cvops/apps/api/internal/config"
)

func TestSignupAllowed(t *testing.T) {
	allow := []string{"me@example.org", "@corp.example"}
	cases := []struct {
		mode  config.SignupMode
		email string
		want  bool
	}{
		{config.SignupOpen, "anyone@anywhere.test", true},
		{config.SignupClosed, "me@example.org", false},
		{config.SignupAllowlist, "Me@Example.org", true},
		{config.SignupAllowlist, "dev@corp.example", true},
		{config.SignupAllowlist, "other@example.org", false},
		{config.SignupAllowlist, "dev@evilcorp.example.net", false},
		{config.SignupAllowlist, "x@notcorp.example", false},
	}
	for _, c := range cases {
		if got := signupAllowed(c.mode, allow, c.email); got != c.want {
			t.Errorf("signupAllowed(%s, %q) = %v, want %v", c.mode, c.email, got, c.want)
		}
	}
}

func TestSafeReturnTo(t *testing.T) {
	cases := map[string]string{
		"":                       "/app",
		"/":                      "/",
		"/cvs/1?tab=diff":        "/cvs/1?tab=diff",
		"//evil.example":         "/app",
		"https://evil.example/x": "/app",
		"/\\evil.example":        "/app",
		"cvs":                    "/app",
		"/ok\r\nSet-Cookie: x":   "/app",
	}
	for in, want := range cases {
		if got := safeReturnTo(in); got != want {
			t.Errorf("safeReturnTo(%q) = %q, want %q", in, got, want)
		}
	}
}
