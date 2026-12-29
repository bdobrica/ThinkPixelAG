package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func validEnvironment() map[string]string {
	return map[string]string{
		"THINKPIXELAG_DATABASE_URL":    "postgresql://app:database-secret@db.example/thinkpixelag?sslmode=verify-full",
		"THINKPIXELAG_OIDC_ISSUER_URL": "https://id.example/issuer",
		"THINKPIXELAG_OIDC_AUDIENCE":   "thinkpixelag",
	}
}

func TestLoadDefaultsEnvironmentAndFlagPrecedence(t *testing.T) {
	t.Parallel()
	environment := validEnvironment()
	environment["THINKPIXELAG_HTTP_ADDRESS"] = "127.0.0.1:8081"
	environment["THINKPIXELAG_HTTP_MAX_BODY_BYTES"] = "2048"
	environment["THINKPIXELAG_OPA_TIMEOUT"] = "3s"
	environment["THINKPIXELAG_OPA_DECISION_MAX_TTL"] = "20s"

	environment["THINKPIXELAG_LOG_LEVEL"] = "warn"
	environment["THINKPIXELAG_METRICS_ENABLED"] = "false"
	environment["THINKPIXELAG_TRACE_SAMPLE_RATIO"] = "0.25"
	environment["THINKPIXELAG_DATABASE_MIN_CONNECTIONS"] = "2"
	c, err := load([]string{"--http-address=127.0.0.1:9090", "--http-max-body-bytes=4096", "--http-handler-timeout=10s", "--opa-timeout=4s", "--opa-bundle-max-age=4m", "--log-level=error", "--metrics-enabled=true", "--trace-sample-ratio=0.5", "--database-max-connections=24"}, environment)
	if err != nil {
		t.Fatalf("load() error = %v", err)
	}
	if c.HTTP.Address != "127.0.0.1:9090" {
		t.Errorf("HTTP address = %q, want flag value", c.HTTP.Address)
	}
	if c.OPA.Timeout != 4*time.Second {
		t.Errorf("OPA timeout = %s, want 4s", c.OPA.Timeout)
	}
	if c.OPA.DecisionMaxTTL != 20*time.Second || c.OPA.BundleMaxAge != 4*time.Minute {
		t.Errorf("OPA policy bounds = %#v", c.OPA)
	}
	if c.HTTP.ReadTimeout != 15*time.Second {
		t.Errorf("HTTP read timeout = %s, want default 15s", c.HTTP.ReadTimeout)
	}
	if c.HTTP.MaxBodyBytes != 4096 || c.HTTP.HandlerTimeout != 10*time.Second {
		t.Errorf("HTTP bounds = %d, %s", c.HTTP.MaxBodyBytes, c.HTTP.HandlerTimeout)
	}
	if c.Log.Level != "error" {
		t.Errorf("log level = %q, want flag value", c.Log.Level)
	}
	if !c.Telemetry.MetricsEnabled || c.Telemetry.TraceSampleRatio != 0.5 {
		t.Errorf("telemetry flag precedence failed: %#v", c.Telemetry)
	}
	if got := c.Database.URL.Value(); !strings.Contains(got, "database-secret") {
		t.Errorf("database secret was not loaded")
	}
	if c.Database.MinConnections != 2 || c.Database.MaxConnections != 24 || c.Database.StatementTimeout != 10*time.Second {
		t.Errorf("database pool policy was not loaded: %#v", c.Database)
	}
}

