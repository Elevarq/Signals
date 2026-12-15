#!/bin/sh
# Elevarq Signals — standalone host installer (customer-install-mechanism.md, #1016).
#
# You edit ONE file: config.yaml (in this directory). This installer turns it
# into a running Signals deployment. You never edit Docker Compose, container
# paths, UIDs, or secret mounts, and you never run chown/chmod yourself.
#
# The Signals container always runs as a NON-ROOT user — the SELECTED runtime
# identity (runtime-identity.md, #1036): SIGNALS_UID:SIGNALS_GID, default
# 10001:10001, carrying the configurable share group ELEVARQ_SHARE_GID
# (default 2000) as a supplementary group for shared-storage access.
# Credentials are provisioned into a Docker-managed volume owned by that
# identity (via a one-shot helper container), so no host chown is needed and
# no secret is ever written to config.yaml, argv, shell history, logs, or
# diagnostics. Credential files are NEVER share-group readable.
#
# Set SIGNALS_IMAGE to the verified image reference supplied with the kit.
# Repeat the same identity settings when updating or rotating credentials.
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
# A frozen kit may insert a verified digest. Never default to an older image.
IMAGE="${SIGNALS_IMAGE:-}"
# Runtime identity knobs (runtime-identity.md RID-R007, #1036). The container
# runs as the SELECTED non-root identity; uid/gid 10001:10001 is only the
# default. ELEVARQ_SHARE_GID is the ONE share group that carries shared-storage
# (export_directory) access as a supplementary group — configurable, default
# 2000. These flow into the generated Compose `user:`/`group_add:`, the
# credential-file ownership, the volume provisioning, and the preflight probes.
SIGNALS_UID="${SIGNALS_UID:-10001}"
SIGNALS_GID="${SIGNALS_GID:-10001}"
ELEVARQ_SHARE_GID="${ELEVARQ_SHARE_GID:-2000}"

log()  { printf '%s\n' "$*" >&2; }
die()  { printf 'error: %s\n' "$*" >&2; exit 1; }

# The identity knobs become Compose directives, chown arguments, and docker -u
# flags — validate them as plain decimal ids and enforce the non-root contract
# (INV-CIM-01 / INV-RID-03) before any use.
valid_id() {
	case "$1" in
		*[!0-9]* | 0* | "") return 1 ;;
		*) [ "${#1}" -le 10 ] && [ "$1" -le 2147483647 ] ;;
	esac
}
validate_identity() {
	valid_id "${SIGNALS_UID}" || die "SIGNALS_UID must be a positive decimal uid, got: ${SIGNALS_UID}"
	valid_id "${SIGNALS_GID}" || die "SIGNALS_GID must be a positive decimal gid, got: ${SIGNALS_GID}"
	valid_id "${ELEVARQ_SHARE_GID}" || die "ELEVARQ_SHARE_GID must be a positive decimal gid, got: ${ELEVARQ_SHARE_GID}"
	[ "${SIGNALS_UID}" != "0" ] || die "SIGNALS_UID=0 is not supported: Signals never runs as root (runtime-identity.md INV-RID-03)."
}

require_tooling() {
	case "${INSTALL_DIR}" in
		*[!A-Za-z0-9._/-]* | *..*) die "Unsafe install directory. Use only letters, digits, dot, underscore, slash and hyphen, without .." ;;
	esac
	command -v docker >/dev/null 2>&1 || die "Docker is required but not found on PATH."
	if ! docker compose version >/dev/null 2>&1; then
		die "The Docker Compose plugin is required (docker compose). Install it and retry."
	fi
	[ -f "${CONFIG}" ] || die "config.yaml not found in ${INSTALL_DIR}. Create it, then re-run."
	validate_identity
	case "${verb}" in
		up|set-credential)
			case "${IMAGE}" in
				""|-*|*[!A-Za-z0-9._/:@-]*) die "Set SIGNALS_IMAGE to the verified Signals image reference." ;;
			esac
			# Match our own generated directives. Never run a root helper with
			# default IDs against an existing custom installation.
			if [ -f "${COMPOSE}" ]; then
				# Older generated projects inherited the fixed image UID.
				# Permit an in-place upgrade only with that identity.
				if [ "${verb}" = up ] && [ "${SIGNALS_UID}:${SIGNALS_GID}" = 10001:10001 ] &&
				   grep -Fxq "      - ${DATA_VOLUME}:/data" "${COMPOSE}" &&
				   ! grep -Fq '    user:' "${COMPOSE}"; then
					return 0
				fi
				if ! grep -Fxq "    user: \"${SIGNALS_UID}:${SIGNALS_GID}\"" "${COMPOSE}" ||
				   ! grep -Fxq "      - \"${ELEVARQ_SHARE_GID}\"" "${COMPOSE}"; then
					die "Settings do not match the installed identity in ${COMPOSE}. Set SIGNALS_UID, SIGNALS_GID and ELEVARQ_SHARE_GID to their original values. Nothing was changed."
				fi
			fi ;;
	esac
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
	plan_sh=$(docker run --rm -u "${SIGNALS_UID}:${SIGNALS_GID}" --group-add "${ELEVARQ_SHARE_GID}" -v "${CONFIG}:/config.yaml:ro" "${IMAGE}" \
		signalsctl print-install-plan --config /config.yaml --format sh) \
		|| die "config.yaml is invalid (see the message above); nothing was started."
	eval "${plan_sh}"
}

