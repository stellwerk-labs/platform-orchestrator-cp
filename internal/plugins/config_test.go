package plugins

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLoadPluginCA(t *testing.T) {
	directory := t.TempDir()
	bundle := filepath.Join(directory, "plugin-ca.pem")
	require.NoError(t, os.WriteFile(bundle, []byte("bundle"), 0o600))

	loaded, err := LoadPluginCA("")
	require.NoError(t, err)
	require.Nil(t, loaded, "no file means no plugin CA")

	loaded, err = LoadPluginCA(bundle)
	require.NoError(t, err)
	require.Equal(t, []byte("bundle"), loaded)

	_, err = LoadPluginCA(filepath.Join(directory, "missing.pem"))
	require.Error(t, err, "an unreadable file stops Core")

	empty := filepath.Join(directory, "empty.pem")
	require.NoError(t, os.WriteFile(empty, nil, 0o600))
	_, err = LoadPluginCA(empty)
	require.ErrorContains(t, err, "is empty", "an empty file must not mean no plugin CA")
}
