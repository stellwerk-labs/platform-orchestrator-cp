package plugins

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// The platform roots of this test hold the "public" CA, standing in for a
// public CA the platform trusts.
func TestPluginBackendRoots(t *testing.T) {
	pluginCA, nextPluginCA, public := newTestCA(t, "plugin CA"), newTestCA(t, "next plugin CA"), newTestCA(t, "public CA")
	pluginBackend, nextPluginBackend, publicBackend := pluginCA.serve(t), nextPluginCA.serve(t), public.serve(t)
	tests := []struct {
		name     string
		pluginCA []byte
		want     *x509.CertPool
		trusted  []*httptest.Server
		refused  []*httptest.Server
	}{
		{"without a plugin CA, the platform roots", nil, public.pool(), []*httptest.Server{publicBackend}, []*httptest.Server{pluginBackend}},
		{"with a plugin CA, that CA alone", pluginCA.pem(), pluginCA.pool(), []*httptest.Server{pluginBackend}, []*httptest.Server{publicBackend, nextPluginBackend}},
		{"every CA of the plugin CA bundle, as during a rotation", append(pluginCA.pem(), nextPluginCA.pem()...), pool(pluginCA, nextPluginCA),
			[]*httptest.Server{pluginBackend, nextPluginBackend}, []*httptest.Server{publicBackend}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			roots, err := PluginBackendRoots(public.pool(), test.pluginCA)
			require.NoError(t, err)
			require.True(t, roots.Equal(test.want), "the plugin backend roots must be exactly the expected CAs")
			client := NewVerifiedHTTPClient(roots)
			for _, server := range test.trusted {
				response, err := client.Get(server.URL)
				require.NoError(t, err)
				require.NoError(t, response.Body.Close())
				require.Equal(t, http.StatusNoContent, response.StatusCode)
			}
			for _, server := range test.refused {
				response, err := client.Get(server.URL)
				if response != nil {
					require.NoError(t, response.Body.Close())
				}
				var unknown x509.UnknownAuthorityError
				require.ErrorAs(t, err, &unknown)
			}
		})
	}
}

func TestPluginBackendRootsRefuseAnInvalidBundle(t *testing.T) {
	_, err := PluginBackendRoots(x509.NewCertPool(), []byte("not-a-certificate"))
	require.Error(t, err)
	_, err = PluginBackendRoots(x509.NewCertPool(), bytes.Repeat([]byte{'x'}, (1<<20)+1))
	require.Error(t, err)
}

// testCA is a certificate authority minted for one test.
type testCA struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
}

func newTestCA(t *testing.T, name string) testCA {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: name}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	require.NoError(t, err)
	cert, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	return testCA{cert: cert, key: key}
}

func (ca testCA) pem() []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ca.cert.Raw})
}

func (ca testCA) pool() *x509.CertPool {
	return pool(ca)
}

func pool(cas ...testCA) *x509.CertPool {
	roots := x509.NewCertPool()
	for _, ca := range cas {
		roots.AddCert(ca.cert)
	}
	return roots
}

// serve starts an HTTPS server on 127.0.0.1 with a certificate the CA issued.
func (ca testCA) serve(t *testing.T) *httptest.Server {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{SerialNumber: big.NewInt(2), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, template, ca.cert, &key.PublicKey, ca.key)
	require.NoError(t, err)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	server.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	server.StartTLS()
	t.Cleanup(server.Close)
	return server
}
