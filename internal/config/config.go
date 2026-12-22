package config

import "time"

// Configuration ...
type Configuration struct {
	// Enable only after every CP/DP writer has the Provider retirement protocol.
	ProviderRetirementEnabled bool `env:"PROVIDER_RETIREMENT_ENABLED, default=false"`

	Port int `env:"PORT, default=8080" validate:"required"`

	DatabaseName     string `env:"DATABASE_NAME" validate:"required"`
	DatabaseUser     string `env:"DATABASE_USER" validate:"required"`
	DatabasePassword string `env:"DATABASE_PASSWORD" validate:"required"`
	DatabaseHost     string `env:"DATABASE_HOST"`
	DatabasePort     string `env:"DATABASE_PORT"`
	DatabaseSSLMode  string `env:"DATABASE_SSLMODE, default=disable"`

	NatsURL              string `env:"NATS_URL, default=nats://localhost:4222" validate:"required,url"`
	NatsToken            string `env:"NATS_TOKEN"`
	NatsCredentialsFile  string `env:"NATS_CREDENTIALS_FILE"`
	NatsNKeySeedFile     string `env:"NATS_NKEY_SEED_FILE"`
	NatsCAFile           string `env:"NATS_CA_FILE"`
	NatsClientCertFile   string `env:"NATS_CLIENT_CERT_FILE"`
	NatsClientKeyFile    string `env:"NATS_CLIENT_KEY_FILE"`
	NatsTLSServerName    string `env:"NATS_TLS_SERVER_NAME"`
	NatsStreamReplicas   int    `env:"NATS_STREAM_REPLICAS, default=1" validate:"min=1,max=5"`
	NatsBootstrapStreams bool   `env:"NATS_BOOTSTRAP_STREAMS, default=false"`

	// DataPlaneUrl is the api url for the data plane port 8080
	DataPlaneUrl string `env:"DATA_PLANE_URL" validate:"required,url"`

	// IamUrl is the internal url for the platform-orchestrator-iam service
	IamUrl string `env:"IAM_URL" validate:"required,url"`

	ShutdownDelay time.Duration `env:"SHUTDOWN_DELAY, default=10s"`
	OTELEnabled   bool          `env:"OTEL_ENABLE, default=false"`
	LogLevel      string        `env:"LOG_LEVEL, default=INFO"`

	PluginHostEnabled     bool   `env:"PLUGIN_HOST_ENABLED, default=false"`
	PluginSigningKeyFile  string `env:"PLUGIN_SIGNING_KEY_FILE"`
	PluginIssuer          string `env:"PLUGIN_ISSUER, default=stellwerk-control-plane"`
	PluginDevelopmentHTTP bool   `env:"PLUGIN_DEVELOPMENT_HTTP, default=false"`
	PluginCAFile          string `env:"PLUGIN_CA_FILE"`
	// PluginManagerRefreshInterval bounds how stale a replica's plugin read
	// snapshot (discovery, routing, UI) can be.
	PluginManagerRefreshInterval time.Duration `env:"PLUGIN_MANAGER_REFRESH_INTERVAL, default=2s" validate:"min=100ms,max=1m"`
	// Entitlement trust is independent of package, transport and identity keys.
	// Production rejects development issuers even when signatures are valid.
	PluginEntitlementMode      string `env:"PLUGIN_ENTITLEMENT_MODE, default=production" validate:"oneof=production development"`
	PluginEntitlementTrustFile string `env:"PLUGIN_ENTITLEMENT_TRUST_FILE"`
	// PluginEventJournalRetention is the minimum age before an extension
	// resource journal entry that every active consumer acknowledged is pruned.
	PluginEventJournalRetention time.Duration `env:"PLUGIN_EVENT_JOURNAL_RETENTION, default=720h"`
	// PluginDataPlaneInternalHTTP permits only the fixed Core-to-DP origin in
	// an operator-declared trusted cluster network. It never permits HTTP
	// plugin backends or service-user bearer credentials over HTTP.
	PluginDataPlaneInternalHTTP bool `env:"PLUGIN_DATA_PLANE_INTERNAL_HTTP, default=false"`
	// DeploymentAdmissionIdentity is the IAM platform principal the Data
	// Plane authenticates as when it asks Core to admit an ordinary
	// Deployment, one for every organization. Unset, Core refuses every
	// admission callback.
	DeploymentAdmissionIdentity ServiceIdentity `env:"DEPLOYMENT_ADMISSION_IDENTITY"`

	VaultURL  string `env:"VAULT_URL" validate:"url"`
	VaultAuth string `env:"VAULT_AUTH" validate:"required"`
	VaultRole string `env:"VAULT_ROLE"`

	VaultAuthMount string `env:"VAULT_AUTH_MOUNT, default=kubernetes" validate:"required,startsnotwith=/,endsnotwith=/"`
	VaultKVMount   string `env:"VAULT_KV_MOUNT, default=secret"       validate:"required,startsnotwith=/,endsnotwith=/"`
}