func TestLoadDeploymentFile(t *testing.T) {
	t.Parallel()
	environment := validEnvironment()
	environment[configFileEnv] = filepath.Join(t.TempDir(), "deployment.json")
	environment["THINKPIXELAG_HTTP_HANDLER_TIMEOUT"] = "23s"
	environment["THINKPIXELAG_DATABASE_MAX_CONNECTIONS"] = "15"
	if err := os.WriteFile(environment[configFileEnv], []byte(`{
		"http_handler_timeout": "22s",
		"database_max_connections": 10,
		"database_statement_timeout": "18s",
		"tool_authorization_read_ttl": "25s",
		"metrics_enabled": false
	}`), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := load([]string{"--database-max-connections=20"}, environment)
	if err != nil {
		t.Fatal(err)
	}
	if c.HTTP.HandlerTimeout != 23*time.Second || c.Database.MaxConnections != 20 ||
		c.Database.StatementTimeout != 18*time.Second || c.ToolAuthorizationReadTTL != 25*time.Second ||
		c.Telemetry.MetricsEnabled || c.HTTP.WriteTimeout != 30*time.Second {
		t.Fatalf("deployment settings did not merge with defaults, environment and flags: %v", c)
	}
}

func TestLoadRejectsInvalidDeploymentFile(t *testing.T) {
	t.Parallel()
	for _, file := range []struct {
		content, wantError string
	}{
		{`{"database_url":"sensitive-file-value"}`, "environment-only"},
		{`{"http_hander_timeout":"22s"}`, "unknown"},
		{`{"http_handler_timeout":"22s","http_handler_timeout":"23s"}`, "repeats"},
		{`{"http_handler_timeout":null}`, "string, number, or boolean"},
		{`{"http_handler_timeout":"soon"}`, "Go duration"},
		{`{"tool_authorization_read_ttl":"31s"}`, "read TTL"},
		{`{"http_handler_timeout":"22s"} {}`, "trailing"},
		{`[]`, "JSON object"},
	} {
		t.Run(file.wantError, func(t *testing.T) {
			environment := validEnvironment()
			environment[configFileEnv] = filepath.Join(t.TempDir(), "deployment.json")
			if err := os.WriteFile(environment[configFileEnv], []byte(file.content), 0600); err != nil {
				t.Fatal(err)
			}
			_, err := load(nil, environment)
			if err == nil || !strings.Contains(err.Error(), file.wantError) || strings.Contains(err.Error(), "sensitive-file-value") {
				t.Fatal("wanted a redacted diagnostic containing", file.wantError)
			}
		})
	}
}

func TestLoadOIDCTrustBounds(t *testing.T) {
	t.Parallel()
	environment := validEnvironment()
	environment["THINKPIXELAG_OIDC_ALGORITHMS"] = "RS256,ES256"
	environment["THINKPIXELAG_OIDC_ROLE_MAPPINGS"] = "policy-operators=policy-admin,users=agent-invoker"
	environment["THINKPIXELAG_OIDC_JWKS_MAX_TTL"] = "30m"
	c, err := load([]string{"--oidc-clock-skew=15s", "--oidc-tenant-claim=organization_id"}, environment)
	if err != nil {
		t.Fatal(err)
	}
	if c.OIDC.Algorithms != "RS256,ES256" || c.OIDC.JWKSMaxTTL != 30*time.Minute || c.OIDC.ClockSkew != 15*time.Second || c.OIDC.TenantClaim != "organization_id" {
		t.Fatalf("OIDC config = %#v", c.OIDC)
	}
}

func TestLoadToolAuthorizationReadTTL(t *testing.T) {
	t.Parallel()
	environment := validEnvironment()
	c, err := load(nil, environment)
	if err != nil || c.ToolAuthorizationReadTTL != 5*time.Second {
		t.Fatalf("default read decision TTL = %s, error = %v", c.ToolAuthorizationReadTTL, err)
	}
	environment["THINKPIXELAG_TOOL_AUTHORIZATION_READ_TTL"] = "25s"
	c, err = load(nil, environment)
	if err != nil || c.ToolAuthorizationReadTTL != 25*time.Second {
		t.Fatalf("configured read decision TTL = %s, error = %v", c.ToolAuthorizationReadTTL, err)
	}
	if _, err := load([]string{"--tool-authorization-read-ttl=31s"}, environment); err == nil || !strings.Contains(err.Error(), "tool authorization read TTL") {
		t.Fatalf("out-of-range read decision TTL error = %v", err)
	}
}

func TestValidateRejectsUnsafeOIDCTrustConfiguration(t *testing.T) {
	t.Parallel()
	c := Defaults()
	c.Database.URL = NewSecret("postgres://db.example/service")
	c.OIDC.IssuerURL = "https://id.example"
	c.OIDC.Audience = "api"
	c.OIDC.Algorithms = "RS256,none"
	c.OIDC.TenantClaim = "tenant id"
	c.OIDC.RoleMappings = "admin"
	c.OIDC.JWKSStaleTTL = time.Second
	err := c.Validate()
	if err == nil {
		t.Fatal("Validate accepted unsafe OIDC configuration")
	}
	for _, want := range []string{"OIDC algorithms", "OIDC tenant and roles claims", "OIDC role mappings", "OIDC JWKS TTLs"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error missing %q: %v", want, err)
		}
	}
}

