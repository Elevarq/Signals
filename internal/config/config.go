package config

import (
	"crypto/subtle"
	"fmt"
	"os"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/elevarq/signals/internal/schedule"
	"gopkg.in/yaml.v3"
)

// Config is the top-level configuration for Elevarq Signals.
type Config struct {
	Env                string         `yaml:"env"` // "dev" (default), "lab", "prod"
	AllowInsecurePgTLS bool           `yaml:"-"`   // env-only via SIGNALS_ALLOW_INSECURE_PG_TLS
	AllowUnsafeRole    bool           `yaml:"-"`   // env-only via SIGNALS_ALLOW_UNSAFE_ROLE
	Signals            SignalsConfig  `yaml:"signals"`
	Targets            []TargetConfig `yaml:"targets"`
	API                APIConfig      `yaml:"api"`
	Database           DatabaseConfig `yaml:"database"`
}

type SignalsConfig struct {
	PollInterval  time.Duration `yaml:"-"`
	PollIntervalS string        `yaml:"poll_interval"` // e.g. "5m"
	// Schedule, when non-empty, is a standard 5-field cron expression that
	// anchors collection to wall-clock times (#491). It REPLACES the
	// poll_interval ticker: when set, the collector waits for the next cron
	// match instead of ticking from process start, and does no start-time
	// baseline. Empty = interval mode (the pre-existing behaviour).
	Schedule string `yaml:"schedule"`
	// ScheduleTimezone is the IANA location the cron fields are interpreted
	// in (#491). Empty = UTC. Only meaningful when Schedule is set.
	ScheduleTimezone string `yaml:"schedule_timezone"`
	// ScheduleJitter / ScheduleJitterS delay each scheduled fire by a uniform
	// random amount in [0, jitter) so a fleet does not stampede a shared target
	// at the exact anchor (#491). Duration string (d/w units allowed). Empty/0
	// = no jitter. Only meaningful when Schedule is set.
	ScheduleJitter  time.Duration `yaml:"-"`
	ScheduleJitterS string        `yaml:"schedule_jitter"`
	// RetentionDays is the legacy flat retention setting — same
	// cutoff for every retention class. R099 adds the structured
	// `Retention` block below; the two are mutually exclusive
	// (FC-21). When `Retention` is set, RetentionDays is ignored.
	RetentionDays int             `yaml:"retention_days"`
	Retention     RetentionConfig `yaml:"retention"`
	// AuditRetentionDays bounds the `events` audit log, which is DISTINCT from
	// the diagnostic (snapshot/run) retention above (#726 / F19). Collection
	// events are inserted every cycle but were never pruned, so a configured
	// diagnostic retention did not bound the store over the daemon's lifetime.
	// Default 90 days (audit/incident evidence outlives diagnostic data); 0 means
	// keep forever — an explicit operator opt-out that re-exposes unbounded
	// growth, so pair it with capacity guidance.
	AuditRetentionDays   int    `yaml:"audit_retention_days"`
	LogLevel             string `yaml:"log_level"`
	LogJSON              bool   `yaml:"log_json"`
	MaxConcurrentTargets int    `yaml:"max_concurrent_targets"`
	// MaxConcurrentExports bounds how many full-history exports run at once
	// (#730 / A6). Each export materializes snapshots/runs/decoded rows and the
	// HTTP path buffers the ZIP, so unbounded concurrency can exceed the shipped
	// memory limit. Excess requests are rejected with HTTP 429 rather than
	// queued/buffered. Default 2; 0 (or negative) = unlimited (opt-out).
	MaxConcurrentExports int           `yaml:"max_concurrent_exports"`
	TargetTimeout        time.Duration `yaml:"-"`
	TargetTimeoutS       string        `yaml:"target_timeout"`
	QueryTimeout         time.Duration `yaml:"-"`
	QueryTimeoutS        string        `yaml:"query_timeout"`
	// QueryTimeoutGrace is the margin added to the per-query budget for
	// the CLIENT-side query context, so the server-side statement_timeout
	// (set to the per-query budget) always fires first and cancels a slow
	// query cleanly on a live connection — the savepoint then recovers and
	// the rest of the target still collects. The client context is a
	// backstop only (a genuinely wedged connection/network); it must stay
	// strictly greater than the server bound or an in-flight client cancel
	// closes the connection and destroys the whole target snapshot
	// (SIGNALS-R128 / #671). User-settable via `query_timeout_grace`.
	QueryTimeoutGrace                time.Duration `yaml:"-"`
	QueryTimeoutGraceS               string        `yaml:"query_timeout_grace"`
	HighSensitivityCollectorsEnabled bool          `yaml:"high_sensitivity_collectors_enabled"`
	// CollectArrayRangeHistograms (#128) is the per-collector
	// opt-in for pg_stats_array_range_v1. Layered ON TOP of
	// HighSensitivityCollectorsEnabled — both must be true for the
	// collector to run. Operators who want the standard MCV /
	// histogram collector but NOT the per-element array / range
	// data set this to false while leaving the daemon-wide flag
	// true. Env: SIGNALS_COLLECT_ARRAY_RANGE_HISTOGRAMS.
	CollectArrayRangeHistograms bool `yaml:"collect_array_range_histograms"`
	// CollectNormalizedQueryText (#647) is the dedicated, INDEPENDENT
	// opt-in for bounded server-normalized DIGEST_TEXT structural query
	// evidence (MySQL-wire family). NOT layered on
	// HighSensitivityCollectorsEnabled — it is the sole gate for that one
	// column; enabling either flag never implicitly enables the other.
	// Secure default false (DIGEST_TEXT stays null, poc.1-compatible).
	// Env: SIGNALS_COLLECT_NORMALIZED_QUERY_TEXT.
	CollectNormalizedQueryText bool   `yaml:"collect_normalized_query_text"`
	MetricsEnabled             bool   `yaml:"metrics_enabled"`
	MetricsPath                string `yaml:"metrics_path"`
	// R091: minimum interval between completed snapshots for the
	// same logical target. Default 60s. Env override
	// SIGNALS_MIN_SNAPSHOT_INTERVAL accepts the same time-string
	// format as `poll_interval`. FC-10 rejects zero/negative.
	MinSnapshotInterval  time.Duration `yaml:"-"`
	MinSnapshotIntervalS string        `yaml:"min_snapshot_interval"`
	// MaxQueryResultBytes bounds a single run's encoded query_results
	// payload (#808). A run whose encoded payload exceeds this is recorded
	// skipped/reason=result_too_large with NO payload, so one large OLAP
	// result (e.g. a big pg_stat_statements set) cannot emit a single
	// NDJSON line over the Analyzer's per-line ingest ceiling and fail the
	// whole snapshot (Elevarq/Analyzer#4215). Default 32 MiB (headroom
	// under the 64 MiB ceiling); <= 0 disables the cap (explicit opt-out).
	// Negative is rejected by ValidateStrict (FC-808).
	MaxQueryResultBytes int `yaml:"max_query_result_bytes"`
	// R083: Mode B opt-in. "standalone" (default) keeps Phase 2
	// behaviour byte-for-byte. "managed" activates the
	// control_plane_token check.
	Mode                  string `yaml:"mode"`
	ControlPlaneTokenFile string `yaml:"control_plane_token_file"`
	ControlPlaneTokenEnv  string `yaml:"control_plane_token_env"`

	// R097: per-target circuit-breaker thresholds.
	Circuit CircuitConfig `yaml:"circuit"`

	// R080: opt-in per-collector export view. Adds a derivative
	// `per-collector/<query_id>.json` directory to the export ZIP.
	// Default off — canonical NDJSON layout is unaffected.
	ExportPerCollectorFiles bool `yaml:"export_per_collector_files"`
	// #350/#403: scheduled auto-export to a directory. The DESTINATION is the
	// switch — when ExportDest is a non-empty directory, Signals writes the
	// latest snapshot export ZIP per database to it after each collection cycle
	// (and once immediately on enable). No ExportDest ⇒ pull-only via
	// GET /export, the shipped default. ExportOnCollect is an explicit
	// opt-OUT: nil (unset) or true keeps the push on when a dest is set; false
	// suppresses it even with a dest configured. See ScheduledExportEnabled.
	// What consumes the files is out of scope for Signals.
	ExportOnCollect *bool `yaml:"export_on_collect"`
	// ExportDest is the scheduled-export destination. It is either a local
	// directory (the original behaviour) OR an `s3://bucket/prefix` URI (#472),
	// in which case each per-database ZIP is uploaded straight to S3 (PutObject
	// only, via the pod's default AWS credential chain — no static keys). The
	// s3:// path closes the Cloud delivery gap (Signals -> S3 -> analyzer inbox)
	// with no local file + uploader workaround.
	ExportDest string `yaml:"export_dest"`
	// ExportS3Region / ExportS3KMSKeyID apply only when ExportDest is an
	// s3:// URI (#472). Region is optional (defaults to the pod's ambient
	// region); an empty KMS key uses SSE-S3 (AES256), a set key uses SSE-KMS.
	ExportS3Region   string `yaml:"export_s3_region"`
	ExportS3KMSKeyID string `yaml:"export_s3_kms_key_id"`
	// ExportS3DatePartition, when true, writes each S3 export under a
	// date-partitioned sub-prefix `<prefix>/YYYY/MM/DD/<file>` (UTC) instead
	// of the flat `<prefix>/<file>` (#494). Opt-in; default false (flat) is
	// backward compatible. It lets a downstream consumer bound its LIST to the
	// recent date partitions instead of scanning the whole prefix. Applies
	// only when ExportDest is an s3:// URI; the object name stays unique and
	// immutable either way.
	ExportS3DatePartition bool `yaml:"export_s3_date_partition"`
	// #385: bound the scheduled-export directory so it does not grow without
	// limit (one ZIP per database per cycle, ~288/db/day at a 5m cadence).
	// After each cycle the exporter prunes its own older ZIPs per target:
	// keeping at most ExportMaxFiles (when > 0) and deleting any older than
	// ExportRetentionDays (when > 0). Both default 0 = unbounded (the pre-#385
	// behaviour), so existing deployments are unaffected until they opt in.
	ExportRetentionDays int `yaml:"export_retention_days"`
	ExportMaxFiles      int `yaml:"export_max_files"`
}

// ScheduledExportEnabled reports whether the scheduled directory-push is on
// (#403). The destination is the switch: a non-empty ExportDest enables the
// push, unless ExportOnCollect is explicitly false (the opt-out). Unset (nil)
// or true keeps it on. No destination ⇒ pull-only via GET /export (default).
func (s SignalsConfig) ScheduledExportEnabled() bool {
	if s.ExportDest == "" {
		return false
	}
	return s.ExportOnCollect == nil || *s.ExportOnCollect
}

