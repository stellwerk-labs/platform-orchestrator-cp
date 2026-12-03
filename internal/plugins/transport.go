package plugins

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net/http"
	"time"
)

// PluginBackendRoots returns the CAs Core verifies plugin backends against.
// A Plugin Manager writer chooses each backend origin, and the status a
// backend answers proves an activation. So once the operator configures a
// plugin CA bundle, it is all Core trusts there: a certificate from a public
// CA for an origin of the writer's choosing proves nothing. Without a plugin
// CA, Core trusts the platform roots.
func PluginBackendRoots(platformRoots *x509.CertPool, pluginCA []byte) (*x509.CertPool, error) {
	if len(pluginCA) == 0 {
		return platformRoots, nil
	}
	if len(pluginCA) > 1<<20 {
		return nil, fmt.Errorf("plugin CA bundle exceeds 1 MiB")
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pluginCA) {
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