func TestLoadRejectsUnknownAndMalformedInput(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		args    []string
		env     map[string]string
		wantErr string
	}{
		{name: "unknown environment", env: map[string]string{"THINKPIXELAG_DATABASE_URl": "typo"}, wantErr: "unknown environment variable"},
		{name: "malformed duration", env: map[string]string{"THINKPIXELAG_OPA_TIMEOUT": "soon"}, wantErr: "must be a Go duration"},
		{name: "malformed bool", env: map[string]string{"THINKPIXELAG_METRICS_ENABLED": "sometimes"}, wantErr: "must be true or false"},
		{name: "malformed ratio", env: map[string]string{"THINKPIXELAG_TRACE_SAMPLE_RATIO": "many"}, wantErr: "must be a number"},
		{name: "malformed bytes", env: map[string]string{"THINKPIXELAG_HTTP_MAX_BODY_BYTES": "many"}, wantErr: "must be an integer"},
		{name: "malformed connections", env: map[string]string{"THINKPIXELAG_DATABASE_MAX_CONNECTIONS": "many"}, wantErr: "32-bit integer"},
		{name: "unknown flag", args: []string{"--database-url=secret"}, env: validEnvironment(), wantErr: "flag provided but not defined"},
		{name: "positional argument", args: []string{"serve"}, env: validEnvironment(), wantErr: "unexpected positional"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := load(tt.args, tt.env)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("load() error = %v, want containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestValidateRejectsDatabasePoolBounds(t *testing.T) {
	t.Parallel()
	c := Defaults()
	c.Database.URL = NewSecret("postgres://db.example/service")
	c.Database.MinConnections = 5
	c.Database.MaxConnections = 4
	c.Database.StatementTimeout = 0
	c.OIDC.IssuerURL = "https://id.example/issuer"
	c.OIDC.Audience = "thinkpixelag"
	err := c.Validate()
	if err == nil || !strings.Contains(err.Error(), "database connections") || !strings.Contains(err.Error(), "database statement timeout") {
		t.Fatalf("Validate() error = %v, want database pool failures", err)
	}
}

func TestValidateAggregatesProblems(t *testing.T) {
	t.Parallel()
	c := Defaults()
	c.Environment = "staging"
	c.HTTP.Address = "not-an-address"
	c.OPA.Timeout = 0
	c.OPA.DecisionPath = "relative?query=yes"
	c.OIDC.Audience = " audience\t"

	err := c.Validate()
	var validationErr *ValidationError
	if !errors.As(err, &validationErr) {
		t.Fatalf("Validate() error = %T %v, want *ValidationError", err, err)
	}
	if len(validationErr.Problems) < 6 {
		t.Fatalf("Validate() returned %d problems, want aggregated failures: %v", len(validationErr.Problems), validationErr.Problems)
	}
	for _, want := range []string{"database URL is required", "environment must", "http address", "OIDC audience", "OIDC issuer", "opa timeout"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("Validate() error missing %q: %v", want, err)
		}
	}
}

func TestValidateRejectsNamedPort(t *testing.T) {
	t.Parallel()
	c := Defaults()
	c.HTTP.Address = ":http"
	c.Database.URL = NewSecret("postgres://db.example/service")
	c.OIDC.IssuerURL = "https://id.example/issuer"
	c.OIDC.Audience = "thinkpixelag"

	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "port must be a number") {
		t.Fatalf("Validate() error = %v, want numeric port failure", err)
	}
}

func TestValidateRejectsLogLevel(t *testing.T) {
	t.Parallel()
	c := Defaults()
	c.Log.Level = "verbose"
	c.Database.URL = NewSecret("postgres://db.example/service")
	c.OIDC.IssuerURL = "https://id.example/issuer"
	c.OIDC.Audience = "thinkpixelag"

	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "log level") {
		t.Fatalf("Validate() error = %v, want log level failure", err)
	}
}

