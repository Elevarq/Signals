{{/*
signals.target.engine — validate a per-target engine value against the set
the daemon can actually collect (internal/config/config.go SupportedEngines,
EID-R002). Empty is accepted and means PostgreSQL (EffectiveEngine). A
non-empty value outside the set is a HARD render-time failure — the chart
NEVER silently downgrades an unknown engine to PostgreSQL (#976).

Call: {{ include "signals.target.engine" (dict "engine" .engine "name" .name) }}
Returns the engine string to render (or "" for the PostgreSQL default, which
the caller omits). Fails rendering on an unsupported value.
*/}}
{{- define "signals.target.engine" -}}
{{- $engine := .engine | default "" -}}
{{- $supported := list "postgresql" "singlestore" "mysql" "mariadb" "clickhouse" -}}
{{- if and $engine (not (has $engine $supported)) -}}
{{- fail (printf "target %q: engine %q is not supported — valid engines are %s (an empty engine means postgresql). See internal/config/config.go SupportedEngines / EID-R002." (.name | default "default") $engine (join ", " $supported)) -}}
{{- end -}}
{{- $engine -}}
{{- end -}}

{{/*
signals.target.defaultPort — engine-aware default connection port
(internal/config/config.go DefaultPortForEngine, ECONN-R001): MySQL-wire
engines (mysql/mariadb/singlestore) default to 3306, ClickHouse to 9000,
PostgreSQL (and empty/legacy) to 5432. An explicit port always wins; this is
only consulted when the target leaves `port` unset. Previously the chart
hard-defaulted every list target to 5432, so a MySQL target with no explicit
port rendered the wrong (PostgreSQL) port.

Call: {{ include "signals.target.defaultPort" .engine }}
*/}}
{{- define "signals.target.defaultPort" -}}
{{- $engine := . | default "" -}}
{{- if or (eq $engine "mysql") (eq $engine "mariadb") (eq $engine "singlestore") -}}
3306
{{- else if eq $engine "clickhouse" -}}
9000
{{- else -}}
5432
{{- end -}}
{{- end -}}

{{/*
signals.target.render — render ONE target entry into the signals.yaml
`targets:` list. Shared by the single `.Values.target` block and every
`.Values.targets[]` list entry so the two surfaces stay in lockstep and no
supported per-target field is silently dropped (#976).

Argument: a dict with
  target   — the normalized target value map (camelCase chart keys)
  password — optional dict {env: <VARNAME>, file: <PATH>, pgpass: <PATH>} for
             the password credential source; omit for passwordless methods.

Field -> schema mapping (internal/config/config.go TargetConfig):
  name/host/port/dbname/user/sslmode/engine/auth_method/region/
  azure_client_id/gcp_impersonate_service_account/secret_ref/secret_json_key/
  max_cache_ttl/sslrootcert_file/sslcert/sslkey/password_file/password_env/
  pgpass_file/enabled/collectors.{profile,include,exclude}

Engine drives the port and dbname defaults (ECONN-R001/R002): a non-PostgreSQL
target monitors server-wide and must NOT silently borrow the PostgreSQL
`postgres` database — only PostgreSQL (empty/legacy or postgresql) gets the
`postgres` dbname default. Only non-secret references/paths are ever rendered;
credential CONTENTS never enter the ConfigMap (INV-HMT-02).
*/}}
{{- define "signals.target.render" -}}
{{- $t := .target -}}
{{- $pw := .password | default dict -}}
{{- $engine := include "signals.target.engine" (dict "engine" $t.engine "name" $t.name) -}}
{{- $port := $t.port | default (include "signals.target.defaultPort" $engine) -}}
{{- $dbname := $t.dbname -}}
{{- if not $dbname -}}
{{- if or (not $engine) (eq $engine "postgresql") -}}
{{- $dbname = "postgres" -}}
{{- end -}}
{{- end -}}
- name: {{ $t.name }}
  host: {{ $t.host }}
  port: {{ $port }}
{{- if $dbname }}
  dbname: {{ $dbname }}
{{- end }}
  user: {{ $t.user | default "signals" }}
  sslmode: {{ $t.sslmode | default "prefer" }}
{{- if $engine }}
  engine: {{ $engine }}
{{- end }}
{{- with $t.sslRootCertFile }}
  sslrootcert_file: {{ . }}
{{- end }}
{{- with $t.authMethod }}
  auth_method: {{ . }}
{{- end }}
{{- with $t.region }}
  region: {{ . }}
{{- end }}
{{- with $t.azureClientId }}
  azure_client_id: {{ . }}
{{- end }}
{{- with $t.gcpImpersonateServiceAccount }}
  gcp_impersonate_service_account: {{ . }}
{{- end }}
{{- with $t.secretRef }}
  secret_ref: {{ . }}
{{- end }}
{{- with $t.secretJsonKey }}
  secret_json_key: {{ . }}
{{- end }}
{{- with $t.maxCacheTtl }}
  max_cache_ttl: {{ . }}
{{- end }}
{{- /*
  #330 — mTLS client-certificate auth. Only PATHS are rendered (sslcert /
  sslkey); the certificate and key CONTENTS never enter values or this
  ConfigMap. Mount the corresponding Kubernetes Secret via extraVolumes /
  extraVolumeMounts so the files land on disk, then point these paths at the
  mount. The schema requires cert+key when auth_method is mtls (FC-MTLS-001).
  The sslkey must be unencrypted — encrypted keys are unsupported (#654).
*/}}
{{- with $t.sslCertFile }}
  sslcert: {{ . }}
{{- end }}
{{- with $t.sslKeyFile }}
  sslkey: {{ . }}
{{- end }}
{{- /* Password credential source (file/env/pgpass). Only the NON-SECRET
       reference (the env var NAME or the file PATH) is rendered; the password
       value never enters the ConfigMap. Token/secret/mtls methods are
       passwordless (FC005) and pass no password dict. */}}
{{- with $pw.file }}
  password_file: {{ . }}
{{- end }}
{{- with $pw.env }}
  password_env: {{ . }}
{{- end }}
{{- with $pw.pgpass }}
  pgpass_file: {{ . }}
{{- end }}
{{- /* R098 per-target sensitivity profile. Empty/absent = inherit daemon-wide. */}}
{{- with $t.collectors }}
  collectors:
{{- with .profile }}
    profile: {{ . }}
{{- end }}
{{- with .include }}
    include:
{{- range . }}
      - {{ . }}
{{- end }}
{{- end }}
{{- with .exclude }}
    exclude:
{{- range . }}
      - {{ . }}
{{- end }}
{{- end }}
{{- end }}
{{- /* Explicit disable (UnmarshalYAML defaults enabled=true, so only render
       when the operator sets enabled: false — rendering `enabled: true` is a
       no-op but harmless; we omit it to keep the default target minimal). */}}
{{- if and (hasKey $t "enabled") (not $t.enabled) }}
  enabled: false
{{- end }}
{{- end -}}
