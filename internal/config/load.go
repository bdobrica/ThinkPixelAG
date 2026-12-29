package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	envPrefix     = "THINKPIXELAG_"
	configFileEnv = envPrefix + "CONFIG_FILE"
)

var publicSettings = map[string]func(*Config, string) error{
	"THINKPIXELAG_RUNTIME_FILE":                      setString(func(c *Config) *string { return &c.RuntimeFile }),
	"THINKPIXELAG_RUNTIME_POLICY_CHANNEL":            setString(func(c *Config) *string { return &c.Runtime.PolicyChannel }),
	"THINKPIXELAG_RUNTIME_AUTHORITY_CONSTRAINTS":     setAuthorityConstraints,
	"THINKPIXELAG_RUNTIME_TRUSTED_ADDRESS":           setString(func(c *Config) *string { return &c.Runtime.TrustedAddress }),
	"THINKPIXELAG_RUNTIME_TLS_CERTIFICATE":           setString(func(c *Config) *string { return &c.Runtime.TLSCertificate }),
	"THINKPIXELAG_RUNTIME_TLS_KEY":                   setString(func(c *Config) *string { return &c.Runtime.TLSKey }),
	"THINKPIXELAG_RUNTIME_CLIENT_CA":                 setString(func(c *Config) *string { return &c.Runtime.ClientCA }),
	"THINKPIXELAG_RUNTIME_WORKLOAD_BINDINGS":         setString(func(c *Config) *string { return &c.Runtime.WorkloadBindings }),
	"THINKPIXELAG_RUNTIME_LOCAL_POLICY_KEY":          setString(func(c *Config) *string { return &c.Runtime.LocalPolicyKey }),
	"THINKPIXELAG_RUNTIME_ROLE_MAPPINGS_MODE":        setString(func(c *Config) *string { return &c.Runtime.RoleMappingsMode }),
	"THINKPIXELAG_RUNTIME_INTEGRATIONS_MODE":         setString(func(c *Config) *string { return &c.Runtime.IntegrationsMode }),
	"THINKPIXELAG_RUNTIME_OPA_ALLOWED_ORIGINS":       setStringList(func(c *Config) *[]string { return &c.Runtime.OPAAllowedOrigins }),
	"THINKPIXELAG_RUNTIME_OPA_SECRET_FILES":          setStringMap(func(c *Config) *map[string]string { return &c.Runtime.OPASecretFiles }),
	"THINKPIXELAG_ENVIRONMENT":                       setEnvironment,
	"THINKPIXELAG_TOOL_AUTHORIZATION_READ_TTL":       setDuration(func(c *Config) *time.Duration { return &c.ToolAuthorizationReadTTL }),
	"THINKPIXELAG_HTTP_ADDRESS":                      setString(func(c *Config) *string { return &c.HTTP.Address }),
	"THINKPIXELAG_HTTP_MAX_HEADER_BYTES":             setInt(func(c *Config) *int { return &c.HTTP.MaxHeaderBytes }),
	"THINKPIXELAG_HTTP_MAX_BODY_BYTES":               setInt64(func(c *Config) *int64 { return &c.HTTP.MaxBodyBytes }),
	"THINKPIXELAG_HTTP_READ_HEADER_TIMEOUT":          setDuration(func(c *Config) *time.Duration { return &c.HTTP.ReadHeaderTimeout }),
	"THINKPIXELAG_HTTP_READ_TIMEOUT":                 setDuration(func(c *Config) *time.Duration { return &c.HTTP.ReadTimeout }),
	"THINKPIXELAG_HTTP_HANDLER_TIMEOUT":              setDuration(func(c *Config) *time.Duration { return &c.HTTP.HandlerTimeout }),
	"THINKPIXELAG_HTTP_WRITE_TIMEOUT":                setDuration(func(c *Config) *time.Duration { return &c.HTTP.WriteTimeout }),
	"THINKPIXELAG_HTTP_IDLE_TIMEOUT":                 setDuration(func(c *Config) *time.Duration { return &c.HTTP.IdleTimeout }),
	"THINKPIXELAG_HTTP_SHUTDOWN_TIMEOUT":             setDuration(func(c *Config) *time.Duration { return &c.HTTP.ShutdownTimeout }),
	"THINKPIXELAG_DATABASE_CONNECT_TIMEOUT":          setDuration(func(c *Config) *time.Duration { return &c.Database.ConnectTimeout }),
	"THINKPIXELAG_DATABASE_HEALTH_TIMEOUT":           setDuration(func(c *Config) *time.Duration { return &c.Database.HealthTimeout }),
	"THINKPIXELAG_DATABASE_STATEMENT_TIMEOUT":        setDuration(func(c *Config) *time.Duration { return &c.Database.StatementTimeout }),
	"THINKPIXELAG_DATABASE_LOCK_TIMEOUT":             setDuration(func(c *Config) *time.Duration { return &c.Database.LockTimeout }),
	"THINKPIXELAG_DATABASE_MAX_CONNECTION_LIFETIME":  setDuration(func(c *Config) *time.Duration { return &c.Database.MaxConnectionLifetime }),
	"THINKPIXELAG_DATABASE_MAX_CONNECTION_IDLE_TIME": setDuration(func(c *Config) *time.Duration { return &c.Database.MaxConnectionIdleTime }),
	"THINKPIXELAG_DATABASE_MIN_CONNECTIONS":          setInt32(func(c *Config) *int32 { return &c.Database.MinConnections }),
	"THINKPIXELAG_DATABASE_MAX_CONNECTIONS":          setInt32(func(c *Config) *int32 { return &c.Database.MaxConnections }),
	"THINKPIXELAG_LOG_LEVEL":                         setString(func(c *Config) *string { return &c.Log.Level }),
	"THINKPIXELAG_OPA_URL":                           setString(func(c *Config) *string { return &c.OPA.URL }),
	"THINKPIXELAG_OPA_DECISION_PATH":                 setString(func(c *Config) *string { return &c.OPA.DecisionPath }),
	"THINKPIXELAG_OPA_TIMEOUT":                       setDuration(func(c *Config) *time.Duration { return &c.OPA.Timeout }),
	"THINKPIXELAG_OPA_DECISION_MAX_TTL":              setDuration(func(c *Config) *time.Duration { return &c.OPA.DecisionMaxTTL }),
	"THINKPIXELAG_OPA_BUNDLE_MAX_AGE":                setDuration(func(c *Config) *time.Duration { return &c.OPA.BundleMaxAge }),
	"THINKPIXELAG_OPA_MAX_CONNECTIONS":               setInt(func(c *Config) *int { return &c.OPA.MaxConnections }),
	"THINKPIXELAG_METRICS_ENABLED":                   setBool(func(c *Config) *bool { return &c.Telemetry.MetricsEnabled }),
	"THINKPIXELAG_OPERATIONAL_METRICS_INTERVAL":      setDuration(func(c *Config) *time.Duration { return &c.Telemetry.OperationalMetricsInterval }),
	"THINKPIXELAG_TRACING_MODE":                      setString(func(c *Config) *string { return &c.Telemetry.TracingMode }),
	"THINKPIXELAG_SERVICE_NAME":                      setString(func(c *Config) *string { return &c.Telemetry.ServiceName }),
	"THINKPIXELAG_OTLP_ENDPOINT":                     setString(func(c *Config) *string { return &c.Telemetry.OTLPEndpoint }),
	"THINKPIXELAG_TRACE_SAMPLE_RATIO":                setFloat64(func(c *Config) *float64 { return &c.Telemetry.TraceSampleRatio }),
	"THINKPIXELAG_TRACE_EXPORT_TIMEOUT":              setDuration(func(c *Config) *time.Duration { return &c.Telemetry.TraceExportTimeout }),
	"THINKPIXELAG_TRACE_BATCH_TIMEOUT":               setDuration(func(c *Config) *time.Duration { return &c.Telemetry.TraceBatchTimeout }),
	"THINKPIXELAG_VALKEY_TIMEOUT":                    setDuration(func(c *Config) *time.Duration { return &c.Valkey.Timeout }),
	"THINKPIXELAG_OIDC_ISSUER_URL":                   setString(func(c *Config) *string { return &c.OIDC.IssuerURL }),
	"THINKPIXELAG_OIDC_AUDIENCE":                     setString(func(c *Config) *string { return &c.OIDC.Audience }),
	"THINKPIXELAG_OIDC_ALGORITHMS":                   setString(func(c *Config) *string { return &c.OIDC.Algorithms }),
	"THINKPIXELAG_OIDC_TENANT_CLAIM":                 setString(func(c *Config) *string { return &c.OIDC.TenantClaim }),
	"THINKPIXELAG_OIDC_ROLES_CLAIM":                  setString(func(c *Config) *string { return &c.OIDC.RolesClaim }),
	"THINKPIXELAG_OIDC_ROLE_MAPPINGS":                setString(func(c *Config) *string { return &c.OIDC.RoleMappings }),
	"THINKPIXELAG_OIDC_DISCOVERY_TIMEOUT":            setDuration(func(c *Config) *time.Duration { return &c.OIDC.DiscoveryTimeout }),
	"THINKPIXELAG_OIDC_JWKS_MIN_TTL":                 setDuration(func(c *Config) *time.Duration { return &c.OIDC.JWKSMinTTL }),
	"THINKPIXELAG_OIDC_JWKS_MAX_TTL":                 setDuration(func(c *Config) *time.Duration { return &c.OIDC.JWKSMaxTTL }),
	"THINKPIXELAG_OIDC_JWKS_STALE_TTL":               setDuration(func(c *Config) *time.Duration { return &c.OIDC.JWKSStaleTTL }),
	"THINKPIXELAG_OIDC_CLOCK_SKEW":                   setDuration(func(c *Config) *time.Duration { return &c.OIDC.ClockSkew }),
	"THINKPIXELAG_OIDC_MAX_TOKEN_AGE":                setDuration(func(c *Config) *time.Duration { return &c.OIDC.MaxTokenAge }),
	"THINKPIXELAG_SIGNING_PROVIDER":                  setString(func(c *Config) *string { return &c.Signing.Provider }),
	"THINKPIXELAG_SIGNING_KEY_ID":                    setString(func(c *Config) *string { return &c.Signing.KeyID }),
	"THINKPIXELAG_SIGNING_ALGORITHM":                 setString(func(c *Config) *string { return &c.Signing.Algorithm }),
	"THINKPIXELAG_EVIDENCE_SINK_ID":                  setString(func(c *Config) *string { return &c.Evidence.SinkID }),
	"THINKPIXELAG_EVIDENCE_ENDPOINT":                 setString(func(c *Config) *string { return &c.Evidence.Endpoint }),
	"THINKPIXELAG_EVIDENCE_TIMEOUT":                  setDuration(func(c *Config) *time.Duration { return &c.Evidence.Timeout }),
	"THINKPIXELAG_EVIDENCE_RETRY_INTERVAL":           setDuration(func(c *Config) *time.Duration { return &c.Evidence.RetryInterval }),
	"THINKPIXELAG_EVIDENCE_MAX_RESPONSE_BYTES":       setInt64(func(c *Config) *int64 { return &c.Evidence.MaxResponseBytes }),
	"THINKPIXELAG_IDEMPOTENCY_LEASE":                 setDuration(func(c *Config) *time.Duration { return &c.Operations.IdempotencyLease }),
	"THINKPIXELAG_IDEMPOTENCY_TTL":                   setDuration(func(c *Config) *time.Duration { return &c.Operations.IdempotencyTTL }),
	"THINKPIXELAG_STREAM_HEARTBEAT_INTERVAL":         setDuration(func(c *Config) *time.Duration { return &c.Operations.StreamHeartbeatInterval }),
	"THINKPIXELAG_STREAM_POLL_INTERVAL":              setDuration(func(c *Config) *time.Duration { return &c.Operations.StreamPollInterval }),
	"THINKPIXELAG_STREAM_WRITE_TIMEOUT":              setDuration(func(c *Config) *time.Duration { return &c.Operations.StreamWriteTimeout }),
	"THINKPIXELAG_STREAM_MAX_EVENTS":                 setInt(func(c *Config) *int { return &c.Operations.StreamMaxEvents }),
	"THINKPIXELAG_REVOCATION_CURSOR_RETENTION":       setDuration(func(c *Config) *time.Duration { return &c.Operations.RevocationCursorRetention }),
}

