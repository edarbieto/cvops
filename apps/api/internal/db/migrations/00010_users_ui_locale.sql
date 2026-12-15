-- +goose Up
-- Interface language chosen on the account page (ADR-012). NULL follows the browser.
-- Additive only; the list of interface languages is also in the API and the web app.
ALTER TABLE users
    ADD COLUMN ui_locale text CHECK (ui_locale IN ('en', 'es'));

-- +goose Down
ALTER TABLE users DROP COLUMN ui_locale;
