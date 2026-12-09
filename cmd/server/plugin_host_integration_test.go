//go:build integration

package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/api"
	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/config"
	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/entitlements"
	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/model"
	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/pgtest"
	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/pluginmanager"
	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/plugins"
	"github.com/stellwerk-labs/platform-orchestrator-cp/shared/v3/plugincontext"
	"github.com/stellwerk-labs/platform-orchestrator-cp/shared/v3/pluginstatus"
	orchestratoriam "github.com/stellwerk-labs/platform-orchestrator-iam/shared/genclient"
	"github.com/stellwerk-labs/platform-orchestrator-iam/shared/userid"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestPluginHostStartupSeparatesBackendAndDataPlaneTrust(t *testing.T) {
	ctx := t.Context()
	const org, pluginID = "transport-org", "dev.example.transport"
	pluginCA, pluginLeaf := hostTestCertificate(t, "plugin-fixture")
	platformCA, platformLeaf := hostTestCertificate(t, "platform-fixture")
	platformRoots := x509.NewCertPool()
	require.True(t, platformRoots.AppendCertsFromPEM(platformCA))

	var operationRequests, statusRequests, dataPlaneRequests atomic.Int64
	var report atomic.Pointer[pluginstatus.Report]
	mux := http.NewServeMux()
	mux.Handle("GET "+pluginstatus.Path, pluginstatus.Handler(func(context.Context) (pluginstatus.Report, error) {
		statusRequests.Add(1)
		return *report.Load(), nil
	}))
	mux.HandleFunc("GET /orgs/"+org+"/probe", hostTestReply(&operationRequests, `{"source":"plugin"}`))
	backend, backendCert := hostTestPeer(t, &pluginLeaf, mux)
	fixedPath := "GET /orgs/" + org + "/plugins/" + pluginID + "/observations/v1/capabilities"
	dataPlaneMux := http.NewServeMux()
	dataPlaneMux.HandleFunc(fixedPath, hostTestReply(&dataPlaneRequests, `{"source":"data-plane"}`))
	dataPlane, dataPlaneCert := hostTestPeer(t, &platformLeaf, dataPlaneMux)

	db := hostTestDatabase(t)
	dir := t.TempDir()
	caFile, signingFile := filepath.Join(dir, "plugin-ca.pem"), filepath.Join(dir, "fixture-signing.pem")
	require.NoError(t, os.WriteFile(caFile, pluginCA, 0o600))
	_, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	pkcs8, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(signingFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8}), 0o600))
	cfg := &config.Configuration{
		PluginHostEnabled: true, PluginIssuer: "local-transport-test",
		PluginSigningKeyFile: signingFile, PluginCAFile: caFile, PluginEntitlementMode: string(entitlements.Production),
		DataPlaneUrl: dataPlane.URL, IamUrl: "https://iam.example.invalid",
	}
	iam, err := orchestratoriam.NewClientWithResponses(cfg.IamUrl)
	require.NoError(t, err)
	server := &api.Server{Database: db, IamClient: iam, Logger: zap.NewNop()}
	adapter, err := configurePluginHost(ctx, cfg, server, 24*time.Hour, platformRoots)
	require.NoError(t, err)
	require.NotNil(t, adapter)

	operations := []plugins.Operation{{ID: "probe", Method: http.MethodGet, Path: "/orgs/{orgId}/probe"}}
	manifest := plugins.Manifest{ID: pluginID, DisplayName: "Transport probe", Version: "1.0.0", Operations: operations}
	raw, err := json.Marshal(manifest)
	require.NoError(t, err)
	digest := sha256.Sum256(raw)
	packageDigest := hex.EncodeToString(digest[:])
	actor := userid.NewHumanUserId()
	command := func(revision int64) pluginmanager.Command {
		return pluginmanager.Command{Actor: actor, ExpectedRevision: revision, IdempotencyKey: uuid.NewString(), Reason: "Check fixture transport"}
	}
	page, err := server.PluginManager.Installations(ctx)
	require.NoError(t, err)
	pkg, err := server.PluginManager.PushPackage(ctx, command(page.Revision), packageDigest, raw, nil)
	require.NoError(t, err)
	installation, err := server.PluginManager.CreateInstallation(ctx, command(pkg.Revision), packageDigest, backend.URL, "")
	require.NoError(t, err)
	report.Store(&pluginstatus.Report{
		InstallationID: installation.InstallationID.String(), PackageSHA256: packageDigest, MigrationGeneration: manifest.MigrationGeneration,
	})
	backendCert.Store(&platformLeaf)
	activate := command(installation.Revision)
	_, err = server.PluginManager.Transition(ctx, activate, installation.InstallationID, pluginmanager.ActionActivate)
	var conflict model.ErrConflict
	require.ErrorAs(t, err, &conflict)
	require.Equal(t, pluginmanager.DiagnosticStatusUnreachable, conflict.Code)
	require.Zero(t, statusRequests.Load(), "wrong CA must fail before the status handler")
	backendCert.Store(&pluginLeaf)
	active, err := server.PluginManager.Transition(ctx, activate, installation.InstallationID, pluginmanager.ActionActivate)
	require.NoError(t, err)
	require.Equal(t, model.PluginInstallationActive, active.State)
	require.EqualValues(t, 1, statusRequests.Load())
	t.Log("Manager status accepted plugin CA and rejected platform CA before HTTP")

	// Publish an already enabled fixture operation into the registry. This
	// transport test does not need IAM capability registration.
	require.Empty(t, server.PluginGateway.Registry.Replace(active.Revision, []plugins.Installation{{
		ID: pluginID, DisplayName: manifest.DisplayName, Version: manifest.Version, Backend: backend.URL,
		InstallationID: installation.InstallationID.String(), ManifestSHA256: packageDigest,
		Operations: operations, Organizations: map[string]plugins.AvailabilityState{org: plugins.StateAvailable},
	}}, false))
	invocation := plugins.Invocation{OperationID: "probe", IdempotencyKey: "fixture-operation"}
	result, err := server.PluginGateway.Invoke(ctx, org, pluginID, actor.String(), invocation)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, result.Status)
	require.JSONEq(t, `{"source":"plugin"}`, string(result.Body))
	backendCert.Store(&platformLeaf)
	_, err = server.PluginGateway.Invoke(ctx, org, pluginID, actor.String(), invocation)
	var gatewayError *plugins.GatewayError
	require.ErrorAs(t, err, &gatewayError)
	require.Equal(t, http.StatusServiceUnavailable, gatewayError.Status)
	require.EqualValues(t, 1, operationRequests.Load(), "wrong CA must fail before the operation handler")
	t.Log("Gateway operation accepted plugin CA and rejected platform CA before HTTP")

	fixed := plugins.DataPlaneRequest{
		OrgID: org, PluginID: pluginID, ActorID: actor, Action: "observation.capabilities", RequestID: "fixture-fixed-port",
	}
	result, err = server.PluginDataPlane.Call(ctx, fixed)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, result.Status)
	require.JSONEq(t, `{"source":"data-plane"}`, string(result.Body))
	dataPlaneCert.Store(&pluginLeaf)
	_, err = server.PluginDataPlane.Call(ctx, fixed)
	require.ErrorAs(t, err, &gatewayError)
	require.Equal(t, http.StatusServiceUnavailable, gatewayError.Status)
	require.EqualValues(t, 1, dataPlaneRequests.Load(), "wrong CA must fail before the Data Plane handler")
	t.Log("Fixed Data Plane port accepted platform CA and rejected plugin CA before HTTP")
}