func TestValidateRejectsTelemetrySettings(t *testing.T) {
	t.Parallel()
	c := Defaults()
	c.Database.URL = NewSecret("postgres://db.example/service")
	c.OIDC.IssuerURL = "https://id.example/issuer"
	c.OIDC.Audience = "thinkpixelag"
	c.Telemetry.TracingMode = "console"
	c.Telemetry.ServiceName = " service\t"
	c.Telemetry.TraceSampleRatio = 2
	c.Telemetry.TraceExportTimeout = 0

	err := c.Validate()
	if err == nil {
		t.Fatal("Validate() error = nil, want telemetry failures")
	}
	for _, want := range []string{"tracing mode", "service name", "trace sample ratio", "trace export timeout"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("Validate() error missing %q: %v", want, err)
		}
	}
}

func TestValidateRejectsInsecureProductionOTLP(t *testing.T) {
	t.Parallel()
	c := Defaults()
	c.Environment = EnvironmentProduction
	c.Database.URL = NewSecret("postgres://db.example/service")
	c.OIDC.IssuerURL = "https://id.example/issuer"
	c.OIDC.Audience = "thinkpixelag"
	c.Telemetry.TracingMode = "otlp"
	c.Telemetry.OTLPEndpoint = "http://collector.example:4318"

	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "OTLP endpoint") {
		t.Fatalf("Validate() error = %v, want insecure OTLP failure", err)
	}
}

func TestValidateProductionTransport(t *testing.T) {
	t.Parallel()
	c := Defaults()
	c.Environment = EnvironmentProduction
	c.Database.URL = NewSecret("postgres://app:secret@db.example/thinkpixelag")
	c.OPA.URL = "http://opa.example"
	c.Valkey.URL = NewSecret("redis://cache.example:6379")
	c.Valkey.CacheIntegrityKey = NewSecret("0123456789abcdef0123456789abcdef")
	c.OIDC.IssuerURL = "http://id.example/issuer"
	c.OIDC.Audience = "thinkpixelag"

	err := c.Validate()
	if err == nil {
		t.Fatal("Validate() error = nil, want insecure transport failures")
	}
	for _, want := range []string{"OPA URL", "Valkey URL", "OIDC issuer URL"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("Validate() error missing %q: %v", want, err)
		}
	}
}

func TestSigningConfigurationRequiresManagedProductionKey(t *testing.T) {
	t.Parallel()
	c := Defaults()
	c.Database.URL = NewSecret("postgres://db.example/service")
	c.OIDC.IssuerURL = "https://id.example/issuer"
	c.OIDC.Audience = "thinkpixelag"
	c.Environment = EnvironmentProduction
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "production requires a kms or hsm provider") {
		t.Fatalf("Validate() error = %v, want managed signing provider failure", err)
	}
	c.Signing = SigningConfig{Provider: "kms", KeyID: "arn:example:kms:key/policy", Algorithm: "ECDSA_SHA256"}
	if err := c.Validate(); err != nil {
		t.Fatalf("valid managed signing configuration: %v", err)
	}
}

func TestLoadManagedSigningReference(t *testing.T) {
	t.Parallel()
	environment := validEnvironment()
	environment["THINKPIXELAG_ENVIRONMENT"] = "production"
	environment["THINKPIXELAG_SIGNING_PROVIDER"] = "hsm"
	environment["THINKPIXELAG_SIGNING_KEY_ID"] = "pkcs11:object=policy-signing-key"
	environment["THINKPIXELAG_SIGNING_ALGORITHM"] = "RSA_PSS_SHA256"
	c, err := load(nil, environment)
	if err != nil {
		t.Fatal(err)
	}
	if c.Signing.Provider != "hsm" || c.Signing.KeyID != "pkcs11:object=policy-signing-key" || c.Signing.Algorithm != "RSA_PSS_SHA256" {
		t.Fatalf("signing config = %#v", c.Signing)
	}
}

