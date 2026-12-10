-- +goose Up
-- One retained, attributed restart of an Environment's custody chain. The
-- Native admission checks start at this row instead of the first admission.
CREATE TABLE environment_custody_handoffs (
    org_id TEXT NOT NULL REFERENCES orgs(id) ON DELETE RESTRICT,
    handoff_id UUID NOT NULL,
    environment_uuid UUID NOT NULL,
    project_uuid UUID NOT NULL,
    from_runner_id TEXT NOT NULL,
    from_runner_uuid UUID NOT NULL,
    native_target JSONB NOT NULL,
    admission_epoch BIGINT NOT NULL CHECK (admission_epoch > 0),
    -- Plugin dispatches carry no admission epoch, so the row names the settled
    -- ones it supersedes.
    superseded_external_dispatches JSONB NOT NULL CHECK (jsonb_typeof(superseded_external_dispatches) = 'array'),
    actor_id UUID NOT NULL,
    reason TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, handoff_id),
    UNIQUE (org_id, environment_uuid)
);

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM environment_custody_handoffs) THEN
        RAISE EXCEPTION 'cannot discard Environment custody hand-overs';
    END IF;
END $$;
-- +goose StatementEnd
DROP TABLE environment_custody_handoffs;