var secretSettings = map[string]func(*Config, string) error{
	"THINKPIXELAG_CURSOR_HMAC_KEY":       setSecret(func(c *Config) *Secret { return &c.CursorKey }),
	"THINKPIXELAG_DATABASE_URL":          setSecret(func(c *Config) *Secret { return &c.Database.URL }),
	"THINKPIXELAG_OPA_BEARER_TOKEN":      setSecret(func(c *Config) *Secret { return &c.OPA.BearerToken }),
	"THINKPIXELAG_VALKEY_URL":            setSecret(func(c *Config) *Secret { return &c.Valkey.URL }),
	"THINKPIXELAG_VALKEY_CACHE_HMAC_KEY": setSecret(func(c *Config) *Secret { return &c.Valkey.CacheIntegrityKey }),
	"THINKPIXELAG_EVIDENCE_BEARER_TOKEN": setSecret(func(c *Config) *Secret { return &c.Evidence.BearerToken }),
}

// Load applies defaults, the optional deployment file, environment, and flags
// in that order, then validates the effective configuration.
func Load(args []string) (Config, error) {
	return load(args, environmentMap(os.Environ()))
}

func load(args []string, environment map[string]string) (Config, error) {
	c := Defaults()
	configPath, hasConfigPath := environment[configFileEnv]
	if flagPath, ok := extractConfigFileFlag(args); ok {
		configPath, hasConfigPath = flagPath, true
	}
	if hasConfigPath {
		if err := applyFile(&c, configPath); err != nil {
			return Config{}, err
		}
	}
	if err := applyEnvironment(&c, environment); err != nil {
		return Config{}, err
	}
	if err := applyFlags(&c, args); err != nil {
		return Config{}, err
	}
	if err := c.Validate(); err != nil {
		return Config{}, err
	}
	return c, nil
}

