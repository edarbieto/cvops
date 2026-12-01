-- +goose Up
-- Job descriptions the user tracks, each pointing at the exact CV version and locale sent.
-- cv_version_id is NULL only while status is 'saved' (not applied yet). Its foreign key is
-- NO ACTION, checked at the end of the statement, so deleting a CV removes its versions
-- and job descriptions together, while deleting a version alone is refused.
CREATE TABLE job_descriptions (
    id                uuid        PRIMARY KEY,
    user_id           uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    cv_id             uuid        NOT NULL REFERENCES cvs (id) ON DELETE CASCADE,
    cv_version_id     uuid        REFERENCES cv_versions (id),
    locale            text,
    company           text        NOT NULL,
    title             text        NOT NULL,
    url               text,
    description       text,
    status            text        NOT NULL CHECK (status IN ('saved', 'applied', 'interviewing', 'offer', 'rejected', 'withdrawn')),
    status_changed_at timestamptz NOT NULL DEFAULT now(),
    notes             text,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    CHECK ((cv_version_id IS NULL) = (locale IS NULL)),
    CHECK (status = 'saved' OR cv_version_id IS NOT NULL)
);

CREATE INDEX job_descriptions_user_idx ON job_descriptions (user_id, status_changed_at DESC);
CREATE INDEX job_descriptions_cv_idx ON job_descriptions (cv_id);
CREATE INDEX job_descriptions_version_idx ON job_descriptions (cv_version_id) WHERE cv_version_id IS NOT NULL;

-- +goose Down
DROP TABLE job_descriptions;
