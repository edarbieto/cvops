-- +goose Up
-- Immutable snapshots (ADR-006). Rows are only deleted together with their CV.
CREATE TABLE cv_versions (
    id               uuid        PRIMARY KEY,
    cv_id            uuid        NOT NULL REFERENCES cvs (id) ON DELETE CASCADE,
    number           int         NOT NULL CHECK (number > 0),
    message          text        NOT NULL,
    committed_locale text        NOT NULL,
    engine_version   text        NOT NULL,
    created_at       timestamptz NOT NULL DEFAULT now(),
    UNIQUE (cv_id, number)
);

CREATE TABLE cv_version_contents (
    version_id         uuid        NOT NULL REFERENCES cv_versions (id) ON DELETE CASCADE,
    locale             text        NOT NULL,
    content            text,
    content_sha256     bytea,
    origin             text        NOT NULL CHECK (origin IN ('manual', 'machine', 'carried')),
    translation_status text        NOT NULL CHECK (translation_status IN ('none', 'pending', 'done', 'failed')),
    leaf_origins       jsonb,
    needs_review       jsonb       NOT NULL DEFAULT '[]',
    provider           text,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (version_id, locale)
);

ALTER TABLE cv_drafts
    ADD CONSTRAINT cv_drafts_base_version_id_fkey
    FOREIGN KEY (base_version_id) REFERENCES cv_versions (id) ON DELETE SET NULL;

-- +goose Down
ALTER TABLE cv_drafts DROP CONSTRAINT cv_drafts_base_version_id_fkey;
DROP TABLE cv_version_contents;
DROP TABLE cv_versions;
