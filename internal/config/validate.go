package config

import (
	"encoding/json"
	"fmt"
	"math"
	"net"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const maxTimeout = 5 * time.Minute

// ValidationError reports all independently detectable startup problems.
type ValidationError struct{ Problems []string }

func (e *ValidationError) Error() string {
	return "invalid configuration: " + strings.Join(e.Problems, "; ")
}

func newValidationError(problems []string) error {
	sort.Strings(problems)
	return &ValidationError{Problems: problems}
}

// Validate checks required values, types, bounds, URL schemes, and production
// transport requirements without performing network I/O.
func (c Config) Validate() error {
	var problems []string
	runtimeEnabled := c.RuntimeEnabled()
	if runtimeEnabled && len(c.CursorKey.Value()) < 32 {
		problems = append(problems, "runtime requires a cursor HMAC key of at least 32 bytes")
	}
	if !runtimeEnabled && c.CursorKey.IsSet() {
		problems = append(problems, "cursor HMAC key requires a runtime file or runtime settings")
	}
	if c.RuntimeFile == "" && c.Runtime.Configured() {
		if err := ValidateRuntimeConfig(c.Runtime, c.Environment); err != nil {
			problems = append(problems, err.Error())
		}
	} else if c.Runtime.LocalPolicyKey != "" && c.Environment == EnvironmentProduction {
		problems = append(problems, "local policy administration is forbidden in production")
	}
	if c.Environment != EnvironmentLocal && c.Environment != EnvironmentTest && c.Environment != EnvironmentProduction {
		problems = append(problems, "environment must be local, test, or production")
	}
	if err := validateAddress(c.HTTP.Address); err != nil {
		problems = append(problems, "http address: "+err.Error())
	}
	if c.ToolAuthorizationReadTTL < time.Millisecond || c.ToolAuthorizationReadTTL > 30*time.Second {
		problems = append(problems, "tool authorization read TTL must be from 1ms through 30s")
	}
	for name, value := range map[string]time.Duration{
		"http read header timeout":     c.HTTP.ReadHeaderTimeout,
		"http read timeout":            c.HTTP.ReadTimeout,
		"http handler timeout":         c.HTTP.HandlerTimeout,
		"http write timeout":           c.HTTP.WriteTimeout,
		"http idle timeout":            c.HTTP.IdleTimeout,
		"http shutdown timeout":        c.HTTP.ShutdownTimeout,
		"database connect timeout":     c.Database.ConnectTimeout,
		"database health timeout":      c.Database.HealthTimeout,
		"database statement timeout":   c.Database.StatementTimeout,
		"database lock timeout":        c.Database.LockTimeout,
		"opa timeout":                  c.OPA.Timeout,
		"opa decision max TTL":         c.OPA.DecisionMaxTTL,
		"opa bundle max age":           c.OPA.BundleMaxAge,
		"operational metrics interval": c.Telemetry.OperationalMetricsInterval,
		"trace export timeout":         c.Telemetry.TraceExportTimeout,
		"trace batch timeout":          c.Telemetry.TraceBatchTimeout,
		"valkey timeout":               c.Valkey.Timeout,
		"oidc discovery timeout":       c.OIDC.DiscoveryTimeout,
		"evidence timeout":             c.Evidence.Timeout,
		"evidence retry interval":      c.Evidence.RetryInterval,
		"idempotency lease":            c.Operations.IdempotencyLease,
		"stream heartbeat interval":    c.Operations.StreamHeartbeatInterval,
		"stream poll interval":         c.Operations.StreamPollInterval,
		"stream write timeout":         c.Operations.StreamWriteTimeout,
	} {
		if value <= 0 || value > maxTimeout {
			problems = append(problems, fmt.Sprintf("%s must be greater than zero and at most %s", name, maxTimeout))
		}
	}
	if c.Telemetry.OperationalMetricsInterval < time.Second {
		problems = append(problems, "operational metrics interval must be at least 1s")
	}
	if c.Evidence.RetryInterval < 100*time.Millisecond {
		problems = append(problems, "evidence retry interval must be at least 100ms")
	}
	if c.Operations.IdempotencyLease < time.Second {
		problems = append(problems, "idempotency lease must be at least 1s")
	}
	if c.Operations.IdempotencyTTL < time.Minute || c.Operations.IdempotencyTTL > 7*24*time.Hour {
		problems = append(problems, "idempotency TTL must be from 1m through 168h")
	}
	if c.Operations.StreamHeartbeatInterval < time.Second {
		problems = append(problems, "stream heartbeat interval must be at least 1s")
	}
	if c.Operations.StreamPollInterval < 100*time.Millisecond || c.Operations.StreamPollInterval > time.Minute {
		problems = append(problems, "stream poll interval must be from 100ms through 1m")
	}
	if c.Operations.StreamWriteTimeout < 100*time.Millisecond {
		problems = append(problems, "stream write timeout must be at least 100ms")
	}
	if c.Operations.StreamMaxEvents < 1 || c.Operations.StreamMaxEvents > 1000000 {
		problems = append(problems, "stream max events must be from 1 through 1000000")
	}
	if c.Operations.RevocationCursorRetention < time.Minute || c.Operations.RevocationCursorRetention > 7*24*time.Hour {
		problems = append(problems, "revocation cursor retention must be from 1m through 168h")
	}
	if c.OPA.MaxConnections < 1 || c.OPA.MaxConnections > 1000 {
		problems = append(problems, "OPA max connections must be from 1 through 1000")
	}
	for name, value := range map[string]time.Duration{"database max connection lifetime": c.Database.MaxConnectionLifetime, "database max connection idle time": c.Database.MaxConnectionIdleTime} {
		if value <= 0 || value > 24*time.Hour {
			problems = append(problems, fmt.Sprintf("%s must be greater than zero and at most 24h0m0s", name))
		}
	}
	if c.Database.MinConnections < 0 || c.Database.MaxConnections < 1 || c.Database.MaxConnections > 1000 || c.Database.MinConnections > c.Database.MaxConnections {
		problems = append(problems, "database connections must satisfy 0 <= min <= max <= 1000")
	}
	if c.HTTP.MaxHeaderBytes < 1024 || c.HTTP.MaxHeaderBytes > 16<<20 {
		problems = append(problems, "http max header bytes must be from 1024 through 16777216")
	}
	if c.HTTP.MaxBodyBytes < 1 || c.HTTP.MaxBodyBytes > 64<<20 {
		problems = append(problems, "http max body bytes must be from 1 through 67108864")
	}
	if !c.Database.URL.IsSet() {
		problems = append(problems, "database URL is required")
	} else if err := validateSecretURL(c.Database.URL, "postgres", "postgresql"); err != nil {
		problems = append(problems, "database URL: "+err.Error())
	}
	switch c.Log.Level {
	case "debug", "info", "warn", "error":
	default:
		problems = append(problems, "log level must be debug, info, warn, or error")
	}
	if err := validateHTTPURL(c.OPA.URL, c.Environment == EnvironmentProduction); err != nil {
		problems = append(problems, "OPA URL: "+err.Error())
	}
	if !strings.HasPrefix(c.OPA.DecisionPath, "/") || strings.ContainsAny(c.OPA.DecisionPath, "?#") {
		problems = append(problems, "OPA decision path must be an absolute path without query or fragment")
	}
	if c.Telemetry.TracingMode != "noop" && c.Telemetry.TracingMode != "otlp" {
		problems = append(problems, "tracing mode must be noop or otlp")
	}
	if strings.TrimSpace(c.Telemetry.ServiceName) == "" || strings.TrimSpace(c.Telemetry.ServiceName) != c.Telemetry.ServiceName || len(c.Telemetry.ServiceName) > 64 || strings.IndexFunc(c.Telemetry.ServiceName, unicode.IsControl) >= 0 {
		problems = append(problems, "service name must be 1 through 64 bytes without surrounding whitespace or control characters")
	}
	if math.IsNaN(c.Telemetry.TraceSampleRatio) || math.IsInf(c.Telemetry.TraceSampleRatio, 0) || c.Telemetry.TraceSampleRatio < 0 || c.Telemetry.TraceSampleRatio > 1 {
		problems = append(problems, "trace sample ratio must be a finite number from 0 through 1")
	}
	if c.Telemetry.TracingMode == "otlp" {
		if err := validateHTTPURL(c.Telemetry.OTLPEndpoint, c.Environment == EnvironmentProduction); err != nil {
			problems = append(problems, "OTLP endpoint: "+err.Error())
		}
	}
	if c.Valkey.URL.IsSet() {
		if err := validateSecretURL(c.Valkey.URL, "redis", "rediss"); err != nil {
			problems = append(problems, "Valkey URL: "+err.Error())
		}
		if c.Environment == EnvironmentProduction && urlScheme(c.Valkey.URL.Value()) != "rediss" && !isLoopbackURL(c.Valkey.URL.Value()) {
			problems = append(problems, "Valkey URL must use rediss in production unless it targets loopback")
		}
		if len(c.Valkey.CacheIntegrityKey.Value()) < 32 {
			problems = append(problems, "Valkey cache HMAC key must be at least 32 bytes when Valkey is enabled")
		}
	} else if c.Valkey.CacheIntegrityKey.IsSet() {
		problems = append(problems, "Valkey cache HMAC key requires a Valkey URL")
	}
	if strings.TrimSpace(c.OIDC.Audience) == "" {
		problems = append(problems, "OIDC audience is required")
	}
	if strings.TrimSpace(c.OIDC.Audience) != c.OIDC.Audience || strings.IndexFunc(c.OIDC.Audience, unicode.IsControl) >= 0 {
		problems = append(problems, "OIDC audience must not contain surrounding whitespace or control characters")
	}
	if err := validateHTTPURL(c.OIDC.IssuerURL, true); err != nil {
		problems = append(problems, "OIDC issuer URL: "+err.Error())
	}
	if c.OIDC.JWKSMinTTL <= 0 || c.OIDC.JWKSMaxTTL < c.OIDC.JWKSMinTTL || c.OIDC.JWKSStaleTTL < c.OIDC.JWKSMaxTTL {
		problems = append(problems, "OIDC JWKS TTLs must satisfy 0 < min <= max <= stale")
	}
	if c.OIDC.ClockSkew < 0 || c.OIDC.ClockSkew > 5*time.Minute || c.OIDC.MaxTokenAge <= 0 || c.OIDC.MaxTokenAge > 7*24*time.Hour {
		problems = append(problems, "OIDC time bounds require clock skew from 0 through 5m and max token age from 1ns through 168h")
	}
	if !validOIDCAlgorithms(c.OIDC.Algorithms) {
		problems = append(problems, "OIDC algorithms must be a unique comma-separated subset of RS256,ES256")
	}
	if !validClaimName(c.OIDC.TenantClaim) || !validClaimName(c.OIDC.RolesClaim) || c.OIDC.TenantClaim == c.OIDC.RolesClaim {
		problems = append(problems, "OIDC tenant and roles claims must be distinct safe claim names")
	}
	if !validRoleMappings(c.OIDC.RoleMappings) {
		problems = append(problems, "OIDC role mappings must be unique comma-separated external=internal pairs")
	}
	if err := validateSigning(c.Signing, c.Environment); err != nil {
		problems = append(problems, "signing: "+err.Error())
	}
	if err := validateEvidenceSink(c.Evidence, c.Environment); err != nil {
		problems = append(problems, "evidence: "+err.Error())
	}

	if len(problems) != 0 {
		return newValidationError(problems)
	}
	return nil
}

func validateEvidenceSink(evidence EvidenceConfig, _ Environment) error {
	configured := evidence.SinkID != "" || evidence.Endpoint != "" || evidence.BearerToken.IsSet()
	if !configured {
		return nil
	}
	if strings.TrimSpace(evidence.SinkID) != evidence.SinkID || evidence.SinkID == "" || len(evidence.SinkID) > 256 || strings.IndexFunc(evidence.SinkID, unicode.IsControl) >= 0 {
		return fmt.Errorf("sink ID must be 1 through 256 canonical bytes")
	}
	if err := validateHTTPURL(evidence.Endpoint, true); err != nil {
		return fmt.Errorf("endpoint: %w", err)
	}
	if urlScheme(evidence.Endpoint) != "https" {
		return fmt.Errorf("endpoint must use https")
	}
	if !evidence.BearerToken.IsSet() || strings.ContainsAny(evidence.BearerToken.Value(), "\r\n") {
		return fmt.Errorf("bearer token is required and must not contain line breaks")
	}
	if evidence.MaxResponseBytes < 1 || evidence.MaxResponseBytes > 1<<20 {
		return fmt.Errorf("maximum response bytes must be from 1 through 1048576")
	}
	return nil
}

func validateSigning(signing SigningConfig, environment Environment) error {
	if signing.Provider != "disabled" && signing.Provider != "kms" && signing.Provider != "hsm" {
		return fmt.Errorf("provider must be disabled, kms, or hsm")
	}
	if signing.Algorithm != "ED25519" && signing.Algorithm != "ECDSA_SHA256" && signing.Algorithm != "RSA_PSS_SHA256" {
		return fmt.Errorf("algorithm is not supported")
	}
	if signing.Provider == "disabled" {
		if signing.KeyID != "" {
			return fmt.Errorf("key ID requires a managed provider")
		}
		if environment == EnvironmentProduction {
			return fmt.Errorf("production requires a kms or hsm provider")
		}
		return nil
	}
	if signing.KeyID == "" || strings.TrimSpace(signing.KeyID) != signing.KeyID || len(signing.KeyID) > 512 || strings.IndexFunc(signing.KeyID, unicode.IsControl) >= 0 {
		return fmt.Errorf("managed key ID must be 1 through 512 canonical bytes")
	}
	lowerKeyID := strings.ToLower(signing.KeyID)
	if strings.HasPrefix(lowerKeyID, "file:") || strings.HasPrefix(lowerKeyID, "/") ||
		strings.HasPrefix(lowerKeyID, "./") || strings.HasPrefix(lowerKeyID, "../") ||
		strings.Contains(lowerKeyID, "-----begin") {
		return fmt.Errorf("private keys and file references are not configurable")
	}
	return nil
}

func validOIDCAlgorithms(value string) bool {
	seen := map[string]bool{}
	for _, item := range strings.Split(value, ",") {
		if (item != "RS256" && item != "ES256") || seen[item] {
			return false
		}
		seen[item] = true
	}
	return len(seen) > 0
}

func validClaimName(value string) bool {
	if value == "" || len(value) > 64 {
		return false
	}
	for _, r := range value {
		if !(r == '_' || r == '-' || r == '.' || unicode.IsLetter(r) || unicode.IsDigit(r)) {
			return false
		}
	}
	return true
}

func validRoleMappings(value string) bool {
	if value == "" {
		return true
	}
	seen := map[string]bool{}
	for _, pair := range strings.Split(value, ",") {
		left, right, ok := strings.Cut(pair, "=")
		if !ok || !validClaimName(left) || !validClaimName(right) || seen[left] {
			return false
		}
		seen[left] = true
	}
	return true
}

func validateAddress(address string) error {
	if strings.TrimSpace(address) != address || address == "" {
		return fmt.Errorf("must be a non-empty host:port without surrounding whitespace")
	}
	_, port, err := net.SplitHostPort(address)
	if err != nil || port == "" {
		return fmt.Errorf("must be a valid host:port")
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return fmt.Errorf("port must be a number from 1 through 65535")
	}
	return nil
}

func validateSecretURL(value Secret, schemes ...string) error {
	parsed, err := url.Parse(value.Value())
	if err != nil || parsed.Host == "" {
		return fmt.Errorf("must be an absolute URL")
	}
	for _, scheme := range schemes {
		if parsed.Scheme == scheme {
			return nil
		}
	}
	return fmt.Errorf("scheme must be one of %s", strings.Join(schemes, ", "))
}

func validateHTTPURL(value string, requireHTTPS bool) error {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" || parsed.User != nil {
		return fmt.Errorf("must be an absolute HTTP(S) URL without user information")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("must not contain a query or fragment")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return fmt.Errorf("scheme must be http or https")
	}
	if requireHTTPS && parsed.Scheme != "https" && !isLoopbackHost(parsed.Hostname()) {
		return fmt.Errorf("must use https unless it targets loopback")
	}
	return nil
}

