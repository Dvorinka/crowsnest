-- Quorum (v0.4): track which probe region reported each check result so a
-- monitor is down only when N of M regions agree.

-- +goose Up
ALTER TABLE check_results ADD COLUMN probe_region text;

CREATE INDEX check_results_region ON check_results (probe_region) WHERE probe_region IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS check_results_region;
ALTER TABLE check_results DROP COLUMN probe_region;