// ExportDestIsS3 reports whether the scheduled-export destination is an S3 URI
// (#472) rather than a local directory.
func (s SignalsConfig) ExportDestIsS3() bool {
	return strings.HasPrefix(s.ExportDest, "s3://")
}

// ParseExportS3 splits an `s3://bucket/prefix` destination into its bucket and
// (optional) prefix. The prefix is returned without leading/trailing slashes.
// A malformed URI (missing scheme or empty bucket) is an error so a
// misconfigured Cloud delivery fails loud at startup, not silently (#472).
func ParseExportS3(dest string) (bucket, prefix string, err error) {
	rest, ok := strings.CutPrefix(dest, "s3://")
	if !ok {
		return "", "", fmt.Errorf("export_dest %q is not an s3:// URI", dest)
	}
	bucket, prefix, _ = strings.Cut(rest, "/")
	bucket = strings.TrimSpace(bucket)
	if bucket == "" {
		return "", "", fmt.Errorf("export_dest %q has an empty S3 bucket", dest)
	}
	return bucket, strings.Trim(prefix, "/"), nil
}

// CircuitConfig holds the per-target circuit-breaker thresholds
// surfaced under `signals.circuit` in YAML. Zero values fall back
// to the documented defaults (3 consecutive failures, 5 min cooldown).
type CircuitConfig struct {
	FailThreshold int           `yaml:"fail_threshold"`
	OpenCooldown  time.Duration `yaml:"-"`
	OpenCooldownS string        `yaml:"open_cooldown"`
	// MaxOpenCooldown caps the capped-exponential open-cooldown backoff
	// (R097-B): a persistently-failing target is re-probed after at most
	// this long. Zero falls back to the package default (1h).
	MaxOpenCooldown  time.Duration `yaml:"-"`
	MaxOpenCooldownS string        `yaml:"max_open_cooldown"`
}

// RetentionConfig (R099) carries per-class retention thresholds.
// Zero values fall back to the flat `retention_days` setting, so a
// partial structured block (e.g. only LongDays) still inherits sane
// defaults for the other classes.
type RetentionConfig struct {
	ShortDays  int `yaml:"short_days"`
	MediumDays int `yaml:"medium_days"`
	LongDays   int `yaml:"long_days"`
}

// IsSet returns true when the operator supplied at least one
// retention class explicitly.
func (r RetentionConfig) IsSet() bool {
	return r.ShortDays > 0 || r.MediumDays > 0 || r.LongDays > 0
}

// DaysFor returns the configured day count for a retention class.
// `class` is the `pgqueries.RetentionClass` enum surface value
// ("short", "medium", "long"). Falls back to `defaultDays` when the
// class has no explicit value.
func (r RetentionConfig) DaysFor(class string, defaultDays int) int {
	switch class {
	case "short":
		if r.ShortDays > 0 {
			return r.ShortDays
		}
	case "medium":
		if r.MediumDays > 0 {
			return r.MediumDays
		}
	case "long":
		if r.LongDays > 0 {
			return r.LongDays
		}
	}
	return defaultDays
}

// MaxDays returns the largest configured retention so the snapshot-
// row pruner uses an envelope that doesn't drop snapshots whose
// long-class runs are still within retention.
func (r RetentionConfig) MaxDays(defaultDays int) int {
	out := defaultDays
	for _, v := range []int{r.ShortDays, r.MediumDays, r.LongDays} {
		if v > out {
			out = v
		}
	}
	return out
}

// R083 mode values.
const (
	ModeStandalone = "standalone"
	ModeManaged    = "managed"
)

// MinControlPlaneTokenLength is the floor for the R083 control-
// plane token. 32 chars matches the doc-stated minimum and is
// sufficient entropy for HMAC-equivalent strength.
const MinControlPlaneTokenLength = 32

type TargetConfig struct {
	Name            string `yaml:"name"`
	Host            string `yaml:"host"`
	Port            int    `yaml:"port"`
	DBName          string `yaml:"dbname"`
	User            string `yaml:"user"`
	SSLMode         string `yaml:"sslmode"`
	SSLRootCertFile string `yaml:"sslrootcert_file"`
	PasswordFile    string `yaml:"password_file"`
	PasswordEnv     string `yaml:"password_env"`
	PgpassFile      string `yaml:"pgpass_file"`
	Enabled         bool   `yaml:"enabled"`

	// TLSExplicitlyDisabled marks a target whose customer config.yaml set
	// `tls: false` (CCF-R009, customer-config-facade.md, Elevarq/Signals#1028)
	// — the explicit, owner-sanctioned opt-out to an UNENCRYPTED connection,
	// permitted in every environment including prod. It is set EXCLUSIVELY by
	// the facade parser: the yaml:"-" tag means the advanced signals.yaml
	// schema cannot express it (strict decoding rejects any attempted key as
	// unknown) and no environment variable sets it. ValidateStrict surfaces a
	// non-blocking security warning for each marked target; ValidateProdTLS
	// exempts ONLY the marked sslmode=disable combination from the prod
	// weak-TLS rejection — every unmarked weak mode keeps the existing rules.
	TLSExplicitlyDisabled bool `yaml:"-"`

	// Engine is the target's database engine identity (engine-identity.md,
	// EID-R001). Empty means PostgreSQL (see EffectiveEngine), preserving
	// existing configs. A non-empty value must appear in SupportedEngines or
	// ValidateStrict rejects it (EID-R002); the set grows as each engine's
	// collection backend lands.
	Engine string `yaml:"engine"`

	// AuthMethod selects the credential provider for this target
	// (credential-providers.md, #93). Empty means the default
	// password provider, preserving existing behavior. Non-empty
	// values must appear in SupportedAuthMethods or ValidateStrict
	// rejects the config (keystone FC001).
	AuthMethod string `yaml:"auth_method"`

	// Region is the AWS region of the target instance, consumed only
	// by the aws_rds_iam provider (SIGNALS-AUTH-AWS-, #94). Optional;
	// when empty the region is resolved from the environment / instance
	// metadata at connect time. See the AWS spec's region-resolution
	// decision.
	Region string `yaml:"region"`

	// AzureClientID is the client (application) ID of a user-assigned
	// managed identity, consumed only by the azure_entra provider
	// (SIGNALS-AUTH-AZURE-, #95). Optional; it disambiguates which
	// identity to use when a host carries more than one. When empty the
	// AZURE_CLIENT_ID environment variable is consulted, and failing that
	// the credential chain selects the system-assigned / single identity.
	// Not a secret: a client id is a public GUID.
	AzureClientID string `yaml:"azure_client_id"`

	// GCPImpersonateServiceAccount is the email of a Google service
	// account the collector should impersonate when minting Cloud SQL IAM
	// access tokens, consumed only by the gcp_cloudsql_iam provider
	// (SIGNALS-AUTH-GCP-, #96). Optional; when empty the ambient
	// Application Default Credentials identity is used directly. Not a
	// secret: a service-account email is a public identifier.
	GCPImpersonateServiceAccount string `yaml:"gcp_impersonate_service_account"`

	// SecretRef is the cloud secret-store reference for the secret_store
	// provider (SIGNALS-AUTH-SECRET-, #97): an AWS Secrets Manager ARN, an
	// AWS Systems Manager Parameter Store ARN, an Azure Key Vault secret URI,
	// or a GCP Secret Manager resource name.
	// Its shape selects the backend (InferSecretBackend). Required when
	// auth_method is secret_store (FC-SECRET-007). Not a secret: the
	// reference names, but does not contain, the credential.
	SecretRef string `yaml:"secret_ref"`

	// SecretJSONKey, when set, parses the fetched secret as a JSON object
	// and uses this key's string value as the password (e.g. "password" for
	// an AWS RDS-managed secret {"username":…,"password":…}). When empty the
	// fetched value is used verbatim. Consumed only by the secret_store
	// provider (#97).
	SecretJSONKey string `yaml:"secret_json_key"`

	// MaxCacheTTL bounds how long a fetched secret may be reused between
	// reconnects when the vault supplies no TTL/lease of its own
	// (SIGNALS-AUTH-SECRET-INV003). Optional; zero with no vault TTL
	// means re-fetch on every reconnect. MaxCacheTTLS is the YAML duration
	// string folded into MaxCacheTTL by parseDurations.
	MaxCacheTTL  time.Duration `yaml:"-"`
	MaxCacheTTLS string        `yaml:"max_cache_ttl"`

	// SSLCert / SSLKey are filesystem paths to the PEM client certificate and
	// private key for the mtls provider (SIGNALS-AUTH-MTLS-, #98). Both are
	// required when auth_method is mtls (FC-MTLS-001). The cert is presented
	// during the TLS handshake (certificate-kind credential); the key material
	// is never logged or exported (INV-MTLS-001).
	SSLCert string `yaml:"sslcert"`
	SSLKey  string `yaml:"sslkey"`

	// R098: per-target sensitivity profile. Empty / absent means
	// "inherit daemon-wide". See specifications/sensitivity-profiles.md.
	Collectors TargetCollectorConfig `yaml:"collectors"`
}

// TargetCollectorConfig carries the per-target sensitivity profile
// (R098). Empty value is equivalent to `profile: default`.
type TargetCollectorConfig struct {
	Profile string   `yaml:"profile"`
	Include []string `yaml:"include"`
	Exclude []string `yaml:"exclude"`
}

// R098 profile values.
const (
	ProfileDefault    = "default"
	ProfileRestricted = "restricted"
	ProfileCustom     = "custom"
)

// SupportedProfiles enumerates every valid value of
// TargetCollectorConfig.Profile (plus the empty default).
var SupportedProfiles = []string{"", ProfileDefault, ProfileRestricted, ProfileCustom}

// UnmarshalYAML decodes a TargetConfig with Enabled defaulting to true.
// Without this, an omitted `enabled:` key would deserialize to the zero
// value (false), silently disabling targets in configs that don't mention
// the field. Operators must use explicit `enabled: false` to disable a
// target.
func (t *TargetConfig) UnmarshalYAML(value *yaml.Node) error {
	type rawTarget TargetConfig
	raw := rawTarget{Enabled: true}
	if err := value.Decode(&raw); err != nil {
		return err
	}
	// CFG-R001 strict: value.Decode above is NOT KnownFields-aware (that only
	// applies to the top-level Decoder, and a custom UnmarshalYAML bypasses it),
	// so reject unknown/misspelled TARGET keys here. A silently-dropped
	// `username:` (schema `user:`) or `tls:` (schema `sslmode:`) produced the JKL
	// misleading-success failure. Name the offending key.
	var keyed map[string]yaml.Node
	if err := value.Decode(&keyed); err == nil {
		known := targetConfigYAMLKeys()
		for k := range keyed {
			if !known[k] {
				return fmt.Errorf("unknown target field %q — reject misspelled/unsupported keys "+
					"(the authoritative schema is features/signals/appendix-b-configuration-schema.md)", k)
			}
		}
	}
	*t = TargetConfig(raw)
	return nil
}