func TestSigningConfigurationRejectsPrivateKeyAndFileInputs(t *testing.T) {
	t.Parallel()
	base := validEnvironment()
	base["THINKPIXELAG_SIGNING_PROVIDER"] = "kms"
	base["THINKPIXELAG_SIGNING_KEY_ID"] = "/secrets/private.pem"
	if _, err := load(nil, base); err == nil || !strings.Contains(err.Error(), "file references") {
		t.Fatalf("load() error = %v, want file-key rejection", err)
	}
	delete(base, "THINKPIXELAG_SIGNING_KEY_ID")
	base["THINKPIXELAG_SIGNING_PRIVATE_KEY_FILE"] = "/secrets/private.pem"
	if _, err := load(nil, base); err == nil || !strings.Contains(err.Error(), "unknown environment variable") {
		t.Fatalf("load() error = %v, want unknown private-key setting", err)
	}
}

func TestEvidenceSinkConfigurationAndRedaction(t *testing.T) {
	c := Defaults()
	c.Database.URL = NewSecret("postgres://db.example/service")
	c.OIDC.IssuerURL = "https://id.example/issuer"
	c.OIDC.Audience = "thinkpixelag"
	c.Evidence = EvidenceConfig{SinkID: "independent-compliance", Endpoint: "https://evidence.example/v1/events", BearerToken: NewSecret("sink-secret"), Timeout: time.Second, RetryInterval: time.Second, MaxResponseBytes: 4096}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	if rendered := c.String(); strings.Contains(rendered, "sink-secret") || !strings.Contains(rendered, `"bearer_token_configured":true`) {
		t.Fatalf("unsafe evidence configuration: %s", rendered)
	}
	c.Evidence.Endpoint = "http://evidence.example/v1/events"
	if err := c.Validate(); err == nil {
		t.Fatal("plaintext evidence sink accepted")
	}
}

func TestSecretSafeRendering(t *testing.T) {
	t.Parallel()
	c := Defaults()
	c.Database.URL = NewSecret("postgres://user:database-password@db.example/service")
	c.OPA.BearerToken = NewSecret("opa-bearer-token")
	c.Valkey.URL = NewSecret("rediss://:valkey-password@cache.example")
	c.Valkey.CacheIntegrityKey = NewSecret("cache-hmac-secret-0123456789abcdef")
	c.OIDC.IssuerURL = "https://id.example/issuer"
	c.OIDC.Audience = "thinkpixelag"

	jsonValue, err := json.Marshal(c)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}
	renderings := []string{
		c.String(),
		fmt.Sprintf("%v", c),
		fmt.Sprintf("%+v", c),
		fmt.Sprintf("%#v", c),
		string(jsonValue),
		fmt.Sprintf("%v %+v %#v", c.Database.URL, c.OPA.BearerToken, c.Valkey.URL),
	}
	for _, rendering := range renderings {
		for _, secret := range []string{"database-password", "opa-bearer-token", "valkey-password", "cache-hmac-secret"} {
			if strings.Contains(rendering, secret) {
				t.Fatalf("rendering leaked %q: %s", secret, rendering)
			}
		}
	}
	if !strings.Contains(c.String(), `"url_configured":true`) || !strings.Contains(c.String(), `"bearer_token_configured":true`) {
		t.Errorf("safe rendering does not report secret presence: %s", c.String())
	}
}

func TestValidateURLs(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		mutate  func(*Config)
		wantErr string
	}{
		{name: "database scheme", mutate: func(c *Config) { c.Database.URL = NewSecret("mysql://db.example/service") }, wantErr: "database URL"},
		{name: "OPA credentials", mutate: func(c *Config) { c.OPA.URL = "https://user:secret@opa.example" }, wantErr: "OPA URL"},
		{name: "OPA query", mutate: func(c *Config) { c.OPA.URL = "https://opa.example?token=secret" }, wantErr: "OPA URL"},
		{name: "Valkey scheme", mutate: func(c *Config) { c.Valkey.URL = NewSecret("https://cache.example") }, wantErr: "Valkey URL"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c := Defaults()
			c.Database.URL = NewSecret("postgres://db.example/service")
			c.OIDC.IssuerURL = "https://id.example/issuer"
			c.OIDC.Audience = "thinkpixelag"
			tt.mutate(&c)
			if err := c.Validate(); err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("Validate() error = %v, want containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestValidateValkeyCacheIntegrityKey(t *testing.T) {
	t.Parallel()
	c := Defaults()
	c.Database.URL = NewSecret("postgres://db.example/service")
	c.OIDC.IssuerURL = "https://id.example/issuer"
	c.OIDC.Audience = "thinkpixelag"
	c.Valkey.URL = NewSecret("redis://127.0.0.1:6379")
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "Valkey cache HMAC key") {
		t.Fatalf("Validate() error = %v, want cache HMAC failure", err)
	}
	c.Valkey.URL = Secret{}
	c.Valkey.CacheIntegrityKey = NewSecret("0123456789abcdef0123456789abcdef")
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "requires a Valkey URL") {
		t.Fatalf("Validate() error = %v, want orphan cache HMAC failure", err)
	}
}

