package cvs

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/google/uuid"

	"github.com/edarbieto/cvops/apps/api/internal/engine"
)

func hashOf(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func TestManualTranslationsKeepsOneRowPerSource(t *testing.T) {
	p, err := manualTranslations(uuid.New(), "es", []engine.Translation{
		{Path: "a", SourceText: "Lead", SourceHash: hashOf("Lead"), Text: "Líder"},
		{Path: "b", SourceText: "Team", SourceHash: hashOf("Team"), Text: "Equipo"},
		{Path: "c", SourceText: "Lead", SourceHash: hashOf("Lead"), Text: "Dirección"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.SourceHashes) != 2 || p.TargetTexts[0] != "Dirección" || p.TargetTexts[1] != "Equipo" ||
		len(p.SourceTexts) != 2 || p.Locale != "es" {
		t.Fatalf("params: %+v", p)
	}
}

func TestManualTranslationsRejectsBadHashes(t *testing.T) {
	for _, h := range []string{"zz", hashOf("x")[:10]} {
		if _, err := manualTranslations(uuid.New(), "es", []engine.Translation{{Path: "a", SourceHash: h}}); err == nil {
			t.Errorf("hash %q accepted", h)
		}
	}
}