func urlScheme(value string) string {
	parsed, err := url.Parse(value)
	if err != nil {
		return ""
	}
	return parsed.Scheme
}

func isLoopbackURL(value string) bool {
	parsed, err := url.Parse(value)
	return err == nil && isLoopbackHost(parsed.Hostname())
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// ValidateRuntimeConfig checks the governed runtime configuration bounds and
// paired trust-listener requirements.
func ValidateRuntimeConfig(c RuntimeConfig, environment Environment) error {
	if c.LocalPolicyKey != "" && environment != EnvironmentLocal && environment != EnvironmentTest {
		return fmt.Errorf("local policy administration is forbidden in production")
	}
	integrationsMode := c.IntegrationsMode
	if integrationsMode == "" {
		integrationsMode = "file"
	}
	if integrationsMode != "file" && integrationsMode != "api" {
		return fmt.Errorf("invalid integrations mode")
	}
	if integrationsMode == "api" && (c.LocalPolicyKey == "" || len(c.OPAAllowedOrigins) == 0) {
		return fmt.Errorf("API integrations require signed administration and destination allowlist")
	}
	roleMappingsMode := c.RoleMappingsMode
	if roleMappingsMode == "" {
		roleMappingsMode = "file"
	}
	if roleMappingsMode != "file" && roleMappingsMode != "api" {
		return fmt.Errorf("invalid role mappings mode")
	}
	if roleMappingsMode == "api" && c.LocalPolicyKey == "" {
		return fmt.Errorf("API role mappings require signed administration profile")
	}
	if c.PolicyChannel == "" || len(c.PolicyChannel) > 128 || len(c.AuthorityConstraints) == 0 {
		return fmt.Errorf("runtime policy channel and admission ceilings are required")
	}
	allowed := map[string]bool{
		"max_execution_time_seconds": true,
		"max_budget_usd_microunits":  true,
		"max_llm_tokens":             true,
		"max_tool_calls":             true,
		"max_tool_calls_per_minute":  true,
		"max_active_children":        true,
		"max_total_children":         true,
		"max_delegation_depth":       true,
	}
	for k, v := range c.AuthorityConstraints {
		n, ok := v.(json.Number)
		i, err := n.Int64()
		if !ok || err != nil || !allowed[k] || i < 0 || i > 1<<53 || (k == "max_execution_time_seconds" && (i < 1 || i > 604800)) {
			return fmt.Errorf("runtime admission ceiling is invalid")
		}
	}
	trusted := c.TrustedAddress != "" || c.TLSCertificate != "" || c.TLSKey != "" || c.ClientCA != "" || c.WorkloadBindings != ""
	if trusted && (c.TrustedAddress == "" || c.TLSCertificate == "" || c.TLSKey == "" || c.ClientCA == "" || c.WorkloadBindings == "") {
		return fmt.Errorf("trusted runtime requires address, certificate, key, client CA and workload bindings")
	}
	if trusted {
		if _, _, err := net.SplitHostPort(c.TrustedAddress); err != nil {
			return fmt.Errorf("trusted runtime address is invalid")
		}
	}
	return nil
}