func extractConfigFileFlag(args []string) (string, bool) {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			break
		}
		if arg == "--config-file" || arg == "-config-file" {
			if i+1 < len(args) {
				return args[i+1], true
			}
			return "", false
		}
		if value, ok := strings.CutPrefix(arg, "--config-file="); ok {
			return value, true
		}
		if value, ok := strings.CutPrefix(arg, "-config-file="); ok {
			return value, true
		}
	}
	return "", false
}

func environmentMap(entries []string) map[string]string {
	result := make(map[string]string)
	for _, entry := range entries {
		name, value, ok := strings.Cut(entry, "=")
		if ok {
			result[name] = value
		}
	}
	return result
}

func applyEnvironment(c *Config, environment map[string]string) error {
	var problems []string
	for name, value := range environment {
		if name == configFileEnv {
			continue
		}
		setter := publicSettings[name]
		if setter == nil {
			setter = secretSettings[name]
		}
		if setter == nil {
			if strings.HasPrefix(name, envPrefix) {
				problems = append(problems, fmt.Sprintf("unknown environment variable %s", name))
			}
			continue
		}
		if err := setter(c, value); err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", name, err))
		}
	}
	if len(problems) != 0 {
		return newValidationError(problems)
	}
	return nil
}

func applyFlags(c *Config, args []string) error {
	fs := flag.NewFlagSet("thinkpixelag", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	var configFileFlag string
	fs.StringVar(&configFileFlag, "config-file", "", "optional JSON deployment configuration file")
	fs.StringVar(&c.RuntimeFile, "runtime-file", c.RuntimeFile, "optional governed runtime JSON configuration file")
	fs.StringVar(&c.Runtime.PolicyChannel, "runtime-policy-channel", c.Runtime.PolicyChannel, "governed runtime policy channel")
	fs.Var(funcValue(func(v string) error { return setAuthorityConstraints(c, v) }), "runtime-authority-constraints", "governed runtime admission ceilings as JSON object")
	fs.StringVar(&c.Runtime.TrustedAddress, "runtime-trusted-address", c.Runtime.TrustedAddress, "trusted mTLS listen address")
	fs.StringVar(&c.Runtime.TLSCertificate, "runtime-tls-certificate", c.Runtime.TLSCertificate, "trusted listener TLS certificate file")
	fs.StringVar(&c.Runtime.TLSKey, "runtime-tls-key", c.Runtime.TLSKey, "trusted listener TLS private key file")
	fs.StringVar(&c.Runtime.ClientCA, "runtime-client-ca", c.Runtime.ClientCA, "trusted listener client CA bundle file")
	fs.StringVar(&c.Runtime.WorkloadBindings, "runtime-workload-bindings", c.Runtime.WorkloadBindings, "trusted listener workload identity bindings file")
	fs.StringVar(&c.Runtime.LocalPolicyKey, "runtime-local-policy-key", c.Runtime.LocalPolicyKey, "local-development Ed25519 signing seed file")
	fs.StringVar(&c.Runtime.RoleMappingsMode, "runtime-role-mappings-mode", c.Runtime.RoleMappingsMode, "role mappings ownership mode: file or api")
	fs.StringVar(&c.Runtime.IntegrationsMode, "runtime-integrations-mode", c.Runtime.IntegrationsMode, "OPA integrations ownership mode: file or api")
	fs.Var(funcValue(func(v string) error {
		return setStringList(func(cfg *Config) *[]string { return &cfg.Runtime.OPAAllowedOrigins })(c, v)
	}), "runtime-opa-allowed-origins", "allowed OPA origins as comma-separated list or JSON array")
	fs.Var(funcValue(func(v string) error {
		return setStringMap(func(cfg *Config) *map[string]string { return &cfg.Runtime.OPASecretFiles })(c, v)
	}), "runtime-opa-secret-files", "OPA secret alias-to-file mappings as JSON object or alias=path pairs")
	fs.Var((*environmentValue)(&c.Environment), "environment", "deployment posture: local, test, or production")
	fs.StringVar(&c.HTTP.Address, "http-address", c.HTTP.Address, "HTTP listen address")
	fs.IntVar(&c.HTTP.MaxHeaderBytes, "http-max-header-bytes", c.HTTP.MaxHeaderBytes, "maximum HTTP request header bytes")
	fs.Int64Var(&c.HTTP.MaxBodyBytes, "http-max-body-bytes", c.HTTP.MaxBodyBytes, "maximum HTTP request body bytes")
	fs.DurationVar(&c.HTTP.ReadHeaderTimeout, "http-read-header-timeout", c.HTTP.ReadHeaderTimeout, "HTTP header read timeout")
	fs.DurationVar(&c.HTTP.ReadTimeout, "http-read-timeout", c.HTTP.ReadTimeout, "HTTP request read timeout")
	fs.DurationVar(&c.HTTP.HandlerTimeout, "http-handler-timeout", c.HTTP.HandlerTimeout, "HTTP handler deadline")
	fs.DurationVar(&c.ToolAuthorizationReadTTL, "tool-authorization-read-ttl", c.ToolAuthorizationReadTTL, "maximum trusted read-only tool decision validity")
	fs.DurationVar(&c.HTTP.WriteTimeout, "http-write-timeout", c.HTTP.WriteTimeout, "HTTP response write timeout")
	fs.DurationVar(&c.HTTP.IdleTimeout, "http-idle-timeout", c.HTTP.IdleTimeout, "HTTP idle timeout")
	fs.DurationVar(&c.HTTP.ShutdownTimeout, "http-shutdown-timeout", c.HTTP.ShutdownTimeout, "graceful shutdown timeout")
	fs.DurationVar(&c.Database.ConnectTimeout, "database-connect-timeout", c.Database.ConnectTimeout, "database connection timeout")
	fs.DurationVar(&c.Database.HealthTimeout, "database-health-timeout", c.Database.HealthTimeout, "database health-check timeout")
	fs.DurationVar(&c.Database.StatementTimeout, "database-statement-timeout", c.Database.StatementTimeout, "database statement timeout")
	fs.DurationVar(&c.Database.LockTimeout, "database-lock-timeout", c.Database.LockTimeout, "database lock timeout")
	fs.DurationVar(&c.Database.MaxConnectionLifetime, "database-max-connection-lifetime", c.Database.MaxConnectionLifetime, "maximum database connection lifetime")
	fs.DurationVar(&c.Database.MaxConnectionIdleTime, "database-max-connection-idle-time", c.Database.MaxConnectionIdleTime, "maximum database connection idle time")
	fs.Var(newInt32Value(&c.Database.MinConnections), "database-min-connections", "minimum database pool connections")
	fs.Var(newInt32Value(&c.Database.MaxConnections), "database-max-connections", "maximum database pool connections")
	fs.StringVar(&c.Log.Level, "log-level", c.Log.Level, "minimum log level: debug, info, warn, or error")
	fs.StringVar(&c.OPA.URL, "opa-url", c.OPA.URL, "OPA base URL")
	fs.StringVar(&c.OPA.DecisionPath, "opa-decision-path", c.OPA.DecisionPath, "OPA decision document path")
	fs.DurationVar(&c.OPA.Timeout, "opa-timeout", c.OPA.Timeout, "OPA request timeout")
	fs.DurationVar(&c.OPA.DecisionMaxTTL, "opa-decision-max-ttl", c.OPA.DecisionMaxTTL, "maximum cacheable policy decision lifetime")
	fs.DurationVar(&c.OPA.BundleMaxAge, "opa-bundle-max-age", c.OPA.BundleMaxAge, "maximum local active-policy metadata age")
	fs.IntVar(&c.OPA.MaxConnections, "opa-max-connections", c.OPA.MaxConnections, "maximum OPA HTTP connections per host")
	fs.BoolVar(&c.Telemetry.MetricsEnabled, "metrics-enabled", c.Telemetry.MetricsEnabled, "enable Prometheus metrics")
	fs.DurationVar(&c.Telemetry.OperationalMetricsInterval, "operational-metrics-interval", c.Telemetry.OperationalMetricsInterval, "operational metrics refresh interval")
	fs.StringVar(&c.Telemetry.TracingMode, "tracing-mode", c.Telemetry.TracingMode, "tracing mode: noop or otlp")
	fs.StringVar(&c.Telemetry.ServiceName, "service-name", c.Telemetry.ServiceName, "OpenTelemetry service name")
	fs.StringVar(&c.Telemetry.OTLPEndpoint, "otlp-endpoint", c.Telemetry.OTLPEndpoint, "OTLP/HTTP collector base URL")
	fs.Float64Var(&c.Telemetry.TraceSampleRatio, "trace-sample-ratio", c.Telemetry.TraceSampleRatio, "root trace sampling ratio from 0 through 1")
	fs.DurationVar(&c.Telemetry.TraceExportTimeout, "trace-export-timeout", c.Telemetry.TraceExportTimeout, "OTLP export timeout")
	fs.DurationVar(&c.Telemetry.TraceBatchTimeout, "trace-batch-timeout", c.Telemetry.TraceBatchTimeout, "maximum trace batch delay")
	fs.DurationVar(&c.Valkey.Timeout, "valkey-timeout", c.Valkey.Timeout, "Valkey request timeout")
	fs.StringVar(&c.OIDC.IssuerURL, "oidc-issuer-url", c.OIDC.IssuerURL, "trusted OIDC issuer URL")
	fs.StringVar(&c.OIDC.Audience, "oidc-audience", c.OIDC.Audience, "required OIDC audience")
	fs.StringVar(&c.OIDC.Algorithms, "oidc-algorithms", c.OIDC.Algorithms, "comma-separated allowed JWT algorithms")
	fs.StringVar(&c.OIDC.TenantClaim, "oidc-tenant-claim", c.OIDC.TenantClaim, "verified tenant claim name")
	fs.StringVar(&c.OIDC.RolesClaim, "oidc-roles-claim", c.OIDC.RolesClaim, "verified roles claim name")
	fs.StringVar(&c.OIDC.RoleMappings, "oidc-role-mappings", c.OIDC.RoleMappings, "comma-separated external=internal role mappings")
	fs.DurationVar(&c.OIDC.DiscoveryTimeout, "oidc-discovery-timeout", c.OIDC.DiscoveryTimeout, "OIDC discovery/JWKS timeout")
	fs.DurationVar(&c.OIDC.JWKSMinTTL, "oidc-jwks-min-ttl", c.OIDC.JWKSMinTTL, "minimum JWKS cache TTL")
	fs.DurationVar(&c.OIDC.JWKSMaxTTL, "oidc-jwks-max-ttl", c.OIDC.JWKSMaxTTL, "maximum JWKS cache TTL")
	fs.DurationVar(&c.OIDC.JWKSStaleTTL, "oidc-jwks-stale-ttl", c.OIDC.JWKSStaleTTL, "maximum cached-key outage allowance")
	fs.DurationVar(&c.OIDC.ClockSkew, "oidc-clock-skew", c.OIDC.ClockSkew, "JWT time validation clock skew")
	fs.DurationVar(&c.OIDC.MaxTokenAge, "oidc-max-token-age", c.OIDC.MaxTokenAge, "maximum JWT lifetime")
	fs.StringVar(&c.Signing.Provider, "signing-provider", c.Signing.Provider, "signing provider: disabled, kms, or hsm")
	fs.StringVar(&c.Signing.KeyID, "signing-key-id", c.Signing.KeyID, "opaque managed signing-key resource identifier")
	fs.StringVar(&c.Signing.Algorithm, "signing-algorithm", c.Signing.Algorithm, "signing algorithm: ED25519, ECDSA_SHA256, or RSA_PSS_SHA256")
	fs.StringVar(&c.Evidence.SinkID, "evidence-sink-id", c.Evidence.SinkID, "stable independent evidence sink identifier")
	fs.StringVar(&c.Evidence.Endpoint, "evidence-endpoint", c.Evidence.Endpoint, "authenticated evidence export endpoint")
	fs.DurationVar(&c.Evidence.Timeout, "evidence-timeout", c.Evidence.Timeout, "evidence export request timeout")
	fs.DurationVar(&c.Evidence.RetryInterval, "evidence-retry-interval", c.Evidence.RetryInterval, "evidence export idle/error retry interval")
	fs.Int64Var(&c.Evidence.MaxResponseBytes, "evidence-max-response-bytes", c.Evidence.MaxResponseBytes, "maximum evidence receipt size")
	fs.DurationVar(&c.Operations.IdempotencyLease, "idempotency-lease", c.Operations.IdempotencyLease, "idempotency acquisition lease duration")
	fs.DurationVar(&c.Operations.IdempotencyTTL, "idempotency-ttl", c.Operations.IdempotencyTTL, "idempotency response retention duration")
	fs.DurationVar(&c.Operations.StreamHeartbeatInterval, "stream-heartbeat-interval", c.Operations.StreamHeartbeatInterval, "SSE heartbeat interval")
	fs.DurationVar(&c.Operations.StreamPollInterval, "stream-poll-interval", c.Operations.StreamPollInterval, "SSE database poll interval")
	fs.DurationVar(&c.Operations.StreamWriteTimeout, "stream-write-timeout", c.Operations.StreamWriteTimeout, "SSE write deadline")
	fs.IntVar(&c.Operations.StreamMaxEvents, "stream-max-events", c.Operations.StreamMaxEvents, "maximum retained Run events per stream replay")
	fs.DurationVar(&c.Operations.RevocationCursorRetention, "revocation-cursor-retention", c.Operations.RevocationCursorRetention, "revocation distribution cursor retention duration")

	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("parse flags: %w", err)
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected positional arguments: %s", strings.Join(fs.Args(), " "))
	}
	return nil
}

