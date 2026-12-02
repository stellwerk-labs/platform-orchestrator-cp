-- +goose Up
-- Core's mirror of the Data Plane's one-way job Runner retirement.
ALTER TABLE installation_maintenance ADD COLUMN job_runners_retired boolean NOT NULL DEFAULT false;
-- +goose Down
ALTER TABLE installation_maintenance DROP COLUMN job_runners_retired;
