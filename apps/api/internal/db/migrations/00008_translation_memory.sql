-- +goose Up
-- Per-CV translation memory (ADR-007): primary-locale text, keyed by the SHA-256 of its
-- normalized form, mapped to its translation in one target locale. Manual corrections
-- (origin = 'manual') are what survive re-translation.
CREATE TABLE translation_memory (
    id          uuid        PRIMARY KEY,
    cv_id       uuid        NOT NULL REFERENCES cvs (id) ON DELETE CASCADE,
    locale      text        NOT NULL,
    source_hash bytea       NOT NULL,
    source_text text        NOT NULL,
    target_text text        NOT NULL,
    origin      text        NOT NULL CHECK (origin IN ('machine', 'manual')),
    provider    text,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (cv_id, locale, source_hash)
);

-- +goose Down
DROP TABLE translation_memory;