type int32Value int32

func newInt32Value(target *int32) *int32Value { return (*int32Value)(target) }
func (v *int32Value) String() string          { return strconv.FormatInt(int64(*v), 10) }
func (v *int32Value) Set(value string) error {
	parsed, err := strconv.ParseInt(value, 10, 32)
	if err != nil {
		return fmt.Errorf("must be a 32-bit integer")
	}
	*v = int32Value(parsed)
	return nil
}

func setInt32(field func(*Config) *int32) func(*Config, string) error {
	return func(c *Config, value string) error { return newInt32Value(field(c)).Set(value) }
}

type environmentValue Environment

func (v *environmentValue) String() string { return string(*v) }

func (v *environmentValue) Set(value string) error {
	*v = environmentValue(value)
	return nil
}

func setEnvironment(c *Config, value string) error {
	c.Environment = Environment(value)
	return nil
}

func setString(destination func(*Config) *string) func(*Config, string) error {
	return func(c *Config, value string) error {
		*destination(c) = value
		return nil
	}
}

func setSecret(destination func(*Config) *Secret) func(*Config, string) error {
	return func(c *Config, value string) error {
		*destination(c) = NewSecret(value)
		return nil
	}
}

func setDuration(destination func(*Config) *time.Duration) func(*Config, string) error {
	return func(c *Config, value string) error {
		parsed, err := time.ParseDuration(value)
		if err != nil {
			return errors.New("must be a Go duration such as 500ms or 5s")
		}
		*destination(c) = parsed
		return nil
	}
}

