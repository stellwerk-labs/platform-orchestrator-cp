package plugins

import (
	"bytes"
	"crypto/x509"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestServiceTransportVerifiesOperatorCA(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	defer server.Close()
	roots, err := PluginBackendRoots(x509.NewCertPool(), nil)
	require.NoError(t, err)
	untrusted, err := NewVerifiedHTTPClient(roots).Get(server.URL)
	if untrusted != nil {
		require.NoError(t, untrusted.Body.Close())
	}
	require.Error(t, err, "an untrusted private issuer must fail closed")
	roots, err = PluginBackendRoots(x509.NewCertPool(), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}))
	require.NoError(t, err)
	response, err := NewVerifiedHTTPClient(roots).Get(server.URL)
	require.NoError(t, err)
	defer func() { require.NoError(t, response.Body.Close()) }()
	require.Equal(t, http.StatusNoContent, response.StatusCode)
	_, err = PluginBackendRoots(x509.NewCertPool(), []byte("not-a-certificate"))
	require.Error(t, err)
	_, err = PluginBackendRoots(x509.NewCertPool(), bytes.Repeat([]byte{'x'}, (1<<20)+1))
	require.Error(t, err)
}
