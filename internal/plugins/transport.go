package plugins

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net/http"
	"time"
)

// PluginBackendRoots returns the CAs Core verifies plugin backends against:
// the platform roots plus the operator's plugin CA bundle, if one is
// configured. It never changes platformRoots.
func PluginBackendRoots(platformRoots *x509.CertPool, pluginCA []byte) (*x509.CertPool, error) {
	if len(pluginCA) > 1<<20 {
		return nil, fmt.Errorf("plugin CA bundle exceeds 1 MiB")
	}
	roots := platformRoots.Clone()
	if len(pluginCA) > 0 && !roots.AppendCertsFromPEM(pluginCA) {
		return nil, fmt.Errorf("plugin CA bundle contains no valid certificate")
	}
	return roots, nil
}

// NewVerifiedHTTPClient verifies every server against roots without bypassing
// hostname verification. Redirects never carry delegated assertions to another
// destination.
func NewVerifiedHTTPClient(roots *x509.CertPool) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}
	return &http.Client{Transport: transport, Timeout: 30 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
}
