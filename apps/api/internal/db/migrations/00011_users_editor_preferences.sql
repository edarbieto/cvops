-- +goose Up
-- Editor preferences chosen on the account page, the same on every device: the view a CV
-- opens in and whether the YAML editor wraps long lines. Additive only.
ALTER TABLE users
    ADD COLUMN editor_view text NOT NULL DEFAULT 'yaml' CHECK (editor_view IN ('yaml', 'form')),
    ADD COLUMN yaml_wrap boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE users DROP COLUMN yaml_wrap, DROP COLUMN editor_view;