func setBool(destination func(*Config) *bool) func(*Config, string) error {
	return func(c *Config, value string) error {
		parsed, err := strconv.ParseBool(value)
		if err != nil {
			return errors.New("must be true or false")
		}
		*destination(c) = parsed
		return nil
	}
}

func setFloat64(destination func(*Config) *float64) func(*Config, string) error {
	return func(c *Config, value string) error {
		parsed, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return errors.New("must be a number")
		}
		*destination(c) = parsed
		return nil
	}
}

func setInt(destination func(*Config) *int) func(*Config, string) error {
	return func(c *Config, value string) error {
		parsed, err := strconv.Atoi(value)
		if err != nil {
			return errors.New("must be an integer")
		}
		*destination(c) = parsed
		return nil
	}
}

func setInt64(destination func(*Config) *int64) func(*Config, string) error {
	return func(c *Config, value string) error {
		parsed, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return errors.New("must be an integer")
		}
		*destination(c) = parsed
		return nil
	}
}

type funcValue func(string) error

func (f funcValue) String() string     { return "" }
func (f funcValue) Set(v string) error { return f(v) }

func setAuthorityConstraints(c *Config, value string) error {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		c.Runtime.AuthorityConstraints = nil
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader([]byte(trimmed)))
	decoder.UseNumber()
	var parsed map[string]any
	if err := decoder.Decode(&parsed); err != nil || parsed == nil {
		return errors.New("must be a JSON object of integer admission ceilings")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("must not contain trailing data")
	}
	c.Runtime.AuthorityConstraints = parsed
	return nil
}