func TestRuntimeCursorKeyRequiresPairedConfiguration(t *testing.T) {
	for _, tc := range []struct {
		name, file, key string
		valid           bool
	}{
		{"disabled", "", "", true},
		{"missing key", "runtime.json", "", false},
		{"short key", "runtime.json", strings.Repeat("x", 31), false},
		{"orphan key", "", strings.Repeat("x", 32), false},
		{"enabled", "runtime.json", strings.Repeat("x", 32), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := validEnvironment()
			env["THINKPIXELAG_RUNTIME_FILE"] = tc.file
			env["THINKPIXELAG_CURSOR_HMAC_KEY"] = tc.key
			c, err := load(nil, env)
			if (err == nil) != tc.valid {
				t.Fatalf("configuration acceptance=%v, want %v", err == nil, tc.valid)
			}
			if err == nil && (c.RuntimeFile != tc.file || c.CursorKey.Value() != tc.key) {
				t.Fatal("runtime settings were not loaded")
			}
		})
	}
}

func TestLoadInlineRuntimeSettingsFromEnvAndConfigFile(t *testing.T) {
	t.Parallel()
	key := strings.Repeat("k", 32)

	// Pure environment variable configuration (no runtime file, no deployment file).
	env := validEnvironment()
	env["THINKPIXELAG_CURSOR_HMAC_KEY"] = key
	env["THINKPIXELAG_RUNTIME_POLICY_CHANNEL"] = "stable"
	env["THINKPIXELAG_RUNTIME_AUTHORITY_CONSTRAINTS"] = `{"max_execution_time_seconds":300,"max_tool_calls":2}`
	env["THINKPIXELAG_RUNTIME_TRUSTED_ADDRESS"] = ":8443"
	env["THINKPIXELAG_RUNTIME_TLS_CERTIFICATE"] = "/tls/server.crt"
	env["THINKPIXELAG_RUNTIME_TLS_KEY"] = "/tls/server.key"
	env["THINKPIXELAG_RUNTIME_CLIENT_CA"] = "/tls/ca.crt"
	env["THINKPIXELAG_RUNTIME_WORKLOAD_BINDINGS"] = "/etc/thinkpixelag/bindings.json"
	env["THINKPIXELAG_RUNTIME_LOCAL_POLICY_KEY"] = "/keys/local.seed"
	env["THINKPIXELAG_RUNTIME_ROLE_MAPPINGS_MODE"] = "api"
	env["THINKPIXELAG_RUNTIME_INTEGRATIONS_MODE"] = "api"
	env["THINKPIXELAG_RUNTIME_OPA_ALLOWED_ORIGINS"] = "http://127.0.0.1:8181,https://opa.example"
	env["THINKPIXELAG_RUNTIME_OPA_SECRET_FILES"] = "primary=/secrets/opa.token"

	c, err := load(nil, env)
	if err != nil {
		t.Fatalf("inline env runtime load() error = %v", err)
	}
	if !c.RuntimeEnabled() || c.Runtime.PolicyChannel != "stable" || len(c.Runtime.OPAAllowedOrigins) != 2 || c.Runtime.OPASecretFiles["primary"] != "/secrets/opa.token" {
		t.Fatalf("inline env runtime config = %#v", c.Runtime)
	}

	// Single JSON deployment file configuration selected via --config-file flag.
	cfgPath := filepath.Join(t.TempDir(), "deployment.json")
	if err := os.WriteFile(cfgPath, []byte(`{
		"runtime_policy_channel": "canary",
		"runtime_authority_constraints": {"max_execution_time_seconds": 600, "max_llm_tokens": 5000},
		"runtime_opa_allowed_origins": ["http://127.0.0.1:8181"],
		"runtime_opa_secret_files": {"primary": "/secrets/opa.token"},
		"opa_max_connections": 64,
		"operational_metrics_interval": "30s",
		"evidence_retry_interval": "2s",
		"idempotency_lease": "2m",
		"idempotency_ttl": "12h",
		"stream_heartbeat_interval": "20s",
		"stream_poll_interval": "500ms",
		"stream_write_timeout": "10s",
		"stream_max_events": 50000,
		"revocation_cursor_retention": "12h"
	}`), 0600); err != nil {
		t.Fatal(err)
	}
	fileEnv := validEnvironment()
	fileEnv["THINKPIXELAG_CURSOR_HMAC_KEY"] = key
	fc, err := load([]string{"--config-file=" + cfgPath, "--opa-max-connections=48"}, fileEnv)
	if err != nil {
		t.Fatalf("single-file config load() error = %v", err)
	}
	if fc.Runtime.PolicyChannel != "canary" || fc.OPA.MaxConnections != 48 ||
		fc.Telemetry.OperationalMetricsInterval != 30*time.Second ||
		fc.Evidence.RetryInterval != 2*time.Second ||
		fc.Operations.IdempotencyLease != 2*time.Minute ||
		fc.Operations.IdempotencyTTL != 12*time.Hour ||
		fc.Operations.StreamHeartbeatInterval != 20*time.Second ||
		fc.Operations.StreamPollInterval != 500*time.Millisecond ||
		fc.Operations.StreamWriteTimeout != 10*time.Second ||
		fc.Operations.StreamMaxEvents != 50000 ||
		fc.Operations.RevocationCursorRetention != 12*time.Hour {
		t.Fatalf("single-file config did not apply: %v", fc)
	}

	// Production rejects local policy key even when configured inline.
	prodEnv := validEnvironment()
	prodEnv["THINKPIXELAG_ENVIRONMENT"] = "production"
	prodEnv["THINKPIXELAG_OPA_URL"] = "https://opa.example"
	prodEnv["THINKPIXELAG_SIGNING_PROVIDER"] = "kms"
	prodEnv["THINKPIXELAG_SIGNING_KEY_ID"] = "arn:example:kms:key/policy"
	prodEnv["THINKPIXELAG_CURSOR_HMAC_KEY"] = key
	prodEnv["THINKPIXELAG_RUNTIME_POLICY_CHANNEL"] = "stable"
	prodEnv["THINKPIXELAG_RUNTIME_AUTHORITY_CONSTRAINTS"] = `{"max_llm_tokens":1000}`
	prodEnv["THINKPIXELAG_RUNTIME_LOCAL_POLICY_KEY"] = "/keys/local.seed"
	if _, err := load(nil, prodEnv); err == nil || !strings.Contains(err.Error(), "forbidden in production") {
		t.Fatalf("expected production rejection for local policy key, got %v", err)
	}
}

