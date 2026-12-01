-- +goose Up
CREATE TABLE cvs (
    id             uuid        PRIMARY KEY,
    user_id        uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    title          text        NOT NULL,
    primary_locale text        NOT NULL,
    archived_at    timestamptz,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX cvs_user_id_idx ON cvs (user_id);

CREATE TABLE cv_locales (
    cv_id      uuid        NOT NULL REFERENCES cvs (id) ON DELETE CASCADE,
    locale     text        NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (cv_id, locale)
);

-- base_version_id gets its foreign key when cv_versions is created.
CREATE TABLE cv_drafts (
    cv_id           uuid        NOT NULL,
    locale          text        NOT NULL,
    content         text        NOT NULL,
    base_version_id uuid,
    revision        bigint      NOT NULL DEFAULT 1,
    updated_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (cv_id, locale),
    FOREIGN KEY (cv_id, locale) REFERENCES cv_locales (cv_id, locale) ON DELETE CASCADE
);

-- +goose Down
DROP TABLE cv_drafts;
DROP TABLE cv_locales;
DROP TABLE cvs;