// targetConfigYAMLKeys returns the set of YAML field names a target may carry,
// derived from the TargetConfig struct tags so it stays in sync as fields are
// added. Tags of "-" (env-only / computed) are excluded.
func targetConfigYAMLKeys() map[string]bool {
	out := map[string]bool{}
	rt := reflect.TypeOf(TargetConfig{})
	for i := 0; i < rt.NumField(); i++ {
		tag := rt.Field(i).Tag.Get("yaml")
		if tag == "" || tag == "-" {
			continue
		}
		name := strings.Split(tag, ",")[0]
		if name != "" {
			out[name] = true
		}
	}
	return out
}

// SecretType returns the credential source type for display/storage.
func (t TargetConfig) SecretType() string {
	switch {
	case t.PasswordFile != "":
		return "FILE"
	case t.PasswordEnv != "":
		return "ENV"
	case t.PgpassFile != "":
		return "PGPASS"
	default:
		return "NONE"
	}
}

// CredentialSourceRef returns the non-secret reference for the credential
// source (the password_file / password_env / pgpass_file path). It is
// distinct from the secret_store SecretRef field, which names a cloud
// secret-store reference.
func (t TargetConfig) CredentialSourceRef() string {
	switch {
	case t.PasswordFile != "":
		return t.PasswordFile
	case t.PasswordEnv != "":
		return t.PasswordEnv
	case t.PgpassFile != "":
		return t.PgpassFile
	default:
		return ""
	}
}

// ConnIdentity returns a stable string identifying the target's connection
// (host:port/dbname@user) for hashing purposes, without any secrets.
func (t TargetConfig) ConnIdentity() string {
	port := t.Port
	if port == 0 {
		port = 5432
	}
	return fmt.Sprintf("%s:%d/%s@%s", t.Host, port, t.DBName, t.User)
}

// CredentialCacheIdentity returns the full identity a RESOLVED credential is
// cached under (#714 / F08, keystone NFR001). It extends ConnIdentity (the
// connection tuple) with the target name and EVERY credential-source selector,
// plus the cache policy, so that:
//
//   - two targets that share a connection tuple but resolve credentials from a
//     different source (different secret_ref / JSON key / Azure identity / GCP
//     impersonation / region) never share a cache entry — before #714 the key
//     was ConnIdentity+auth_method only, so the second target's resolution
//     returned the first target's credential; and
//   - a changed source or a changed max_cache_ttl yields a different key, so a
//     stale entry (old credential, old TTL) is never reused after an edit.
//
// It carries no secret VALUE — only the references/selectors that identify
// which secret to fetch — so it is safe to use as a map key and to log counts.
// Fields not relevant to a given auth method are empty and contribute a stable
// empty segment, so the key is well-defined for every method.
func (t TargetConfig) CredentialCacheIdentity() string {
	return strings.Join([]string{
		t.ConnIdentity(),
		t.Name,
		t.SecretRef,
		t.SecretJSONKey,
		t.AzureClientID,
		t.GCPImpersonateServiceAccount,
		t.Region,
		t.MaxCacheTTL.String(),
	}, "|")
}

// Auth-method values (credential-providers.md, #93). Only the methods
// this build implements appear in SupportedAuthMethods; methods named in
// the keystone but not yet built (e.g. gcp_cloudsql_iam) are rejected by
// ValidateStrict with an actionable error (keystone FC001).
const (
	AuthMethodPassword       = "password"
	AuthMethodAWSRDSIAM      = "aws_rds_iam"
	AuthMethodAzureEntra     = "azure_entra"
	AuthMethodGCPCloudSQLIAM = "gcp_cloudsql_iam"
	AuthMethodSecretStore    = "secret_store"
	AuthMethodMTLS           = "mtls"
)

// SupportedAuthMethods enumerates every auth_method this build can serve.
// The empty value is equivalent to AuthMethodPassword (see
// EffectiveAuthMethod) and is always accepted.
var SupportedAuthMethods = []string{AuthMethodPassword, AuthMethodAWSRDSIAM, AuthMethodAzureEntra, AuthMethodGCPCloudSQLIAM, AuthMethodSecretStore, AuthMethodMTLS}

// EffectiveAuthMethod returns the target's auth_method, defaulting an
// empty value to AuthMethodPassword so existing configs keep their
// current behavior (keystone NFR003).
func (t TargetConfig) EffectiveAuthMethod() string {
	if t.AuthMethod == "" {
		return AuthMethodPassword
	}
	return t.AuthMethod
}

// RequiresCredentialResolver reports whether connecting to this target needs
// the runtime credential resolver (#722 / F16) rather than the static
// password-by-reference DSN: the cloud-identity methods mint/fetch a credential
// (aws_rds_iam / azure_entra / gcp_cloudsql_iam / secret_store) and mtls applies
// a client certificate — none of which a password DSN carries. Password (and the
// empty default) connect via the DSN path, whose resolution errors are
// non-secret and actionable (e.g. "password_env FOO not set").
func (t TargetConfig) RequiresCredentialResolver() bool {
	switch t.EffectiveAuthMethod() {
	case AuthMethodAWSRDSIAM, AuthMethodAzureEntra, AuthMethodGCPCloudSQLIAM, AuthMethodSecretStore, AuthMethodMTLS:
		return true
	default:
		return false
	}
}

// Engine identity constants (engine-identity.md). All of these engines have a
// collection backend in this build and are live-qualified in CI
// (integration-{pg,timescaledb,mysql,mariadb,clickhouse,singlestore}): PostgreSQL
// (and TimescaleDB) on the pgx path; MySQL, MariaDB, and SingleStore over the
// shared MySQL wire protocol; ClickHouse over its native protocol. A single
// instance may collect from a heterogeneous mix simultaneously.
const (
	EnginePostgreSQL  = "postgresql"
	EngineSingleStore = "singlestore"
	EngineMySQL       = "mysql"
	EngineMariaDB     = "mariadb"
	EngineClickHouse  = "clickhouse"
)

// SupportedEngines enumerates every engine this build can actually collect.
// The empty value is equivalent to EnginePostgreSQL (see EffectiveEngine) and
// is always accepted. The set grows as each engine's backend is implemented;
// a configured engine outside it is rejected by ValidateStrict (EID-R002),
// never silently downgraded to PostgreSQL.
var SupportedEngines = []string{EnginePostgreSQL, EngineSingleStore, EngineMySQL, EngineMariaDB, EngineClickHouse}

// EffectiveEngine returns the target's engine, defaulting an empty value to
// EnginePostgreSQL so existing configs keep their current behavior
// (EID-R001, INV-EID-01).
func (t TargetConfig) EffectiveEngine() string {
	if t.Engine == "" {
		return EnginePostgreSQL
	}
	return t.Engine
}

// DefaultPortForEngine returns the protocol default port for an engine when a
// target leaves the port unset (#623, ECONN-R001). MySQL-wire engines (MySQL,
// MariaDB, SingleStore) share 3306; ClickHouse uses its native-protocol 9000;
// PostgreSQL (and empty/legacy) stays 5432. An explicitly configured port always
// wins over this default. Engine is never inferred the other way (ECONN-R004).
func DefaultPortForEngine(engine string) int {
	switch engine {
	case EngineMySQL, EngineMariaDB, EngineSingleStore:
		return 3306
	case EngineClickHouse:
		return 9000
	default: // postgresql or empty/legacy
		return 5432
	}
}

type APIConfig struct {
	ListenAddr    string        `yaml:"listen_addr"`
	ReadTimeout   time.Duration `yaml:"-"`
	ReadTimeoutS  string        `yaml:"read_timeout"`
	WriteTimeout  time.Duration `yaml:"-"`
	WriteTimeoutS string        `yaml:"write_timeout"`
	// Token / TokenFile are operator-supplied YAML inputs. Both
	// optional. TokenFile, when set, references a file containing the
	// token (matches the _FILE convention). At Load time the file is
	// read and folded into APIToken; ENV overrides (SIGNALS_API_TOKEN
	// and SIGNALS_API_TOKEN_FILE) apply on top. The resolved value
	// lives on APIToken; downstream consumers read APIToken only.
	Token     string `yaml:"token"`
	TokenFile string `yaml:"token_file"`
	APIToken  string `yaml:"-"`

	// TLS (R113). Optional daemon-terminated TLS for the HTTP API.
	// All-or-nothing: set both to serve HTTPS, neither to serve plain
	// HTTP (the loopback default). Setting exactly one is a hard
	// config error. Env overrides: SIGNALS_API_TLS_CERT_FILE /
	// SIGNALS_API_TLS_KEY_FILE.
	TLSCertFile string `yaml:"tls_cert_file"`
	TLSKeyFile  string `yaml:"tls_key_file"`
}

type DatabaseConfig struct {
	Path string `yaml:"path"`
	WAL  bool   `yaml:"wal"`
}

// DefaultConfig returns a Config with sensible defaults.
func DefaultConfig() Config {
	return Config{
		Env: "dev",
		Signals: SignalsConfig{
			PollInterval:         5 * time.Minute,
			PollIntervalS:        "5m",
			RetentionDays:        30,
			AuditRetentionDays:   90,
			LogLevel:             "info",
			LogJSON:              false,
			MaxConcurrentTargets: 4,
			MaxConcurrentExports: 2,
			TargetTimeout:        60 * time.Second,
			TargetTimeoutS:       "60s",
			QueryTimeout:         10 * time.Second,
			QueryTimeoutS:        "10s",
			QueryTimeoutGrace:    5 * time.Second,
			QueryTimeoutGraceS:   "5s",
			MaxQueryResultBytes:  32 << 20, // 32 MiB (#808)
			MinSnapshotInterval:  60 * time.Second,
			MinSnapshotIntervalS: "60s",
			MetricsEnabled:       false,
			MetricsPath:          "/metrics",
			Mode:                 ModeStandalone,
			// R075 (revised 2026-05, issue #6): collect-everything default.
			// High-sensitivity collectors (application-authored SQL
			// definitions + live pg_stat_activity statement text) run by
			// default; set this to false to opt OUT for privacy.
			HighSensitivityCollectorsEnabled: true,
		},
		API: APIConfig{
			ListenAddr:    "127.0.0.1:8081",
			ReadTimeout:   30 * time.Second,
			ReadTimeoutS:  "30s",
			WriteTimeout:  180 * time.Second,
			WriteTimeoutS: "180s",
		},
		Database: DatabaseConfig{
			Path: "/data/signals.db",
			WAL:  true,
		},
	}
}

