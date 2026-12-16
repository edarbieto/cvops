package auth

import (
	"strings"

	"github.com/edarbieto/cvops/apps/api/internal/config"
)

// signupAllowed applies the instance signup policy to a verified email (ADR-005).
// Allowlist entries are full emails ("me@example.org") or domains ("@example.org").
func signupAllowed(mode config.SignupMode, allowlist []string, email string) bool {
	switch mode {
	case config.SignupOpen:
		return true
	case config.SignupAllowlist:
		email = strings.ToLower(email)
		for _, entry := range allowlist {
			if strings.HasPrefix(entry, "@") {
				if strings.HasSuffix(email, entry) {
					return true
				}
			} else if email == entry {
				return true
			}
		}
	}
	return false
}

// safeReturnTo keeps post-login redirects on our own site: only absolute paths are
// accepted ("/cvs/1"), never other hosts ("//evil.example", "https://…", "/\evil").
// AppPath is where the web app lives; the public pages are outside it.
const AppPath = "/app"

func safeReturnTo(path string) string {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.ContainsAny(path, "\\\r\n") {
		return AppPath
	}
	return path
}