func setStringList(destination func(*Config) *[]string) func(*Config, string) error {
	return func(c *Config, value string) error {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			*destination(c) = nil
			return nil
		}
		if strings.HasPrefix(trimmed, "[") {
			decoder := json.NewDecoder(bytes.NewReader([]byte(trimmed)))
			var parsed []string
			if err := decoder.Decode(&parsed); err != nil {
				return errors.New("must be a JSON array of strings or comma-separated list")
			}
			if err := decoder.Decode(new(any)); err != io.EOF {
				return errors.New("must not contain trailing data")
			}
			*destination(c) = parsed
			return nil
		}
		parts := strings.Split(trimmed, ",")
		out := make([]string, 0, len(parts))
		for _, part := range parts {
			item := strings.TrimSpace(part)
			if item == "" {
				return errors.New("must not contain empty entries")
			}
			out = append(out, item)
		}
		*destination(c) = out
		return nil
	}
}

func setStringMap(destination func(*Config) *map[string]string) func(*Config, string) error {
	return func(c *Config, value string) error {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			*destination(c) = nil
			return nil
		}
		if strings.HasPrefix(trimmed, "{") {
			decoder := json.NewDecoder(bytes.NewReader([]byte(trimmed)))
			var parsed map[string]string
			if err := decoder.Decode(&parsed); err != nil {
				return errors.New("must be a JSON object of string values or comma-separated key=value pairs")
			}
			if err := decoder.Decode(new(any)); err != io.EOF {
				return errors.New("must not contain trailing data")
			}
			*destination(c) = parsed
			return nil
		}
		parsed := make(map[string]string)
		for _, entry := range strings.Split(trimmed, ",") {
			k, v, ok := strings.Cut(strings.TrimSpace(entry), "=")
			k, v = strings.TrimSpace(k), strings.TrimSpace(v)
			if !ok || k == "" || v == "" {
				return errors.New("must be a JSON object of string values or comma-separated key=value pairs")
			}
			if _, exists := parsed[k]; exists {
				return fmt.Errorf("duplicate key %s", k)
			}
			parsed[k] = v
		}
		*destination(c) = parsed
		return nil
	}
}