# One-shot helpers run inside the pinned Signals image itself (Alpine userland):
# no third-party helper image, no extra registry dependency, nothing unpinned.
# The image's entrypoint is tini, so helpers set --entrypoint sh explicitly.
cred_exists() {
	docker run --rm --entrypoint sh -u "${SIGNALS_UID}:${SIGNALS_GID}" --group-add "${ELEVARQ_SHARE_GID}" -v "${CRED_VOLUME}:/creds:ro" "${IMAGE}" -c 'test -f "/creds/$1" && test -r "/creds/$1"' _ "$1" >/dev/null 2>&1
}

# preflight_probes implements CIM-R005 (revised by #1036 / RID-R006): BEFORE
# anything is provisioned or started, validate — as the actual SELECTED runtime
# identity (uid:gid + the share group as a supplementary group), via a real
# access probe, never mode bits — that every referenced CA file is readable and
# that the export directory is writable. On failure: stop with the path, the
# uid, and the administrative fix (leading with the share-group remedy).
# Nothing has been started or changed (INV-CIM-04), and no customer path is
# ever modified (INV-CIM-02).
preflight_probes() {
	for ca in ${SIGNALS_PLAN_CA_FILES}; do
		[ -f "${ca}" ] || die "CA file ${ca} must be a regular file on this host. Fix the path in config.yaml (defaults.ca_file / ca_file). Nothing was started."
		if ! docker run --rm --entrypoint sh -u "${SIGNALS_UID}:${SIGNALS_GID}" --group-add "${ELEVARQ_SHARE_GID}" \
			-v "${ca}:${ca}:ro" "${IMAGE}" \
			-c 'test -f "$1" && test -r "$1"' _ "${ca}" >/dev/null 2>&1; then
			die "CA file ${ca} is not readable by the Signals runtime identity (uid ${SIGNALS_UID}).
Fix (an administrator adjusts YOUR file; Signals never changes it): grant read, e.g. chmod o+r '${ca}'.
Nothing was started."
		fi
	done
	ed="${SIGNALS_PLAN_EXPORT_DIRECTORY}"
	[ -d "${ed}" ] || die "export_directory ${ed} does not exist on this host. Create it and grant the Signals runtime identity (uid ${SIGNALS_UID}, share group ${ELEVARQ_SHARE_GID}) write access, then re-run. Nothing was started."
	if ! docker run --rm --entrypoint sh -u "${SIGNALS_UID}:${SIGNALS_GID}" --group-add "${ELEVARQ_SHARE_GID}" \
		-v "${ed}:${ed}" "${IMAGE}" \
		-c 'f=$(mktemp "$1/.signals-write-probe.XXXXXX") && rm -f "$f"' _ "${ed}" >/dev/null 2>&1; then
		die "export_directory ${ed} is not writable by the Signals runtime identity (uid ${SIGNALS_UID}, share group ${ELEVARQ_SHARE_GID}).
Fix (an administrator adjusts YOUR directory; Signals never changes it): share-group model, e.g. chgrp ${ELEVARQ_SHARE_GID} '${ed}' && chmod 2770 '${ed}' (consumers join the group too), or chown ${SIGNALS_UID} '${ed}', or grant an ACL write.
Nothing was started."
	fi
	log "preflight OK: CA file(s) readable and ${ed} writable as uid ${SIGNALS_UID} (share group ${ELEVARQ_SHARE_GID})"
}

