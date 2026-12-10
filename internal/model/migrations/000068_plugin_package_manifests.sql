-- +goose Up
-- The plugin manifest the plugin runtime verifies, as the exact bytes whose
-- SHA-256 is the package digest. Core reads the licence trust a package
-- brings for its own plugin from it. Packages registered without it keep
-- NULL.
ALTER TABLE plugin_packages ADD COLUMN plugin_manifest BYTEA
    CONSTRAINT plugin_packages_plugin_manifest_check CHECK (octet_length(plugin_manifest) <= 262144 AND encode(sha256(plugin_manifest), 'hex') = manifest_sha256);

-- +goose Down
-- The previous application cannot keep a package's licence trust; its
-- plugins would silently fall back to the operator's trust file. The lock
-- keeps a push from storing a plugin manifest after the check.
LOCK TABLE plugin_packages IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM plugin_packages WHERE plugin_manifest IS NOT NULL) THEN
        RAISE EXCEPTION 'cannot discard registered plugin manifests';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE plugin_packages DROP COLUMN plugin_manifest;
