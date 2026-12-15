#!/bin/sh
# Elevarq Signals — standalone host installer (customer-install-mechanism.md, #1016).
#
# You edit ONE file: config.yaml (in this directory). This installer turns it
# into a running Signals deployment. You never edit Docker Compose, container
# paths, UIDs, or secret mounts, and you never run chown/chmod yourself.
#
# The Signals container always runs as a NON-ROOT user (uid 10001). Credentials
# are provisioned into a Docker-managed volume owned by that uid (via a one-shot
# helper container), so no host chown is needed and no secret is ever written to
# config.yaml, argv, shell history, logs, or diagnostics.
#
# Usage, run from THIS directory:
#   ./signals-install.sh up                 # provision missing credentials + start
#   ./signals-install.sh set-credential REF # (re)provision/rotate one credential
#   ./signals-install.sh status             # show deployment + collection status
#   ./signals-install.sh down               # stop (data + credentials are kept)
set -eu

CDPATH=''  # guard against an exported CDPATH altering `cd`
# Keep trailing newlines visible to the mount path check. Command substitution
# would otherwise strip them and could select a different configuration.
case "$0" in
	*/*) script_dir=${0%/*}/ ;;
	*) script_dir=. ;;
esac
INSTALL_DIR=$(cd -- "${script_dir}" && printf '%s/' "$PWD")
INSTALL_DIR=${INSTALL_DIR%/}
CONFIG="${INSTALL_DIR}/config.yaml"
STATE_DIR="${INSTALL_DIR}/.signals"
COMPOSE="${STATE_DIR}/docker-compose.yml"
CRED_VOLUME="signals-credentials"
DATA_VOLUME="signals-data"
CRED_MOUNT="/run/signals/credentials"
# Pinned, immutable release image. Override with SIGNALS_IMAGE for a specific
# digest/tag; the customer kit ships this preset.
IMAGE="${SIGNALS_IMAGE:-registry.elevarq.com/elevarq/signals:2.0.0-beta.5}"

log()  { printf '%s\n' "$*" >&2; }
die()  { printf 'error: %s\n' "$*" >&2; exit 1; }

require_tooling() {
	case "${INSTALL_DIR}" in
		*[!A-Za-z0-9._/-]* | *..*) die "Unsafe install directory. Use only letters, digits, dot, underscore, slash and hyphen, without .." ;;
	esac
	command -v docker >/dev/null 2>&1 || die "Docker is required but not found on PATH."
	if ! docker compose version >/dev/null 2>&1; then
		die "The Docker Compose plugin is required (docker compose). Install it and retry."
	fi
	[ -f "${CONFIG}" ] || die "config.yaml not found in ${INSTALL_DIR}. Create it, then re-run."
}

# valid_ref rejects any credential reference that is not a safe filename, so a
# crafted name can never escape the credentials volume or the helper container.
valid_ref() {
	case "$1" in
		*[!A-Za-z0-9._-]* | "" | . | *..*) return 1 ;;
		*) return 0 ;;
	esac
}

# read_plan evals the daemon's own view of config.yaml (reusing the facade
# loader inside the image) into SIGNALS_PLAN_* variables — never parsing YAML in
# shell. Values are single-quoted by the binary, so eval is injection-safe.
read_plan() {
	plan_sh=$(docker run --rm -v "${CONFIG}:/config.yaml:ro" "${IMAGE}" \
		signalsctl print-install-plan --config /config.yaml --format sh) \
		|| die "config.yaml is invalid (see the message above); nothing was started."
	eval "${plan_sh}"
}

# One-shot helpers run inside the pinned Signals image itself (Alpine userland):
# no third-party helper image, no extra registry dependency, nothing unpinned.
# The image's entrypoint is tini, so helpers set --entrypoint sh explicitly.
cred_exists() {
	docker run --rm --entrypoint sh -v "${CRED_VOLUME}:/creds:ro" "${IMAGE}" -c 'test -f "/creds/$1"' _ "$1" >/dev/null 2>&1
}

# preflight_probes implements CIM-R005: BEFORE anything is provisioned or
# started, validate — as the actual runtime identity (uid 10001), via a real
# access probe, never mode bits — that every referenced CA file is readable and
# that the export directory is writable. On failure: stop with the path, the
# uid, and the administrative fix. Nothing has been started or changed
# (INV-CIM-04), and no customer path is ever modified (INV-CIM-02).
preflight_probes() {
	for ca in ${SIGNALS_PLAN_CA_FILES}; do
		[ -f "${ca}" ] || die "CA file ${ca} must be a regular file on this host. Fix the path in config.yaml (defaults.ca_file / ca_file). Nothing was started."
		if ! docker run --rm --entrypoint sh -u 10001:10001 -v "${ca}:${ca}:ro" "${IMAGE}" \
			-c 'test -f "$1" && test -r "$1"' _ "${ca}" >/dev/null 2>&1; then
			die "CA file ${ca} is not readable by the Signals runtime user (uid 10001).
Fix (an administrator adjusts YOUR file; Signals never changes it): grant read, e.g. chmod o+r '${ca}'.
Nothing was started."
		fi
	done
	ed="${SIGNALS_PLAN_EXPORT_DIRECTORY}"
	[ -d "${ed}" ] || die "export_directory ${ed} does not exist on this host. Create it and make it writable by uid 10001, then re-run. Nothing was started."
	if ! docker run --rm --entrypoint sh -u 10001:10001 -v "${ed}:${ed}" "${IMAGE}" \
		-c 'f="$1/.signals-write-probe.$$" && : >"$f" && rm -f "$f"' _ "${ed}" >/dev/null 2>&1; then
		die "export_directory ${ed} is not writable by the Signals runtime user (uid 10001).
Fix (an administrator adjusts YOUR directory; Signals never changes it): e.g. chown 10001 '${ed}', or grant a group/ACL write.
Nothing was started."
	fi
	log "preflight OK: CA file(s) readable and ${ed} writable as uid 10001"
}

# provision_credential prompts WITHOUT echo and writes the secret into the
# credentials volume as mode 0600 owned by uid 10001, via a root one-shot
# container reading the secret from STDIN (never argv). The host user needs no
# root and no chown. The ref is passed as an argument, never interpolated.
provision_credential() {
	ref=$1
	valid_ref "${ref}" || die "unsafe credential reference: ${ref}"
	printf 'Password for database credential "%s": ' "${ref}" >&2
	old_stty=$(stty -g 2>/dev/null || echo "")
	if [ -n "${old_stty}" ]; then stty -echo 2>/dev/null || true; fi
	IFS= read -r secret || secret=""
	if [ -n "${old_stty}" ]; then stty "${old_stty}" 2>/dev/null || true; fi
	printf '\n' >&2
	[ -n "${secret}" ] || die "empty password for ${ref}; nothing was provisioned."
	# -u 0 because the pinned image defaults to uid 10001 and the chown to the
	# runtime uid needs root INSIDE this one-shot container only; the daemon
	# container never runs as root.
	printf '%s' "${secret}" | docker run --rm -i -u 0 --entrypoint sh -v "${CRED_VOLUME}:/creds" "${IMAGE}" \
		-c 'umask 077; r=$1; cat >"/creds/${r}.tmp" && chmod 600 "/creds/${r}.tmp" && chown 10001:10001 "/creds/${r}.tmp" && mv "/creds/${r}.tmp" "/creds/${r}"' _ "${ref}" \
		|| { unset secret; die "failed to provision credential ${ref}"; }
	unset secret
	log "provisioned credential \"${ref}\" (mode 0600, owned by the Signals runtime uid)"
}

ensure_volumes() {
	docker volume inspect "${CRED_VOLUME}" >/dev/null 2>&1 || docker volume create "${CRED_VOLUME}" >/dev/null
	docker volume inspect "${DATA_VOLUME}" >/dev/null 2>&1 || docker volume create "${DATA_VOLUME}" >/dev/null
}

# config_fingerprint prints the sha256 of config.yaml, computed inside the
# pinned image (Alpine userland sha256sum) so the installer needs no host
# hashing tool beyond Docker itself. Used by write_compose for CIM-R006.
config_fingerprint() {
	docker run --rm --entrypoint sh -v "${CONFIG}:/config.yaml:ro" "${IMAGE}" \
		-c 'sha256sum /config.yaml' | cut -d' ' -f1
}

# write_compose generates the internal Compose project. Customer-owned inputs
# (config.yaml, each CA file, the export directory) are bind-mounted at the SAME
# path the daemon expects, read-only where they are inputs. We never set a
# 'user:' override (the image already runs uid 10001) and never modify the
# ownership/permissions of any customer-owned path (INV-CIM-01/02).
#
# CIM-R006 (apply-on-edit): the service carries a label with the sha256 of
# config.yaml. Compose recreates a container only when the SERVICE definition
# changes — never when a bind-mounted file's content changes — so without this
# label an edited config.yaml would leave the old configuration running after
# `up`. With it, an edit changes the label, `docker compose up -d` converges by
# recreating the container (which re-reads config.yaml), and an UNCHANGED
# config.yaml yields the same label, so a no-change `up` leaves the running
# container untouched (idempotent, INV-CIM-04).
#
# Injection safety (CIM-R009): every path written below was validated by the
# plan (print-install-plan fails loud on anything outside [A-Za-z0-9._/-],
# including colons, spaces, newlines, and control characters), so no customer
# string can corrupt this YAML, inject a service directive, or mis-mount.
write_compose() {
	mkdir -p "${STATE_DIR}"
	cfg_sha=$(config_fingerprint)
	# Structural guard: the label value must be exactly a sha256 hex digest —
	# anything else (tool error text, empty) fails loud before it could ever
	# reach the generated YAML.
	case "${cfg_sha}" in
		*[!0-9a-f]* | "") die "could not fingerprint config.yaml (unexpected digest); nothing was started." ;;
	esac
	[ "${#cfg_sha}" -eq 64 ] || die "could not fingerprint config.yaml (unexpected digest length); nothing was started."
	{
		printf 'services:\n'
		printf '  signals:\n'
		printf '    image: %s\n' "${IMAGE}"
		printf '    pull_policy: missing\n'
		printf '    restart: unless-stopped\n'
		printf '    labels:\n'
		printf '      com.elevarq.signals.config-sha256: "%s"\n' "${cfg_sha}"
		printf '    environment:\n'
		printf '      SIGNALS_ENV: prod\n'
		printf '      SIGNALS_LISTEN_ADDR: "0.0.0.0:8081"\n'
		printf '      SIGNALS_LOG_JSON: "true"\n'
		printf '    volumes:\n'
		printf '      - %s:/etc/signals/config.yaml:ro\n' "${CONFIG}"
		printf '      - %s:%s:ro\n' "${CRED_VOLUME}" "${CRED_MOUNT}"
		printf '      - %s:/data\n' "${DATA_VOLUME}"
		# Shared storage: bind the customer's export_directory at the same path
		# the daemon writes to. Writability as uid 10001 was proven by
		# preflight_probes BEFORE start (CIM-R005); the daemon's EDW preflight
		# re-checks at startup as defense in depth (never chowned here).
		if [ -n "${SIGNALS_PLAN_EXPORT_DIRECTORY}" ]; then
			printf '      - %s:%s\n' "${SIGNALS_PLAN_EXPORT_DIRECTORY}" "${SIGNALS_PLAN_EXPORT_DIRECTORY}"
		fi
		# Each customer CA file is mounted read-only at its own path so the
		# daemon reads it there (verify-full). Readability as uid 10001 was
		# proven by preflight_probes before start.
		for ca in ${SIGNALS_PLAN_CA_FILES}; do
			printf '      - %s:%s:ro\n' "${ca}" "${ca}"
		done
		printf '    ports:\n'
		printf '      - "127.0.0.1:8081:8081"\n'
		printf 'volumes:\n'
		printf '  %s:\n    external: true\n' "${CRED_VOLUME}"
		printf '  %s:\n    external: true\n' "${DATA_VOLUME}"
	} > "${COMPOSE}"
}

cmd_up() {
	require_tooling
	read_plan
	# CIM-R005: validate customer inputs as uid 10001 BEFORE provisioning or
	# starting anything — a failed probe stops here, with nothing changed.
	preflight_probes
	ensure_volumes
	for ref in ${SIGNALS_PLAN_CREDENTIAL_REFS}; do
		if cred_exists "${ref}"; then
			log "credential \"${ref}\" already provisioned"
		else
			provision_credential "${ref}"
		fi
	done
	write_compose
	log "starting Signals..."
	docker compose -f "${COMPOSE}" up -d
	log "Signals is starting. Check status with: ./signals-install.sh status"
}

cmd_set_credential() {
	ref="${1:-}"
	[ -n "${ref}" ] || die "usage: ./signals-install.sh set-credential <reference>"
	require_tooling
	valid_ref "${ref}" || die "unsafe credential reference"
	read_plan
	ensure_volumes
	provision_credential "${ref}"
	if [ -f "${COMPOSE}" ]; then
		log "restarting Signals to pick up the rotated credential..."
		docker compose -f "${COMPOSE}" restart signals
	fi
}

cmd_status() {
	require_tooling
	[ -f "${COMPOSE}" ] || die "not installed yet; run ./signals-install.sh up first."
	docker compose -f "${COMPOSE}" ps
}

cmd_down() {
	require_tooling
	[ -f "${COMPOSE}" ] || die "nothing to stop."
	docker compose -f "${COMPOSE}" down
	log "Signals stopped. Data and credentials are retained; run 'up' to resume."
}

verb="${1:-}"
if [ "$#" -gt 0 ]; then shift; fi
case "${verb}" in
	up)             cmd_up "$@" ;;
	set-credential) cmd_set_credential "$@" ;;
	status)         cmd_status "$@" ;;
	down)           cmd_down "$@" ;;
	*)
		log "usage: ./signals-install.sh {up|set-credential <ref>|status|down}"
		exit 2
		;;
esac