# provision_credential prompts WITHOUT echo and writes the secret into the
# credentials volume as mode 0600 owned by the SELECTED runtime identity
# (CIM-R003 revised by #1036: credentials are read ONLY by Signals and are
# NEVER share-group readable), via a root one-shot container reading the
# secret from STDIN (never argv). The host user needs no root and no chown.
# The ref and the identity are passed as arguments, never interpolated.
provision_credential() {
	ref=$1
	valid_ref "${ref}" || die "unsafe credential reference: ${ref}"
	printf 'Password for database credential "%s": ' "${ref}" >&2
	if [ -t 0 ]; then
		old_stty=$(stty -g) || die "cannot read terminal settings"
		trap 'stty "$old_stty"; exit 1' HUP INT TERM
		stty -echo || die "cannot hide password input"
	fi
	IFS= read -r secret || secret=""
	if [ -t 0 ]; then
		stty "$old_stty" || die "cannot restore terminal settings"
		trap - HUP INT TERM
	fi
	printf '\n' >&2
	[ -n "${secret}" ] || die "empty password for ${ref}; nothing was provisioned."
	# -u 0 because the chown to the SELECTED runtime identity needs root INSIDE
	# this one-shot container only; the daemon container never runs as root
	# (INV-RID-03 — one-shot admin provisioning, not a root daemon).
	printf '%s' "${secret}" | docker run --rm -i -u 0 --entrypoint sh -v "${CRED_VOLUME}:/creds" "${IMAGE}" \
		-ec 'umask 077
			dest="/creds/$1"
			[ ! -d "$dest" ] && [ ! -L "$dest" ] || exit 1
			tmp=$(mktemp /creds/.signals-credential.XXXXXX)
			trap "rm -f \"$tmp\"" EXIT
			cat >"$tmp"
			[ -s "$tmp" ]
			chmod 600 "$tmp"
			chown "$2:$3" "$tmp"
			mv "$tmp" "$dest"
			trap - EXIT' \
		_ "${ref}" "${SIGNALS_UID}" "${SIGNALS_GID}" \
		|| { unset secret; die "failed to provision credential ${ref}"; }
	unset secret
	log "provisioned credential \"${ref}\" (mode 0600, owned by the Signals runtime identity ${SIGNALS_UID}:${SIGNALS_GID})"
}

# ensure_volumes creates the installer-owned volumes and provisions their
# ownership for the SELECTED identity via a root one-shot (RID-R005 — the one
# mechanism for both storages; installer-owned storage only, never a customer
# path, INV-CIM-02):
#   - data volume: owned <uid>:<share-gid>, setgid group-writable 2770, so the
#     internal store works under the default identity AND any custom identity
#     that joins the share group (the image default 10001:2000 covers only the
#     default knobs; this re-provisions for custom ones). Store files inside
#     stay 0600 owner-only (SAR-R001).
#   - credentials volume: owned <uid>:<gid>, mode 0700 — never share-group
#     accessible (CIM-R003).
# Idempotent: re-running converges to the same ownership (CIM-R006).
# Fixed volume names are global to the Docker daemon. Bind new volumes
# to the installation and selected IDs so a second kit cannot adopt them.
# A pre-label installation must have its own matching generated Compose.
verify_owner() {
	owner=$(docker volume inspect --format '{{with .Labels}}{{with index . "com.elevarq.signals.install"}}{{.}}{{end}}{{end}}' "$1") ||
		die "could not verify ownership of $1"
	if [ "$owner" = "$install_owner" ]; then return 0; fi
	if [ -z "$owner" ] && [ -f "${COMPOSE}" ] && [ "$2" = legacy ]; then return 0; fi
	die "Refusing existing volume $1 without matching installation state. Run from the original installation directory with its original identity. No credentials changed."
}
ensure_volumes() {
	install_owner="${INSTALL_DIR}:${SIGNALS_UID}:${SIGNALS_GID}:${ELEVARQ_SHARE_GID}"
	volumes=$(docker volume ls -q) || die "could not list Docker volumes"
	for v in "${CRED_VOLUME}" "${DATA_VOLUME}"; do
		if printf '%s\n' "$volumes" | grep -Fxq "$v"; then
			verify_owner "$v" legacy
		fi
	done
	for v in "${CRED_VOLUME}" "${DATA_VOLUME}"; do
		if ! printf '%s\n' "$volumes" | grep -Fxq "$v"; then
			docker volume create --label "com.elevarq.signals.install=$install_owner" "$v" >/dev/null
			verify_owner "$v" new
		fi
	done
	docker run --rm -u 0 --entrypoint sh \
		-v "${DATA_VOLUME}:/provision/data" -v "${CRED_VOLUME}:/provision/creds" "${IMAGE}" \
		-c 'chown "$1:$2" /provision/data && chmod 2770 /provision/data && chown "$1:$3" /provision/creds && chmod 700 /provision/creds' \
		_ "${SIGNALS_UID}" "${ELEVARQ_SHARE_GID}" "${SIGNALS_GID}" \
		|| die "could not provision volume ownership for the runtime identity ${SIGNALS_UID}:${SIGNALS_GID} (share group ${ELEVARQ_SHARE_GID})"
}

