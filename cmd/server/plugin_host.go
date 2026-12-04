package main

import (
	"context"
	"crypto/x509"
	"fmt"
	"net/http"
	"time"

	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/api"
	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/config"
	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/entitlements"
	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/pluginentitlements"
	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/pluginmanager"
	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/plugins"
	iamadmin "github.com/stellwerk-labs/platform-orchestrator-iam/shared/adminapi"
	"github.com/stellwerk-labs/platform-orchestrator-iam/shared/userid"
	"go.uber.org/zap"
)

func configurePluginHost(ctx context.Context, cfg *config.Configuration, server *api.Server, journalRetention time.Duration, platformRoots *x509.CertPool) (*pluginentitlements.Adapter, error) {
	signingKey, err := plugins.LoadSigningKey(cfg.PluginSigningKeyFile)
	if err != nil {
		return nil, fmt.Errorf("initialize plugin gateway: %w", err)
	}
	registry := &plugins.InstallationRegistry{}
	adminClient, err := iamadmin.NewClientWithResponses(cfg.IamUrl, iamadmin.WithHTTPClient(&http.Client{Timeout: 10 * time.Second}), iamadmin.WithRequestEditorFn(func(ctx context.Context, req *http.Request) error {
		req.Header.Set("From", userid.InternalSystemUuid.String())
		return nil
	}))
	if err != nil {
		return nil, fmt.Errorf("initialize canonical IAM Admin client: %w", err)
	}
	gateway := &plugins.Gateway{Registry: registry, SigningKey: signingKey, Issuer: cfg.PluginIssuer, OrganizationAdmins: &plugins.IAMOrganizationAdminAuthorizer{Client: adminClient}}
	if err := gateway.Validate(); err != nil {
		return nil, fmt.Errorf("initialize plugin gateway: %w", err)
	}
	pluginCA, err := plugins.LoadPluginCA(cfg.PluginCAFile)
	if err != nil {
		return nil, fmt.Errorf("read operator plugin CA bundle: %w", err)
	}
	backendRoots, err := plugins.PluginBackendRoots(platformRoots, pluginCA)
	if err != nil {
		return nil, fmt.Errorf("initialize verified plugin transport: %w", err)
	}
	// Plugin operation calls, status reads and maintenance reads all go
	// through this client.
	gateway.Client = plugins.NewVerifiedHTTPClient(backendRoots)
	server.PluginGateway = gateway
	server.PluginJournalRetention = journalRetention
	server.Plugins = registry
	adapter, diagnostics, err := pluginentitlements.New(server.Database, entitlements.TrustClass(cfg.PluginEntitlementMode), cfg.PluginEntitlementTrustFile, time.Now)
	if err != nil {
		return nil, fmt.Errorf("initialize offline plugin entitlements: %w", err)
	}
	// Licence material never stops Core; a licence problem degrades only
	// the affected plugins, which report not_entitled or untrusted.
	for _, diagnostic := range diagnostics {
		server.Logger.Error("Plugin entitlement material was not applied; affected plugins stay unentitled", zap.String("diagnostic", diagnostic.Code), zap.String("detail", diagnostic.Detail))
	}
	registry.Entitlements = adapter
	server.PluginEntitlements = adapter
	server.PluginManager, err = pluginmanager.New(pluginmanager.Config{
		Database: server.Database, Registry: registry, Entitlements: adapter, StatusClient: gateway.Client,
		IAM: server.IamClient, AllowDevelopmentHTTP: cfg.PluginDevelopmentHTTP, Logger: server.Logger,
	})
	if err != nil {
		return nil, fmt.Errorf("configure Plugin Manager: %w", err)
	}
	// Serve plugins only once this replica holds a snapshot.
	if err := server.PluginManager.Refresh(ctx); err != nil {
		return nil, fmt.Errorf("load Plugin Manager state: %w", err)
	}
	server.PluginDataPlane, err = plugins.NewDataPlanePort(cfg.DataPlaneUrl, gateway, cfg.PluginDevelopmentHTTP || cfg.PluginDataPlaneInternalHTTP)
	if err != nil {
		return nil, fmt.Errorf("initialize fixed Data Plane plugin port: %w", err)
	}
	// The fixed Data Plane port trusts the platform roots. The plugin CA is
	// for plugin backends.
	server.PluginDataPlane.Client = plugins.NewVerifiedHTTPClient(platformRoots)
	registry.Protocols = server.PluginDataPlane
	return adapter, nil
}
