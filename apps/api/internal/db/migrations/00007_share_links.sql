-- +goose Up
-- Public, read-only links to one locale of a CV version (or of its latest version when
-- cv_version_id is NULL). Tokens are 128-bit random; unknown and disabled tokens look alike.
CREATE TABLE share_links (
    id            uuid        PRIMARY KEY,
    cv_id         uuid        NOT NULL REFERENCES cvs (id) ON DELETE CASCADE,
    token         text        NOT NULL UNIQUE,
    locale        text        NOT NULL,
    cv_version_id uuid        REFERENCES cv_versions (id),
    enabled       boolean     NOT NULL DEFAULT true,
    view_count    int         NOT NULL DEFAULT 0,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX share_links_cv_idx ON share_links (cv_id);

-- +goose Down
DROP TABLE share_links;
