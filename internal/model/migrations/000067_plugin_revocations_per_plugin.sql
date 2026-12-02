-- +goose Up
-- Revocation state belongs to a plugin. Plugins verify licences against
-- their own trust and may share an issuer ID with other keys, so a snapshot
-- verified for one plugin must neither revoke another plugin's grants nor
-- make its later snapshots stale. Rows imported before this change were
-- verified against the operator's trust file and applied to every plugin;
-- they keep the plugin '' and that meaning: the revocation state of plugin p
-- is its own rows and the rows of ''.
ALTER TABLE plugin_entitlement_revocations DROP CONSTRAINT plugin_entitlement_revocation_issuer_first_snapshot_sequen_fkey,
    DROP CONSTRAINT plugin_entitlement_revocations_pkey;
ALTER TABLE plugin_entitlement_revocation_snapshots DROP CONSTRAINT plugin_entitlement_revocation_snapshots_pkey,
    ADD COLUMN plugin_id TEXT NOT NULL DEFAULT '',
    ADD CONSTRAINT plugin_entitlement_revocation_snapshots_pkey PRIMARY KEY (plugin_id, issuer, revocation_sequence);
ALTER TABLE plugin_entitlement_revocation_snapshots ALTER COLUMN plugin_id DROP DEFAULT;
ALTER TABLE plugin_entitlement_revocations ADD COLUMN plugin_id TEXT NOT NULL DEFAULT '',
    ADD CONSTRAINT plugin_entitlement_revocations_pkey PRIMARY KEY (plugin_id, issuer, issuance_id),
    ADD CONSTRAINT plugin_entitlement_revocations_snapshot_fkey FOREIGN KEY (plugin_id, issuer, first_snapshot_sequence)
        REFERENCES plugin_entitlement_revocation_snapshots (plugin_id, issuer, revocation_sequence) ON DELETE RESTRICT;
ALTER TABLE plugin_entitlement_revocations ALTER COLUMN plugin_id DROP DEFAULT;

-- +goose Down
-- The previous application keeps one revocation state per issuer and would
-- apply one plugin's snapshots to every plugin. The lock keeps an import
-- from adding a per-plugin snapshot after the check.
LOCK TABLE plugin_entitlement_revocation_snapshots, plugin_entitlement_revocations IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM plugin_entitlement_revocation_snapshots WHERE plugin_id <> '') THEN
        RAISE EXCEPTION 'cannot downgrade while per-plugin revocation snapshots exist';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE plugin_entitlement_revocations DROP CONSTRAINT plugin_entitlement_revocations_snapshot_fkey,
    DROP CONSTRAINT plugin_entitlement_revocations_pkey,
    DROP COLUMN plugin_id,
    ADD CONSTRAINT plugin_entitlement_revocations_pkey PRIMARY KEY (issuer, issuance_id);
ALTER TABLE plugin_entitlement_revocation_snapshots DROP CONSTRAINT plugin_entitlement_revocation_snapshots_pkey,
    DROP COLUMN plugin_id,
    ADD CONSTRAINT plugin_entitlement_revocation_snapshots_pkey PRIMARY KEY (issuer, revocation_sequence);
ALTER TABLE plugin_entitlement_revocations ADD CONSTRAINT plugin_entitlement_revocation_issuer_first_snapshot_sequen_fkey
    FOREIGN KEY (issuer, first_snapshot_sequence) REFERENCES plugin_entitlement_revocation_snapshots (issuer, revocation_sequence) ON DELETE RESTRICT;