func hostTestReply(count *atomic.Int64, response string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		if r.Header.Get(plugincontext.Header) == "" {
			http.Error(w, "missing delegated request", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(response))
	}
}

func hostTestPeer(t *testing.T, initial *tls.Certificate, handler http.Handler) (*httptest.Server, *atomic.Pointer[tls.Certificate]) {
	t.Helper()
	selected := new(atomic.Pointer[tls.Certificate])
	selected.Store(initial)
	server := httptest.NewUnstartedServer(handler)
	server.Config.SetKeepAlivesEnabled(false)
	server.TLS = &tls.Config{MinVersion: tls.VersionTLS12, GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
		return &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{*selected.Load()}}, nil
	}}
	server.StartTLS()
	t.Cleanup(server.Close)
	return server, selected
}

func hostTestCertificate(t *testing.T, name string) ([]byte, tls.Certificate) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	leafPublic, leafKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	now := time.Now()
	ca := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: name}, NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, ca, ca, public, private)
	require.NoError(t, err)
	leaf := &x509.Certificate{
		SerialNumber: big.NewInt(2), IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)},
		NotBefore: ca.NotBefore, NotAfter: ca.NotAfter,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, KeyUsage: x509.KeyUsageDigitalSignature,
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leaf, ca, leafPublic, private)
	require.NoError(t, err)
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}), tls.Certificate{
		Certificate: [][]byte{leafDER}, PrivateKey: leafKey,
	}
}

func hostTestDatabase(t *testing.T) model.Databaser {
	t.Helper()
	dsn := os.Getenv("PLUGIN_TEST_DATABASE_URL")
	require.NotEmpty(t, dsn)
	connection, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, connection.Close()) })
	schema := "plugin_host_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	_, err = connection.Exec("CREATE SCHEMA " + schema)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := connection.Exec("DROP SCHEMA " + schema + " CASCADE")
		require.NoError(t, err)
	})
	db, err := model.NewDatabaser(t.Context(), zap.NewNop(), pgtest.WithSearchPath(dsn, schema), model.WithExtensionResourceJournal())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	return db
}
