-- +goose Up
-- How diffs are shown, chosen with a toggle above any diff and the same on every device:
-- side by side ('split') or in one column ('unified'; phones always use it). Additive only.
ALTER TABLE users
    ADD COLUMN diff_view text NOT NULL DEFAULT 'split' CHECK (diff_view IN ('split', 'unified'));

-- +goose Down
ALTER TABLE users DROP COLUMN diff_view;
