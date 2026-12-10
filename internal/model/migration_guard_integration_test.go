//go:build integration

package model

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// exerciseSQLMigrationDown tests an individual historical guard against real
// data. A full-chain downgrade can stop at a newer guard before reaching it.
// The Goose journal stays untouched; successful round trips reinstall the same
// migration inside one transaction before committing.
func exerciseSQLMigrationDown(t *testing.T, db Databaser, version int, roundTrip bool) error {
	t.Helper()
	up, down := migrationSections(t, version)
	tx, err := db.BeginTx(t.Context(), nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.ExecContext(t.Context(), down); err != nil {
		return err
	}
	if !roundTrip {
		return nil
	}
	if _, err = tx.ExecContext(t.Context(), up); err != nil {
		return err
	}
	return tx.Commit()
}

// migrationSections returns the Up and Down SQL of one migration.
func migrationSections(t *testing.T, version int) (string, string) {
	t.Helper()
	paths, err := fs.Glob(embedMigrations, fmt.Sprintf("migrations/%06d_*.sql", version))
	require.NoError(t, err)
	require.Len(t, paths, 1)
	source, err := embedMigrations.ReadFile(paths[0])
	require.NoError(t, err)
	up, down, found := strings.Cut(string(source), "-- +goose Down")
	require.True(t, found, "migration must contain a Down section")
	return up, down
}

// A downgrade guard locks its table before it looks. A writer that is
// still open when the downgrade starts commits first, and the guard then
// sees its rows instead of dropping them after an empty check.
func TestDowngradeGuardsWaitForOpenWriters(t *testing.T) {
	sum := func(raw []byte) []byte { digest := sha256.Sum256(raw); return digest[:] }
	pluginManifest := []byte(`{"schemaVersion":1}`)
	for _, test := range []struct {
		version int
		write   string
		args    []any
		refusal string
	}{
		{70, `UPDATE installation_maintenance SET revision=1,enabled=true,maintenance='drain' WHERE singleton`, nil, "switch maintenance to pause or off"},
		{67, `INSERT INTO plugin_entitlement_revocation_snapshots(plugin_id,issuer,revocation_sequence,cose,digest,key_id,issued_at,trust_class,importer,source_digest)
			VALUES('dev.example.workflow','issuer.example',1,'\x01',$1,'\x01',now(),'development','internal_system',$1)`, []any{sum(nil)}, "cannot downgrade while per-plugin revocation snapshots exist"},
		{68, `INSERT INTO plugin_packages(manifest_sha256,plugin_id,version,manifest,plugin_manifest,created_by) VALUES($1,'dev.example.workflow','1.0.0','{}',$2,$3)`,
			[]any{hex.EncodeToString(sum(pluginManifest)), pluginManifest, uuid.New()}, "cannot discard registered plugin manifests"},
	} {
		t.Run(fmt.Sprint(test.version), func(t *testing.T) {
			db := externalOperationDatabase(t)
			ctx := t.Context()
			writer, err := db.BeginTx(ctx, nil)
			require.NoError(t, err)
			defer func() { _ = writer.Rollback() }()
			_, err = writer.ExecContext(ctx, test.write, test.args...)
			require.NoError(t, err)
			_, down := migrationSections(t, test.version)
			downgrade, err := db.BeginTx(ctx, nil)
			require.NoError(t, err)
			defer func() { _ = downgrade.Rollback() }()
			done := make(chan error, 1)
			go func() {
				_, err := downgrade.ExecContext(ctx, down)
				done <- err
			}()
			require.Eventually(t, func() bool {
				var waiting int
				return db.(*databaser).DB.QueryRowContext(ctx, `SELECT count(*) FROM pg_locks l JOIN pg_database d ON d.oid=l.database WHERE NOT l.granted AND l.locktype='relation' AND d.datname=current_database()`).Scan(&waiting) == nil && waiting > 0
			}, 5*time.Second, 10*time.Millisecond, "the downgrade waits for the writer")
			require.NoError(t, writer.Commit())
			require.ErrorContains(t, <-done, test.refusal)
		})
	}
}