// Load reads configuration from the given file path, then applies env overrides.
// A file named config.yaml (or discovered as such) is parsed as the customer
// facade (customer-config-facade.md, CCF-R001); any other file is the advanced
// signals.yaml schema (Appendix B). Both translate into the same in-memory
// Config and share the env-override / port-default / duration-parse tail below.
func Load(path string) (Config, error) {
	cfg := DefaultConfig()

	resolved, err := resolveConfigPath(path)
	if err != nil {
		return cfg, err
	}

	if resolved != "" {
		data, rerr := os.ReadFile(resolved)
		if rerr != nil {
			return cfg, fmt.Errorf("read config %s: %w", resolved, rerr)
		}
		if isFacadeContent(data) {
			// Customer facade (CCF-R001/R002): a document with a top-level
			// `databases:` key is parsed directly into the in-memory Config — no
			// generated signals.yaml is written (INV-CCF-03).
			cfg, err = loadCustomerConfig(data)
			if err != nil {
				return cfg, err
			}
		} else {
			// Strict decode (CFG-R001): an unknown or misspelled field is a HARD
			// error, not silently ignored. A silently-ignored `username:` (schema is
			// `user:`) or `tls:` (schema is `sslmode:`) produced a misleading
			// "successful" config whose target never connected — the JKL
			// installation failure class. KnownFields names the offending key.
			dec := yaml.NewDecoder(strings.NewReader(string(data)))
			dec.KnownFields(true)
			if derr := dec.Decode(&cfg); derr != nil {
				return cfg, fmt.Errorf("parse config %s: %w — reject unknown/misspelled fields; "+
					"the authoritative schema is features/signals/appendix-b-configuration-schema.md", resolved, derr)
			}
		}
	}

	if err := resolveAPITokenFromYAML(&cfg); err != nil {
		return cfg, err
	}

	if err := applyEnvOverrides(&cfg); err != nil {
		return cfg, err
	}

	if err := resolveDefaultsAndDurations(&cfg); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// resolveDefaultsAndDurations is the file-only part of the Load tail. Planning
// shares it without loading ambient overrides or reading token files.
func resolveDefaultsAndDurations(cfg *Config) error {
	// ECONN-R001: fill an unset port with the engine-aware default for EVERY
	// target (YAML and env), so the resolved target carries a truthful port and
	// YAML/env produce equivalent connection settings for equivalent values. An
	// explicitly configured port (non-zero) is left untouched.
	for i := range cfg.Targets {
		if cfg.Targets[i].Port == 0 {
			cfg.Targets[i].Port = DefaultPortForEngine(cfg.Targets[i].EffectiveEngine())
		}
	}

	return parseDurations(cfg)
}

// parseEnvInt returns the parsed integer for the given SIGNALS_* env
// variable, or an error if the value is set but not a valid integer.
// Empty/unset returns ok=false with no error.
func parseEnvInt(name string) (int, bool, error) {
	v := os.Getenv(name)
	if v == "" {
		return 0, false, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, false, fmt.Errorf("environment variable %s=%q is not a valid integer", name, v)
	}
	return n, true, nil
}

// parseEnvBool accepts "true"/"false"/"1"/"0" (case-insensitive). Any other
// non-empty value is a hard error so a typo like "yes" is not silently
// treated as false. Empty/unset returns ok=false with no error.
func parseEnvBool(name string) (bool, bool, error) {
	v := os.Getenv(name)
	if v == "" {
		return false, false, nil
	}
	switch strings.ToLower(v) {
	case "true", "1":
		return true, true, nil
	case "false", "0":
		return false, true, nil
	}
	return false, false, fmt.Errorf("environment variable %s=%q is not a valid boolean (expected true/false/1/0)", name, v)
}

// resolveAPITokenFromYAML folds the YAML `api.token_file` and
// `api.token` fields into APIConfig.APIToken. Precedence (lowest to
// highest, later overrides earlier): api.token, api.token_file. ENV
// overrides applied later in applyEnvOverrides win over both. Setting
// both api.token and api.token_file is a hard error so a deployment
// mistake does not silently pick one source over the other.
func resolveAPITokenFromYAML(cfg *Config) error {
	if cfg.API.Token != "" && cfg.API.TokenFile != "" {
		return fmt.Errorf("api.token and api.token_file are mutually exclusive — supply exactly one")
	}
	if cfg.API.TokenFile != "" {
		data, err := os.ReadFile(cfg.API.TokenFile)
		if err != nil {
			return fmt.Errorf("read api.token_file %s: %w", cfg.API.TokenFile, err)
		}
		cfg.API.APIToken = strings.TrimRight(string(data), "\n\r")
		return nil
	}
	if cfg.API.Token != "" {
		cfg.API.APIToken = cfg.API.Token
	}
	return nil
}

func applyEnvOverrides(cfg *Config) error {
	if v := os.Getenv("SIGNALS_ENV"); v != "" {
		cfg.Env = strings.ToLower(v)
	}
	if b, ok, err := parseEnvBool("SIGNALS_ALLOW_INSECURE_PG_TLS"); err != nil {
		return err
	} else if ok {
		cfg.AllowInsecurePgTLS = b
	}
	if b, ok, err := parseEnvBool("SIGNALS_ALLOW_UNSAFE_ROLE"); err != nil {
		return err
	} else if ok {
		cfg.AllowUnsafeRole = b
	}
	if v := os.Getenv("SIGNALS_POLL_INTERVAL"); v != "" {
		cfg.Signals.PollIntervalS = v
	}
	if v := os.Getenv("SIGNALS_SCHEDULE"); v != "" {
		cfg.Signals.Schedule = v
	}
	if v := os.Getenv("SIGNALS_SCHEDULE_TIMEZONE"); v != "" {
		cfg.Signals.ScheduleTimezone = v
	}
	if v := os.Getenv("SIGNALS_SCHEDULE_JITTER"); v != "" {
		cfg.Signals.ScheduleJitterS = v
	}
	if n, ok, err := parseEnvInt("SIGNALS_RETENTION_DAYS"); err != nil {
		return err
	} else if ok {
		cfg.Signals.RetentionDays = n
	}
	if v := os.Getenv("SIGNALS_LOG_LEVEL"); v != "" {
		cfg.Signals.LogLevel = strings.ToLower(v)
	}
	if b, ok, err := parseEnvBool("SIGNALS_LOG_JSON"); err != nil {
		return err
	} else if ok {
		cfg.Signals.LogJSON = b
	}
	if n, ok, err := parseEnvInt("SIGNALS_MAX_CONCURRENT_TARGETS"); err != nil {
		return err
	} else if ok {
		cfg.Signals.MaxConcurrentTargets = n
	}
	if v := os.Getenv("SIGNALS_TARGET_TIMEOUT"); v != "" {
		cfg.Signals.TargetTimeoutS = v
	}
	if v := os.Getenv("SIGNALS_QUERY_TIMEOUT"); v != "" {
		cfg.Signals.QueryTimeoutS = v
	}
	if v := os.Getenv("SIGNALS_MIN_SNAPSHOT_INTERVAL"); v != "" {
		// R091: env override. Same time-string format as
		// poll_interval; validation happens in the post-parse
		// validator (FC-10).
		cfg.Signals.MinSnapshotIntervalS = v
	}
	if v := os.Getenv("SIGNALS_LISTEN_ADDR"); v != "" {
		cfg.API.ListenAddr = v
	}
	if v := os.Getenv("SIGNALS_API_TLS_CERT_FILE"); v != "" {
		cfg.API.TLSCertFile = v
	}
	if v := os.Getenv("SIGNALS_API_TLS_KEY_FILE"); v != "" {
		cfg.API.TLSKeyFile = v
	}
	if v := os.Getenv("SIGNALS_DB_PATH"); v != "" {
		cfg.Database.Path = v
	}
	if v := os.Getenv("SIGNALS_WRITE_TIMEOUT"); v != "" {
		cfg.API.WriteTimeoutS = v
	}
	if v := os.Getenv("SIGNALS_API_TOKEN"); v != "" {
		cfg.API.APIToken = v
	}
	if b, ok, err := parseEnvBool("SIGNALS_HIGH_SENSITIVITY_COLLECTORS_ENABLED"); err != nil {
		return err
	} else if ok {
		cfg.Signals.HighSensitivityCollectorsEnabled = b
	}
	// #128: per-collector opt-in for pg_stats_array_range_v1.
	// Layered ON TOP of HighSensitivityCollectorsEnabled — both
	// must be true for the collector to run.
	if b, ok, err := parseEnvBool("SIGNALS_COLLECT_ARRAY_RANGE_HISTOGRAMS"); err != nil {
		return err
	} else if ok {
		cfg.Signals.CollectArrayRangeHistograms = b
	}
	if b, ok, err := parseEnvBool("SIGNALS_COLLECT_NORMALIZED_QUERY_TEXT"); err != nil {
		return err
	} else if ok {
		cfg.Signals.CollectNormalizedQueryText = b
	}
	if b, ok, err := parseEnvBool("SIGNALS_METRICS_ENABLED"); err != nil {
		return err
	} else if ok {
		cfg.Signals.MetricsEnabled = b
	}
	if v := os.Getenv("SIGNALS_METRICS_PATH"); v != "" {
		cfg.Signals.MetricsPath = v
	}
	// R083 — Mode B knobs.
	if v := os.Getenv("SIGNALS_MODE"); v != "" {
		cfg.Signals.Mode = strings.ToLower(v)
	}
	if v := os.Getenv("SIGNALS_CONTROL_PLANE_TOKEN_FILE"); v != "" {
		cfg.Signals.ControlPlaneTokenFile = v
	}
	if v := os.Getenv("SIGNALS_CONTROL_PLANE_TOKEN_ENV"); v != "" {
		cfg.Signals.ControlPlaneTokenEnv = v
	}
	// R080 — opt-in per-collector export view.
	if b, ok, err := parseEnvBool("SIGNALS_EXPORT_PER_COLLECTOR_FILES"); err != nil {
		return err
	} else if ok {
		cfg.Signals.ExportPerCollectorFiles = b
	}
	// #350/#403 — scheduled auto-export to a file location. The destination is
	// the switch; SIGNALS_EXPORT_ON_COLLECT is an explicit opt-out override.
	if b, ok, err := parseEnvBool("SIGNALS_EXPORT_ON_COLLECT"); err != nil {
		return err
	} else if ok {
		bb := b
		cfg.Signals.ExportOnCollect = &bb
	}
	if v := os.Getenv("SIGNALS_EXPORT_DEST"); v != "" {
		cfg.Signals.ExportDest = v
	}
	// #472 — S3 destination knobs (apply only when export_dest is an s3:// URI).
	if v := os.Getenv("SIGNALS_EXPORT_S3_REGION"); v != "" {
		cfg.Signals.ExportS3Region = v
	}
	if v := os.Getenv("SIGNALS_EXPORT_S3_KMS_KEY_ID"); v != "" {
		cfg.Signals.ExportS3KMSKeyID = v
	}
	if b, ok, err := parseEnvBool("SIGNALS_EXPORT_S3_DATE_PARTITION"); err != nil {
		return err
	} else if ok {
		cfg.Signals.ExportS3DatePartition = b
	}
	// #385 — bound the scheduled-export directory (0 = unbounded).
	if n, ok, err := parseEnvInt("SIGNALS_EXPORT_RETENTION_DAYS"); err != nil {
		return err
	} else if ok {
		cfg.Signals.ExportRetentionDays = n
	}
	if n, ok, err := parseEnvInt("SIGNALS_EXPORT_MAX_FILES"); err != nil {
		return err
	} else if ok {
		if n < 0 {
			return fmt.Errorf("SIGNALS_EXPORT_MAX_FILES must be a nonnegative integer")
		}
		cfg.Signals.ExportMaxFiles = n
	}
	// File takes precedence over the raw env var when both are set —
	// matches the _FILE convention used by the official postgres image.
	// A missing or unreadable file is a hard error so a deployment
	// mistake does not silently fall through to the weaker env-based
	// value.
	if v := os.Getenv("SIGNALS_API_TOKEN_FILE"); v != "" {
		data, err := os.ReadFile(v)
		if err != nil {
			return fmt.Errorf("read SIGNALS_API_TOKEN_FILE %s: %w", v, err)
		}
		cfg.API.APIToken = strings.TrimRight(string(data), "\n\r")
	}

	// Allow a single target via env (common for containers).
	if host := os.Getenv("SIGNALS_TARGET_HOST"); host != "" {
		name := os.Getenv("SIGNALS_TARGET_NAME")
		if name == "" {
			name = "default"
		}
		// SCH-R006 (#587): the environment path can express a non-PostgreSQL
		// engine. An omitted value defaults to PostgreSQL via EffectiveEngine
		// (backward compatible) — never an implicit SingleStore detection.
		engine := os.Getenv("SIGNALS_TARGET_ENGINE")
		// ECONN-R001: engine-aware default port when SIGNALS_TARGET_PORT is unset
		// (MySQL-wire 3306, ClickHouse 9000, PostgreSQL 5432). Explicit port wins.
		port := DefaultPortForEngine(engine)
		if n, ok, err := parseEnvInt("SIGNALS_TARGET_PORT"); err != nil {
			return err
		} else if ok {
			port = n
		}
		// ECONN-R002: default the database to `postgres` ONLY for PostgreSQL
		// (engine empty/omitted or postgresql). A non-PostgreSQL engine connects
		// server-wide for monitoring (fully-qualified system catalogs) and must
		// never silently borrow the PostgreSQL `postgres` database. An explicit
		// SIGNALS_TARGET_DBNAME is always honored (INV-ECONN-02).
		dbname := os.Getenv("SIGNALS_TARGET_DBNAME")
		if dbname == "" && (engine == "" || engine == EnginePostgreSQL) {
			dbname = "postgres"
		}
		tgt := TargetConfig{
			Name:            name,
			Host:            host,
			Port:            port,
			Engine:          engine,
			DBName:          dbname,
			User:            os.Getenv("SIGNALS_TARGET_USER"),
			SSLMode:         os.Getenv("SIGNALS_TARGET_SSLMODE"),
			SSLRootCertFile: os.Getenv("SIGNALS_TARGET_SSLROOTCERT_FILE"),
			PasswordFile:    os.Getenv("SIGNALS_TARGET_PASSWORD_FILE"),
			PasswordEnv:     os.Getenv("SIGNALS_TARGET_PASSWORD_ENV"),
			PgpassFile:      os.Getenv("SIGNALS_TARGET_PGPASS_FILE"),
			Enabled:         true,
		}
		cfg.Targets = append(cfg.Targets, tgt)
	}
	return nil
}

// ValidateStrict implements R076. It returns the list of non-fatal warnings
// (caller logs and continues) and a hard error that the caller must abort
// on. The hard / warn taxonomy is defined in
// `features/signals/appendix-b-configuration-schema.md`.
func ValidateStrict(cfg Config) (warnings []string, err error) {
	// Hard errors first; we still gather as many as we can find before
	// returning so the operator sees the full picture in one run.
	var hard []string

	if cfg.Database.Path == "" {
		hard = append(hard, "database.path is empty")
	}
	if cfg.API.ListenAddr == "" {
		hard = append(hard, "api.listen_addr is empty")
	}
	// R113: API TLS is all-or-nothing. A half-configured listener must
	// never silently fall back to cleartext.
	if (cfg.API.TLSCertFile == "") != (cfg.API.TLSKeyFile == "") {
		hard = append(hard, "api.tls_cert_file and api.tls_key_file must both be set or both be empty")
	}
	// poll_interval governs timing only in interval mode. When a cron
	// schedule is configured it replaces the ticker (#491, B3), so an
	// unset/zero poll_interval is not an error in that mode.
	if cfg.Signals.Schedule == "" && cfg.Signals.PollInterval <= 0 {
		hard = append(hard, "signals.poll_interval must be > 0")
	}
	// #491 — fail fast on an invalid schedule / timezone / jitter so the
	// daemon never starts in a half-configured scheduling state (B7,
	// INV-SCHED-02). schedule.New performs the exact cron + timezone parse the
	// collector will use.
	if cfg.Signals.Schedule != "" {
		if _, err := schedule.New(schedule.Options{
			Expr:     cfg.Signals.Schedule,
			Timezone: cfg.Signals.ScheduleTimezone,
			Jitter:   cfg.Signals.ScheduleJitter,
		}); err != nil {
			hard = append(hard, err.Error())
		}
	}
	if cfg.Signals.TargetTimeout <= 0 {
		hard = append(hard, "signals.target_timeout must be > 0")
	}
	if cfg.Signals.QueryTimeout <= 0 {
		hard = append(hard, "signals.query_timeout must be > 0")
	}
	// query_timeout_grace is optional: a negative value is a hard error,
	// but 0 (unset) is accepted and falls back to the built-in default
	// (collector.WithQueryTimeoutGrace ignores a non-positive value). This
	// keeps the SIGNALS-R128 backstop margin a tuning knob, not a required
	// field.
	if cfg.Signals.QueryTimeoutGrace < 0 {
		hard = append(hard, "signals.query_timeout_grace must be >= 0")
	}
	// #31: SIGNALS_ALLOW_UNSAFE_ROLE bypasses the superuser /
	// replication / bypassrls role-safety hard-stop — an evaluation-only
	// escape hatch. It is refused in env=prod, matching the parity block
	// on SIGNALS_ALLOW_INSECURE_PG_TLS below: a production deployment must
	// never silently collect through an over-privileged role.
	if cfg.Env == "prod" && cfg.AllowUnsafeRole {
		hard = append(hard, "SIGNALS_ALLOW_UNSAFE_ROLE is not permitted in env=prod; it bypasses the superuser/replication/bypassrls role-safety check — run collection as a least-privilege (NOSUPERUSER) role instead")
	}
	// FC-808: a negative max_query_result_bytes is a config error. 0 (or
	// unset-then-defaulted) disables the per-run payload cap; a positive
	// value bounds each run's encoded query_results payload (#808).
	if cfg.Signals.MaxQueryResultBytes < 0 {
		hard = append(hard, fmt.Sprintf(
			"signals.max_query_result_bytes must be >= 0 (got %d); 0 disables the cap, a positive value bounds a run's payload — see SIGNALS-R808/FC-808",
			cfg.Signals.MaxQueryResultBytes,
		))
	}
	// FC-10 (R091): zero or negative min_snapshot_interval is not
	// supported in v1.x. Disabling the protection would defeat the
	// rule entirely; operators who genuinely want every poll to
	// result in a collection set poll_interval >= min_snapshot_interval.
	if cfg.Signals.MinSnapshotInterval <= 0 {
		hard = append(hard, fmt.Sprintf(
			"signals.min_snapshot_interval must be > 0 (got %v); see SIGNALS-R091/FC-10",
			cfg.Signals.MinSnapshotInterval,
		))
	}
	// post-0.3.1 M-004: any non-positive RetentionDays disables
	// cleanup (cleanup() returns immediately). It's a warning, not a
	// hard error — operators sometimes legitimately want indefinite
	// retention pinned at the daemon and rely on external pruning.

	// R097 circuit thresholds: zero falls back to package defaults.
	// Negative is operator-typo territory and would silently be
	// rewritten to the default — reject explicitly (issue #90).
	if cfg.Signals.Circuit.FailThreshold < 0 {
		hard = append(hard, fmt.Sprintf(
			"signals.circuit.fail_threshold must be >= 0 (got %d); use 0 for default",
			cfg.Signals.Circuit.FailThreshold))
	}
	if cfg.Signals.Circuit.OpenCooldown < 0 {
		hard = append(hard, fmt.Sprintf(
			"signals.circuit.open_cooldown must be >= 0 (got %s); use 0 for default",
			cfg.Signals.Circuit.OpenCooldown))
	}
	if cfg.Signals.Circuit.MaxOpenCooldown < 0 {
		hard = append(hard, fmt.Sprintf(
			"signals.circuit.max_open_cooldown must be >= 0 (got %s); use 0 for default",
			cfg.Signals.Circuit.MaxOpenCooldown))
	}

	// R099: structured retention block + flat retention_days are
	// mutually exclusive (FC-21). Either form alone is fine; both
	// together is a configuration smell that fails fast.
	if cfg.Signals.RetentionDays > 0 && cfg.Signals.Retention.IsSet() {
		hard = append(hard,
			"signals.retention_days and signals.retention.* are mutually exclusive — pick one")
	}
	for _, classDays := range []struct {
		name string
		v    int
	}{
		{"short_days", cfg.Signals.Retention.ShortDays},
		{"medium_days", cfg.Signals.Retention.MediumDays},
		{"long_days", cfg.Signals.Retention.LongDays},
	} {
		if classDays.v < 0 {
			hard = append(hard, fmt.Sprintf(
				"signals.retention.%s must be >= 0 (got %d)", classDays.name, classDays.v))
		}
	}

	if cfg.Signals.MetricsEnabled {
		path := cfg.Signals.MetricsPath
		switch {
		case !strings.HasPrefix(path, "/"):
			hard = append(hard, fmt.Sprintf("signals.metrics_path %q must start with /", path))
		case path == "/health" || path == "/livez" || path == "/readyz":
			hard = append(hard, fmt.Sprintf("signals.metrics_path %q is reserved for liveness/readiness probes", path))
		case path == "/status" || path == "/collect/now" || path == "/export":
			hard = append(hard, fmt.Sprintf("signals.metrics_path %q collides with an existing API path", path))
		}
	}

	// R083: mode + control-plane token configuration. Cross-token
	// equality and length checks happen later in ValidateModeBTokens
	// because they need the resolved api.token, which is generated
	// after Load returns.
	switch cfg.Signals.Mode {
	case "", ModeStandalone, ModeManaged:
		// allowed (empty == standalone via default)
	default:
		hard = append(hard, fmt.Sprintf("signals.mode %q must be %q or %q", cfg.Signals.Mode, ModeStandalone, ModeManaged))
	}
	if cfg.Signals.ControlPlaneTokenFile != "" && cfg.Signals.ControlPlaneTokenEnv != "" {
		hard = append(hard, "signals.control_plane_token_file and signals.control_plane_token_env are mutually exclusive — pick one")
	}
	if cfg.Signals.Mode == ModeManaged &&
		cfg.Signals.ControlPlaneTokenFile == "" &&
		cfg.Signals.ControlPlaneTokenEnv == "" {
		hard = append(hard, `signals.mode is "managed" but no control-plane token is configured (set control_plane_token_file or control_plane_token_env)`)
	}

	seen := make(map[string]int, len(cfg.Targets))
	for i, t := range cfg.Targets {
		if t.Name == "" {
			hard = append(hard, fmt.Sprintf("target[%d]: name is required", i))
		} else if prev, ok := seen[t.Name]; ok {
			hard = append(hard, fmt.Sprintf("target[%d] (%s): duplicate name (also at target[%d])", i, t.Name, prev))
		} else {
			seen[t.Name] = i
		}
		// EID-R002: a configured engine must be one this build can collect.
		// Fail-closed — never silently downgrade an unsupported engine to
		// PostgreSQL. Empty is fine (EffectiveEngine defaults it).
		if t.Engine != "" {
			ok := false
			for _, e := range SupportedEngines {
				if t.Engine == e {
					ok = true
					break
				}
			}
			if !ok {
				hard = append(hard, fmt.Sprintf("target[%d] (%s): engine %q is not supported by this build (supported: %s)", i, t.Name, t.Engine, strings.Join(SupportedEngines, ", ")))
			}
		}
		if t.Host == "" {
			hard = append(hard, fmt.Sprintf("target[%d] (%s): host is required", i, t.Name))
		}
		if t.User == "" {
			hard = append(hard, fmt.Sprintf("target[%d] (%s): user is required", i, t.Name))
		}
		// ECONN-R003: dbname is required only for PostgreSQL (which needs a
		// database to connect). Non-PostgreSQL engines connect server-wide for
		// monitoring (fully-qualified system catalogs), so an empty dbname is
		// valid — never borrow the PostgreSQL `postgres` default to satisfy this.
		if t.DBName == "" && t.EffectiveEngine() == EnginePostgreSQL {
			hard = append(hard, fmt.Sprintf("target[%d] (%s): dbname is required for PostgreSQL", i, t.Name))
		}
		secretCount := 0
		if t.PasswordFile != "" {
			secretCount++
		}
		if t.PasswordEnv != "" {
			secretCount++
		}
		if t.PgpassFile != "" {
			secretCount++
		}
		if secretCount > 1 {
			hard = append(hard, fmt.Sprintf("target[%d] (%s): specify at most one of password_file, password_env, pgpass_file", i, t.Name))
		}
		// post-0.3.1 M-006: reject sslmode values outside the
		// libpq enum. Empty is allowed — libpq applies its default.
		if t.SSLMode != "" && !validSSLModes[t.SSLMode] {
			hard = append(hard, fmt.Sprintf("target[%d] (%s): sslmode %q is not a valid libpq value; use disable, allow, prefer, require, verify-ca, or verify-full", i, t.Name, t.SSLMode))
		}

		// Credential-provider validation (credential-providers.md #93;
		// aws_rds_iam #94). Only methods in SupportedAuthMethods are
		// served by this build.
		switch t.EffectiveAuthMethod() {
		case AuthMethodPassword:
			// Default password provider — existing behavior, no extra rules.
		case AuthMethodAWSRDSIAM:
			// FC-AWS-003: token auth is passwordless — reject any stored
			// password source on the target.
			if secretCount > 0 {
				hard = append(hard, fmt.Sprintf("target[%d] (%s): auth_method %q is passwordless — remove password_file, password_env, and pgpass_file", i, t.Name, AuthMethodAWSRDSIAM))
			}
			// FC-AWS-004: the IAM token must only traverse a fully
			// verified TLS channel, in every environment.
			if t.SSLMode != "verify-full" {
				hard = append(hard, fmt.Sprintf("target[%d] (%s): auth_method %q requires sslmode=verify-full (got %q)", i, t.Name, AuthMethodAWSRDSIAM, t.SSLMode))
			}
			// Region-resolution decision: a missing config+env region is
			// a startup WARNING only (fail-soft); the target is failed at
			// connect time (FC-AWS-005) if it still cannot be resolved.
			if t.Region == "" && os.Getenv("AWS_REGION") == "" && os.Getenv("AWS_DEFAULT_REGION") == "" {
				warnings = append(warnings, fmt.Sprintf("target[%d] (%s): auth_method %q has no region configured and AWS_REGION/AWS_DEFAULT_REGION are unset; region will be resolved from instance metadata at connect time", i, t.Name, AuthMethodAWSRDSIAM))
			}
		case AuthMethodAzureEntra:
			// FC-AZURE-003: token auth is passwordless — reject any stored
			// password source on the target.
			if secretCount > 0 {
				hard = append(hard, fmt.Sprintf("target[%d] (%s): auth_method %q is passwordless — remove password_file, password_env, and pgpass_file", i, t.Name, AuthMethodAzureEntra))
			}
			// FC-AZURE-004: the Entra token must only traverse a fully
			// verified TLS channel, in every environment.
			if t.SSLMode != "verify-full" {
				hard = append(hard, fmt.Sprintf("target[%d] (%s): auth_method %q requires sslmode=verify-full (got %q)", i, t.Name, AuthMethodAzureEntra, t.SSLMode))
			}
			// Identity resolution is deliberately NOT validated at startup:
			// a missing azure_client_id is the common case (single /
			// system-assigned identity), and an undiscoverable or ambiguous
			// identity is a connect-time, target-scoped failure (FC-AZURE-005),
			// not a whole-collector startup failure.
		case AuthMethodGCPCloudSQLIAM:
			// FC-GCP-003: token auth is passwordless — reject any stored
			// password source on the target.
			if secretCount > 0 {
				hard = append(hard, fmt.Sprintf("target[%d] (%s): auth_method %q is passwordless — remove password_file, password_env, and pgpass_file", i, t.Name, AuthMethodGCPCloudSQLIAM))
			}
			// FC-GCP-004: the Cloud SQL IAM access token must only traverse a
			// fully verified TLS channel (direct libpq path), in every
			// environment.
			if t.SSLMode != "verify-full" {
				hard = append(hard, fmt.Sprintf("target[%d] (%s): auth_method %q requires sslmode=verify-full (got %q)", i, t.Name, AuthMethodGCPCloudSQLIAM, t.SSLMode))
			}
			// Identity resolution is deliberately NOT validated at startup:
			// a missing gcp_impersonate_service_account is the common case
			// (ambient ADC identity), and an undiscoverable identity or a
			// denied impersonation is a connect-time, target-scoped failure
			// (FC-GCP-005), not a whole-collector startup failure.
		case AuthMethodSecretStore:
			// FC-SECRET-005: the password comes only from the vault — reject
			// any inline password source on the target.
			if secretCount > 0 {
				hard = append(hard, fmt.Sprintf("target[%d] (%s): auth_method %q does not take an inline password source — remove password_file, password_env, and pgpass_file; the password comes from the vault", i, t.Name, AuthMethodSecretStore))
			}
			// FC-SECRET-006: the fetched secret must only traverse a fully
			// verified TLS channel, in every environment.
			if t.SSLMode != "verify-full" {
				hard = append(hard, fmt.Sprintf("target[%d] (%s): auth_method %q requires sslmode=verify-full (got %q)", i, t.Name, AuthMethodSecretStore, t.SSLMode))
			}
			// FC-SECRET-007: secret_ref is required and must match one of the
			// three accepted shapes (the shape selects the backend).
			if t.SecretRef == "" {
				hard = append(hard, fmt.Sprintf("target[%d] (%s): auth_method %q requires secret_ref; %s", i, t.Name, AuthMethodSecretStore, secretRefForms))
			} else if _, err := InferSecretBackend(t.SecretRef); err != nil {
				hard = append(hard, fmt.Sprintf("target[%d] (%s): auth_method %q: %v", i, t.Name, AuthMethodSecretStore, err))
			}
			// Identity resolution is deliberately NOT validated at startup:
			// an undiscoverable workload identity for the vault is a
			// connect-time, target-scoped failure (FC-SECRET-002), not a
			// whole-collector startup failure.
		case AuthMethodMTLS:
			// FC-MTLS-005: mTLS authenticates by certificate — reject any
			// inline password source on the target.
			if secretCount > 0 {
				hard = append(hard, fmt.Sprintf("target[%d] (%s): auth_method %q authenticates by client certificate — remove password_file, password_env, and pgpass_file", i, t.Name, AuthMethodMTLS))
			}
			// FC-MTLS-004: a client certificate must only be presented over a
			// fully verified TLS channel, in every environment (presenting it
			// to an unverified server risks disclosing it to an impostor).
			if t.SSLMode != "verify-full" {
				hard = append(hard, fmt.Sprintf("target[%d] (%s): auth_method %q requires sslmode=verify-full (got %q)", i, t.Name, AuthMethodMTLS, t.SSLMode))
			}
			// FC-MTLS-001: both sslcert and sslkey are required.
			if t.SSLCert == "" || t.SSLKey == "" {
				hard = append(hard, fmt.Sprintf("target[%d] (%s): auth_method %q requires both sslcert and sslkey", i, t.Name, AuthMethodMTLS))
			}
			// The sslkey is read at connect time; an encrypted key is rejected
			// then (FC-MTLS-003), not at startup — encrypted keys are unsupported.
		default:
			hard = append(hard, fmt.Sprintf("target[%d] (%s): auth_method %q is not supported by this build (supported: %s)", i, t.Name, t.AuthMethod, strings.Join(SupportedAuthMethods, ", ")))
		}
	}

	// Warnings.
	if cfg.Signals.PollInterval > 0 && cfg.Signals.PollInterval < 30*time.Second {
		warnings = append(warnings, fmt.Sprintf("signals.poll_interval is very short (%s); minimum recommended is 30s", cfg.Signals.PollInterval))
	}
	if cfg.Signals.RetentionDays <= 0 && !cfg.Signals.Retention.IsSet() {
		// post-0.3.1 M-004: align warning text with the
		// #443: only warn when retention is TRULY disabled — the
		// structured `retention:` block also drives cleanup(), so a
		// zero flat retention_days with a structured block set is not
		// unbounded (cleanup() at collector.go returns early only when
		// both are unset). Warning here otherwise false-fired for
		// structured-retention deployments.
		// implementation. cleanup() returns immediately when
		// RetentionDays <= 0, i.e. snapshots and query_runs are
		// retained forever — the previous warning falsely claimed
		// the next cycle would delete them.
		warnings = append(warnings, "signals.retention_days <= 0; cleanup is disabled — snapshots and query runs will be retained until the daemon disk fills up")
	}
	if len(cfg.Targets) == 0 {
		warnings = append(warnings, "no targets configured; the collector will start but have nothing to collect")
	}
	// #403 — the destination is the switch for the scheduled export. Catch the
	// two mismatches so a misconfigured push is loud, not silent.
	if cfg.Signals.ExportOnCollect != nil && *cfg.Signals.ExportOnCollect && cfg.Signals.ExportDest == "" {
		warnings = append(warnings, "signals.export_on_collect is enabled but signals.export_dest is empty; nothing will be pushed — set export_dest (the destination is the switch)")
	}
	if cfg.Signals.ExportOnCollect != nil && !*cfg.Signals.ExportOnCollect && cfg.Signals.ExportDest != "" {
		warnings = append(warnings, "signals.export_dest is set but signals.export_on_collect is false; the scheduled directory-push is suppressed (data is still available via GET /export)")
	}
	// #472 — an s3:// export destination must parse; a malformed URI fails
	// loud at startup rather than silently never delivering.
	if cfg.Signals.ExportDestIsS3() {
		if _, _, err := ParseExportS3(cfg.Signals.ExportDest); err != nil {
			hard = append(hard, fmt.Sprintf("signals.export_dest: %v", err))
		}
		if cfg.Signals.ExportRetentionDays > 0 || cfg.Signals.ExportMaxFiles > 0 {
			warnings = append(warnings, "signals.export_retention_days / export_max_files are ignored for an s3:// export_dest — S3 retention is an object-lifecycle rule, not a prune (#472)")
		}
	}
	for i, t := range cfg.Targets {
		if cfg.Env != "prod" && t.SSLMode == "prefer" {
			warnings = append(warnings, fmt.Sprintf("target[%d] (%s): sslmode=prefer does not verify server identity; consider verify-ca or verify-full", i, t.Name))
		}
		// CCF-R009 (#1028): an explicit facade `tls: false` is permitted in
		// every environment but is never silent — surface the security posture
		// per opted-out target. This is the non-blocking warning channel the
		// daemon logs at startup and on every reload (ValidateEffective runs
		// ValidateStrict on all install paths).
		if t.TLSExplicitlyDisabled && t.SSLMode == "disable" {
			warnings = append(warnings, fmt.Sprintf("target[%d] (%s): TLS is explicitly disabled (tls: false in config.yaml) — the connection to %s is UNENCRYPTED; credentials and collected data travel in cleartext on this network path", i, t.Name, t.Host))
		}
		// R098: per-target sensitivity profile validation (FC-19,
		// FC-20). Empty profile is allowed (= default).
		if t.Collectors.Profile != "" {
			valid := false
			for _, p := range SupportedProfiles {
				if t.Collectors.Profile == p {
					valid = true
					break
				}
			}
			if !valid {
				hard = append(hard, fmt.Sprintf(
					"target[%d] (%s): collectors.profile %q is invalid (supported: %s)",
					i, t.Name, t.Collectors.Profile, strings.Join(SupportedProfiles[1:], ", "),
				))
			}
		}
		if len(t.Collectors.Include) > 0 || len(t.Collectors.Exclude) > 0 {
			incSet := make(map[string]bool, len(t.Collectors.Include))
			for _, id := range t.Collectors.Include {
				incSet[id] = true
			}
			for _, id := range t.Collectors.Exclude {
				if incSet[id] {
					hard = append(hard, fmt.Sprintf(
						"target[%d] (%s): collector %q appears in both include and exclude",
						i, t.Name, id,
					))
				}
			}
		}
	}

	// #135: API bearer-token strength. The auto-generated token is
	// always strong (32 random bytes from crypto/rand); only
	// operator-supplied tokens can be weak. A weak control-plane
	// token undermines pause/resume/reload/export authorisation
	// regardless of TLS posture, so we fail-fast in prod and warn
	// in dev/lab.
	if cfg.API.APIToken != "" {
		if reason := WeakAPITokenReason(cfg.API.APIToken); reason != "" {
			msg := fmt.Sprintf("api.api_token: %s — supply a strong random secret (e.g. `openssl rand -base64 32`) via api.token / api.token_file in signals.yaml, or SIGNALS_API_TOKEN / SIGNALS_API_TOKEN_FILE", reason)
			if cfg.Env == "prod" {
				hard = append(hard, msg)
			} else {
				warnings = append(warnings, "non-prod env: "+msg)
			}
		}
	}

	if len(hard) > 0 {
		return warnings, fmt.Errorf("configuration is invalid:\n  - %s", strings.Join(hard, "\n  - "))
	}
	return warnings, nil
}

// APITokenMinLength is the minimum length the validator accepts on
// operator-supplied tokens (#135). 32 bytes is below the raw-bytes
// minimum the AC names (32 raw / 43 base64url / 64 hex); 32 chars
// covers the raw case AND reasonable formatted variants.
const APITokenMinLength = 32

// APITokenMinUniqueChars is the minimum distinct-character count the
// validator accepts on operator-supplied tokens (#135). Catches the
// "32-char-but-all-zeros" weak pattern that length alone would
// permit. Tuned so well-formed base64url / hex / random-bytes
// tokens always pass; "dev-token-padded-to-32-chars-aaaa" fails.
const APITokenMinUniqueChars = 8

// WeakAPITokenReason returns the closed human-readable reason why a
// token is rejected, or "" when the token passes the minimum
// strength rules (#135). Returns a non-empty string for: too-short,
// low-distinct-character-count.
//
// The reason MUST NOT include the token itself — the validator
// outputs flow into config-error logs which can be surfaced in
// dashboards or audit pipelines.
func WeakAPITokenReason(token string) string {
	if len(token) < APITokenMinLength {
		return fmt.Sprintf("token too short (%d chars; minimum %d)", len(token), APITokenMinLength)
	}
	uniq := make(map[rune]struct{})
	for _, r := range token {
		uniq[r] = struct{}{}
	}
	if len(uniq) < APITokenMinUniqueChars {
		return fmt.Sprintf("token entropy too low (%d distinct chars; minimum %d)", len(uniq), APITokenMinUniqueChars)
	}
	return ""
}

// Validate checks the Config for common issues, returning human-readable
// warnings. An empty slice means the config is healthy.
func Validate(cfg Config) []string {
	var issues []string

	if cfg.Signals.PollInterval < 10*time.Second {
		issues = append(issues, fmt.Sprintf("signals.poll_interval is very short (%s); minimum recommended is 30s", cfg.Signals.PollInterval))
	}
	if cfg.Signals.RetentionDays < 1 {
		issues = append(issues, "signals.retention_days <= 0; cleanup is disabled — snapshots and query runs will be retained indefinitely")
	}
	if cfg.Database.Path == "" {
		issues = append(issues, "database.path is empty")
	}
	if cfg.API.ListenAddr == "" {
		issues = append(issues, "api.listen_addr is empty")
	}
	if len(cfg.Targets) == 0 {
		issues = append(issues, "no targets configured; the collector will have nothing to collect")
	}
	for i, t := range cfg.Targets {
		if t.Name == "" {
			issues = append(issues, fmt.Sprintf("target[%d]: name is empty", i))
		}
		if t.Host == "" {
			issues = append(issues, fmt.Sprintf("target[%d] (%s): host is empty", i, t.Name))
		}
		if t.User == "" {
			issues = append(issues, fmt.Sprintf("target[%d] (%s): user is empty", i, t.Name))
		}
		if t.DBName == "" {
			issues = append(issues, fmt.Sprintf("target[%d] (%s): dbname is empty", i, t.Name))
		}
		// Reject multiple secret sources.
		secretCount := 0
		if t.PasswordFile != "" {
			secretCount++
		}
		if t.PasswordEnv != "" {
			secretCount++
		}
		if t.PgpassFile != "" {
			secretCount++
		}
		if secretCount > 1 {
			issues = append(issues, fmt.Sprintf("target[%d] (%s): specify at most one of password_file, password_env, pgpass_file", i, t.Name))
		}
		// Warn on weak sslmode.
		if t.SSLMode == "disable" || t.SSLMode == "allow" || t.SSLMode == "prefer" {
			issues = append(issues, fmt.Sprintf("target[%d] (%s): sslmode=%s is not recommended for production; consider require, verify-ca, or verify-full", i, t.Name, t.SSLMode))
		}
	}
	return issues
}

// validSSLModes is the canonical libpq enum. Any other value is a
// hard configuration error — silently accepting unknown strings would
// pass through to libpq and trigger an opaque connect-time failure
// per target. post-0.3.1 M-006.
var validSSLModes = map[string]bool{
	"disable":     true,
	"allow":       true,
	"prefer":      true,
	"require":     true,
	"verify-ca":   true,
	"verify-full": true,
}

// sslModeOrder is the canonical libpq enum in increasing-strength order, used
// to present the valid set to operators deterministically (e.g. the guided
// `connect auto --sslmode` validation error, #881).
var sslModeOrder = []string{"disable", "allow", "prefer", "require", "verify-ca", "verify-full"}

// ValidSSLMode reports whether m is a valid libpq sslmode value, exported so
// callers outside this package (e.g. the guided-connect orchestrator) validate
// against the single canonical enum rather than duplicating it (#881).
func ValidSSLMode(m string) bool { return validSSLModes[m] }

// SSLModeList returns the valid libpq sslmode values in canonical
// increasing-strength order, for presenting the set in a usage error (#881).
func SSLModeList() []string {
	out := make([]string, len(sslModeOrder))
	copy(out, sslModeOrder)
	return out
}

// weakSSLModes are sslmode values that do not provide adequate TLS
// guarantees against MITM. Only verify-ca and verify-full count as
// strong; require negotiates TLS but does not verify server identity.
var weakSSLModes = map[string]bool{
	"disable": true,
	"allow":   true,
	"prefer":  true,
	"require": true, // require does not verify server identity
}

// ValidateProdTLS enforces strict Postgres TLS requirements in production.
// In prod, all targets must use verify-ca or verify-full — rooted either in an
// explicit CA (sslrootcert_file) or, when none is configured, in the host
// system trust store (CCF-R008, customer-config-facade.md, #1018). The ONE
// exemption is the explicit customer-facade `tls: false` opt-out (CCF-R009,
// #1028): TLSExplicitlyDisabled + sslmode=disable is permitted in every
// environment — the facade alone grants it (no env var involved), and
// ValidateStrict emits the non-blocking security warning for it. In non-prod,
// SIGNALS_ALLOW_INSECURE_PG_TLS=true suppresses the weak-mode error.
// Returns nil if all checks pass.
func ValidateProdTLS(cfg Config) error {
	isProd := cfg.Env == "prod"

	for i, t := range cfg.Targets {
		if !t.Enabled {
			continue
		}

		mode := t.SSLMode
		if mode == "" {
			mode = "prefer" // libpq default
		}

		// CCF-R009 (#1028): the explicit per-target opt-out. Only the exact
		// marked sslmode=disable combination passes — the marker is set solely
		// by the facade parser, so no advanced-schema field and no environment
		// variable can reproduce this path. Any other weak mode (marked or
		// not) keeps the existing prod/dev rules below.
		if t.TLSExplicitlyDisabled && mode == "disable" {
			continue
		}

		if !weakSSLModes[mode] {
			// verify-ca or verify-full. An explicit sslrootcert_file pins a
			// private CA; an EMPTY sslrootcert_file means the host system trust
			// store (CCF-R008) — the chain (and, for verify-full, the hostname)
			// is still verified in full by every engine connect path, so both
			// root sources are acceptable in every environment. Before #1018
			// this was a hard "requires sslrootcert_file" error.
			continue
		}

		// Weak mode detected.
		if isProd {
			if cfg.AllowInsecurePgTLS {
				return fmt.Errorf("target[%d] (%s): SIGNALS_ALLOW_INSECURE_PG_TLS is not permitted in prod; use verify-ca or verify-full", i, t.Name)
			}
			return fmt.Errorf("target[%d] (%s): sslmode=%s is not allowed in prod; set sslmode=verify-full (with sslrootcert_file for a private CA, or no CA for the host system trust store)", i, t.Name, mode)
		}

		// Non-prod: allow with override, warn otherwise.
		if !cfg.AllowInsecurePgTLS {
			return fmt.Errorf("target[%d] (%s): sslmode=%s is insecure; set SIGNALS_ALLOW_INSECURE_PG_TLS=true to allow in %s environment", i, t.Name, mode, cfg.Env)
		}
	}

	return nil
}

// envRank orders the environment security policies from most permissive to
// strictest: dev (0) < lab (1) < prod (2). An unknown/empty env ranks as dev
// (the documented default) for ordering only — ValidateStrict/ValidateEffective
// still validate the literal value elsewhere.
func envRank(env string) int {
	switch env {
	case "prod":
		return 2
	case "lab":
		return 1
	default:
		return 0
	}
}

// strictestEnv returns whichever of the two environments carries the stronger
// security policy. Used by ValidateEffective to pin a reload to at least the
// running daemon's environment so a config-file edit cannot downgrade the live
// TLS / role policy (F05 / #711 / SIGNALS-R130).
func strictestEnv(a, b string) string {
	if envRank(a) >= envRank(b) {
		return a
	}
	return b
}

// ValidateEffective is the single authoritative validation applied before any
// configuration becomes the live/effective configuration — at startup and on
// every reload path (POST /reload, the SIGHUP handler, and the doctor
// config_valid (C1) diagnostic). It runs ValidateStrict and then
// ValidateProdTLS (SIGNALS-R130): before R130 the reload paths ran
// ValidateStrict only, so an env=prod + password-auth target edited to
// sslmode=disable passed strict validation and was installed as the next live
// target, defeating the production TLS policy during an ordinary reload.
//
// runningEnv is the environment the daemon started in (the immutable security
// policy). ValidateEffective validates under the STRICTEST of (runningEnv,
// cfg.Env) so a reload can never relax the environment — lowering env=prod to
// dev/lab in the file at reload time cannot slip an insecure-TLS or
// unsafe-role edit past the production gate. Raising the environment is
// honoured. At startup, pass cfg.Env (there is no prior policy to preserve).
func ValidateEffective(runningEnv string, cfg Config) (warnings []string, err error) {
	cfg.Env = strictestEnv(runningEnv, cfg.Env)
	warnings, err = ValidateStrict(cfg)
	if err != nil {
		return warnings, err
	}
	if err := ValidateProdTLS(cfg); err != nil {
		return warnings, err
	}
	return warnings, nil
}

// ResolveControlPlaneToken reads the configured Elevarq control-plane
// token (R083). It is called per authentication attempt by the auth
// middleware so rotating the file's contents takes effect on the
// next request — no daemon restart required. Returns empty string
// when mode != managed or when no source is configured (caller
// treats that as "control-plane auth disabled" without allocation).
//
// File source is preferred over env-var source. If both are set the
// file wins; ValidateStrict already rejects the both-set case at
// startup so this only matters under a lossy env reload.
func ResolveControlPlaneToken(s SignalsConfig) (string, error) {
	if s.Mode != ModeManaged {
		return "", nil
	}
	switch {
	case s.ControlPlaneTokenFile != "":
		data, err := os.ReadFile(s.ControlPlaneTokenFile)
		if err != nil {
			return "", fmt.Errorf("read control_plane_token_file: %w", err)
		}
		// Strip a single trailing newline pair — same convention as
		// the api.token file and pgpass handling.
		return strings.TrimRight(string(data), "\n\r"), nil
	case s.ControlPlaneTokenEnv != "":
		v, ok := os.LookupEnv(s.ControlPlaneTokenEnv)
		if !ok {
			return "", fmt.Errorf("env var %q referenced by control_plane_token_env is not set", s.ControlPlaneTokenEnv)
		}
		return v, nil
	}
	return "", nil
}

// ValidateModeBTokens runs the cross-token checks that depend on the
// resolved values of both tokens (R083): control-plane token length
// floor and distinctness from the API token. Called from main.go
// once both tokens are populated; not called when mode != managed.
//
// controlPlaneToken is the resolved control-plane token (i.e. the result of
// ResolveControlPlaneToken at startup). apiToken is the
// effective api.token after auto-generation.
func ValidateModeBTokens(cfg Config, apiToken, controlPlaneToken string) error {
	if cfg.Signals.Mode != ModeManaged {
		return nil
	}
	if controlPlaneToken == "" {
		return fmt.Errorf("signals.control_plane_token resolved to empty string — check the configured file or env var")
	}
	if len(controlPlaneToken) < MinControlPlaneTokenLength {
		return fmt.Errorf("signals.control_plane_token must be at least %d characters", MinControlPlaneTokenLength)
	}
	if subtle.ConstantTimeCompare([]byte(controlPlaneToken), []byte(apiToken)) == 1 {
		return fmt.Errorf("signals.control_plane_token must differ from api.token")
	}
	return nil
}

func parseDurations(cfg *Config) error {
	if cfg.Signals.PollIntervalS != "" {
		d, err := parseFlexDuration(cfg.Signals.PollIntervalS)
		if err != nil {
			return fmt.Errorf("parse signals.poll_interval %q: %w", cfg.Signals.PollIntervalS, err)
		}
		cfg.Signals.PollInterval = d
	}
	if cfg.API.ReadTimeoutS != "" {
		d, err := parseFlexDuration(cfg.API.ReadTimeoutS)
		if err != nil {
			return fmt.Errorf("parse api.read_timeout %q: %w", cfg.API.ReadTimeoutS, err)
		}
		cfg.API.ReadTimeout = d
	}
	if cfg.API.WriteTimeoutS != "" {
		d, err := parseFlexDuration(cfg.API.WriteTimeoutS)
		if err != nil {
			return fmt.Errorf("parse api.write_timeout %q: %w", cfg.API.WriteTimeoutS, err)
		}
		cfg.API.WriteTimeout = d
	}
	if cfg.Signals.TargetTimeoutS != "" {
		d, err := parseFlexDuration(cfg.Signals.TargetTimeoutS)
		if err != nil {
			return fmt.Errorf("parse signals.target_timeout %q: %w", cfg.Signals.TargetTimeoutS, err)
		}
		cfg.Signals.TargetTimeout = d
	}
	if cfg.Signals.QueryTimeoutS != "" {
		d, err := parseFlexDuration(cfg.Signals.QueryTimeoutS)
		if err != nil {
			return fmt.Errorf("parse signals.query_timeout %q: %w", cfg.Signals.QueryTimeoutS, err)
		}
		cfg.Signals.QueryTimeout = d
	}
	if cfg.Signals.QueryTimeoutGraceS != "" {
		d, err := parseFlexDuration(cfg.Signals.QueryTimeoutGraceS)
		if err != nil {
			return fmt.Errorf("parse signals.query_timeout_grace %q: %w", cfg.Signals.QueryTimeoutGraceS, err)
		}
		cfg.Signals.QueryTimeoutGrace = d
	}
	if cfg.Signals.MinSnapshotIntervalS != "" {
		d, err := parseFlexDuration(cfg.Signals.MinSnapshotIntervalS)
		if err != nil {
			return fmt.Errorf("parse signals.min_snapshot_interval %q: %w", cfg.Signals.MinSnapshotIntervalS, err)
		}
		cfg.Signals.MinSnapshotInterval = d
	}
	if cfg.Signals.Circuit.OpenCooldownS != "" {
		d, err := parseFlexDuration(cfg.Signals.Circuit.OpenCooldownS)
		if err != nil {
			return fmt.Errorf("parse signals.circuit.open_cooldown %q: %w", cfg.Signals.Circuit.OpenCooldownS, err)
		}
		cfg.Signals.Circuit.OpenCooldown = d
	}
	if cfg.Signals.Circuit.MaxOpenCooldownS != "" {
		d, err := parseFlexDuration(cfg.Signals.Circuit.MaxOpenCooldownS)
		if err != nil {
			return fmt.Errorf("parse signals.circuit.max_open_cooldown %q: %w", cfg.Signals.Circuit.MaxOpenCooldownS, err)
		}
		cfg.Signals.Circuit.MaxOpenCooldown = d
	}
	if cfg.Signals.ScheduleJitterS != "" {
		d, err := parseFlexDuration(cfg.Signals.ScheduleJitterS)
		if err != nil {
			return fmt.Errorf("parse signals.schedule_jitter %q: %w", cfg.Signals.ScheduleJitterS, err)
		}
		cfg.Signals.ScheduleJitter = d
	}
	// Per-target durations: secret_store max_cache_ttl (#97).
	for i := range cfg.Targets {
		if cfg.Targets[i].MaxCacheTTLS != "" {
			d, err := parseFlexDuration(cfg.Targets[i].MaxCacheTTLS)
			if err != nil {
				return fmt.Errorf("parse target[%d] (%s) max_cache_ttl %q: %w", i, cfg.Targets[i].Name, cfg.Targets[i].MaxCacheTTLS, err)
			}
			if d < 0 {
				return fmt.Errorf("target[%d] (%s): max_cache_ttl must be >= 0 (got %s)", i, cfg.Targets[i].Name, d)
			}
			cfg.Targets[i].MaxCacheTTL = d
		}
	}
	return nil
}