func TestValidateRejectsOutOfRangeOperationalSettings(t *testing.T) {
	t.Parallel()
	c := Defaults()
	c.Database.URL = NewSecret("postgres://db.example/service")
	c.OIDC.IssuerURL = "https://id.example/issuer"
	c.OIDC.Audience = "thinkpixelag"
	c.OPA.MaxConnections = 0
	c.Telemetry.OperationalMetricsInterval = 500 * time.Millisecond
	c.Evidence.RetryInterval = 50 * time.Millisecond
	c.Operations.IdempotencyLease = 500 * time.Millisecond
	c.Operations.IdempotencyTTL = 10 * time.Second
	c.Operations.StreamHeartbeatInterval = 500 * time.Millisecond
	c.Operations.StreamPollInterval = 2 * time.Minute
	c.Operations.StreamWriteTimeout = 50 * time.Millisecond
	c.Operations.StreamMaxEvents = 0
	c.Operations.RevocationCursorRetention = 10 * time.Second

	err := c.Validate()
	if err == nil {
		t.Fatal("Validate accepted out-of-range operational settings")
	}
	for _, want := range []string{
		"OPA max connections",
		"operational metrics interval",
		"evidence retry interval",
		"idempotency lease",
		"idempotency TTL",
		"stream heartbeat interval",
		"stream poll interval",
		"stream write timeout",
		"stream max events",
		"revocation cursor retention",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error missing %q: %v", want, err)
		}
	}
}