# config_fingerprint prints the sha256 of config.yaml, computed inside the
# pinned image (Alpine userland sha256sum) so the installer needs no host
# hashing tool beyond Docker itself. Used by write_compose for CIM-R006.
config_fingerprint() {
	docker run --rm --entrypoint sh -u "${SIGNALS_UID}:${SIGNALS_GID}" --group-add "${ELEVARQ_SHARE_GID}" -v "${CONFIG}:/config.yaml:ro" "${IMAGE}" \
		-c 'sha256sum /config.yaml' | cut -d' ' -f1
}

# write_compose generates the internal Compose project. Customer-owned inputs
# (config.yaml, each CA file, the export directory) are bind-mounted at the SAME
# path the daemon expects, read-only where they are inputs. The service runs as
# the SELECTED non-root runtime identity with the share group as a
# supplementary group (CIM-R007 revised by #1036: user: + group_add from the
# SIGNALS_UID/SIGNALS_GID/ELEVARQ_SHARE_GID knobs, defaults 10001:10001 +
# 2000), and we never modify the ownership/permissions of any customer-owned
# path (INV-CIM-01/02). The knob values were validated as plain decimal ids
# (validate_identity), so they cannot inject Compose directives.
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
		printf '    user: "%s:%s"\n' "${SIGNALS_UID}" "${SIGNALS_GID}"
		printf '    group_add:\n'
		printf '      - "%s"\n' "${ELEVARQ_SHARE_GID}"
		printf '    labels:\n'
		printf '      com.elevarq.signals.config-sha256: "%s"\n' "${cfg_sha}"
		printf '    environment:\n'
		printf '      SIGNALS_ENV: prod\n'
		printf '      SIGNALS_LISTEN_ADDR: "0.0.0.0:8081"\n'
		printf '      SIGNALS_LOG_JSON: "true"\n'
		printf '    volumes:\n'
		printf '      - %s:/etc/signals/config.yaml:ro\n' "${CONFIG}"
		printf '      - %s:%s:ro\n' "${CRED_VOLUME}" "${CRED_MOUNT}"
		printf '      - %s:/data:nocopy\n' "${DATA_VOLUME}"
		# Shared storage: bind the customer's export_directory at the same path
		# the daemon writes to. Writability as the SELECTED identity (with the
		# share group) was proven by preflight_probes BEFORE start (CIM-R005);
		# the daemon's EDW preflight re-checks at startup as defense in depth
		# (never chowned here).
		if [ -n "${SIGNALS_PLAN_EXPORT_DIRECTORY}" ]; then
			printf '      - %s:%s\n' "${SIGNALS_PLAN_EXPORT_DIRECTORY}" "${SIGNALS_PLAN_EXPORT_DIRECTORY}"
		fi
		# Each customer CA file is mounted read-only at its own path so the
		# daemon reads it there (verify-full). Readability as the SELECTED
		# identity was proven by preflight_probes before start.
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
	# CIM-R005: validate customer inputs as the SELECTED runtime identity
	# (uid:gid + share group) BEFORE provisioning or starting anything — a
	# failed probe stops here, with nothing changed.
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
