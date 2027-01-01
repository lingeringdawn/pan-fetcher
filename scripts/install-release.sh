#!/usr/bin/env bash

set -Eeuo pipefail

APP_NAME='pan-fetcher'
REPO='lingeringdawn/pan-fetcher'
BRANCH='master'
BIN_DIR='/opt/pan-fetcher/bin'
BIN_PATH="${BIN_DIR}/pan-fetcher"
DATA_DIR='/var/lib/pan-fetcher'
CONFIG_FILE="${DATA_DIR}/config.toml"
COOKIES_FILE="${DATA_DIR}/.cookies"
DB_FILE="${DATA_DIR}/db.sqlite"
SERVICE_FILE='/etc/systemd/system/pan-fetcher.service'
SERVICE_PORT='8115'
# Home directory given to the service. Jackett keeps its configuration in
# ~/.config/Jackett, and it is started by pan-fetcher with this HOME, so the
# two must agree or discovery looks in the wrong place.
HOME_DIR="${HOME:-/root}"

info() {
  echo "info: $*"
}

error() {
  echo "error: $*" >&2
}

die() {
  error "$*"
  exit 1
}

usage() {
  cat <<EOF
Usage:
  install-release.sh [install|update|uninstall|purge]

Commands:
  install     Install or update pan-fetcher. This is the default command.
  update      Same as install.
  uninstall   Stop service and remove binary/service files. Keep config and data.
  purge       Uninstall and remove config and data.

Examples:
  curl -fsSL https://raw.githubusercontent.com/${REPO}/${BRANCH}/scripts/install-release.sh | sudo bash
  curl -fsSL https://raw.githubusercontent.com/${REPO}/${BRANCH}/scripts/install-release.sh | sudo bash -s -- uninstall
EOF
}

require_root() {
  if [ "$(id -u)" -ne 0 ]; then
    die 'This script must be run as root.'
  fi
}

require_linux_systemd() {
  [ "$(uname -s)" = 'Linux' ] || die 'Only Linux is supported.'
  command -v systemctl >/dev/null 2>&1 || die 'systemctl is required.'
  [ -d /run/systemd/system ] || die 'systemd is not running on this system.'
}

require_command() {
  command -v "$1" >/dev/null 2>&1 || die "$1 is required."
}

detect_arch() {
  case "$(uname -m)" in
    x86_64 | amd64)
      echo 'amd64'
      ;;
    aarch64 | arm64)
      echo 'arm64'
      ;;
    *)
      die "Unsupported architecture: $(uname -m)"
      ;;
  esac
}

latest_version() {
  local api tag
  api="https://api.github.com/repos/${REPO}/releases/latest"
  if ! tag="$(curl -fsSL "$api" | sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1)"; then
    die 'Failed to request latest release version.'
  fi
  [ -n "$tag" ] || die 'Failed to resolve latest release version.'
  echo "$tag"
}

install_config_dir() {
  install -d -m 0700 "$DATA_DIR"
}

install_default_config() {
  if [ -e "$CONFIG_FILE" ]; then
    chmod 0640 "$CONFIG_FILE"
    info "kept existing: ${CONFIG_FILE}"
  else
    cat >"$CONFIG_FILE" <<EOF
[auth]
cookies_file = ".cookies"

[server]
port = ${SERVICE_PORT}
# The systemd service is meant to be reached remotely; set a specific address
# (or 127.0.0.1 behind a reverse proxy) to narrow the listener.
domain = "0.0.0.0"

[database]
path = "db.sqlite"
EOF
    chmod 0640 "$CONFIG_FILE"
    info "installed: ${CONFIG_FILE}"
  fi

  if [ -e "$COOKIES_FILE" ]; then
    chmod 0600 "$COOKIES_FILE"
    info "kept existing: ${COOKIES_FILE}"
  else
    : >"$COOKIES_FILE"
    chmod 0600 "$COOKIES_FILE"
    info "created: ${COOKIES_FILE}"
  fi

  if [ -e "$DB_FILE" ]; then
    chmod 0600 "$DB_FILE"
    info "kept existing: ${DB_FILE}"
  fi
}

download_binary() {
  local version arch url tmp_file

  version="$1"
  arch="$2"
  tmp_file="$3"
  url="https://github.com/${REPO}/releases/download/${version}/${APP_NAME}-${version}-linux-${arch}.tar.gz"

  info "downloading: ${url}"
  curl -fL --retry 3 --retry-delay 3 -o "$tmp_file" "$url"
}

install_binary() {
  local archive tmp_dir binary

  archive="$1"
  tmp_dir="$2"
  tar -xzf "$archive" -C "$tmp_dir"
  binary="${tmp_dir}/${APP_NAME}"
  [ -f "$binary" ] || die "Archive does not contain ${APP_NAME}."
  install -d -m 0755 "$BIN_DIR"
  install -m 0755 "$binary" "$BIN_PATH"
  info "installed: ${BIN_PATH}"
}

install_systemd_service() {
  cat >"$SERVICE_FILE" <<EOF
[Unit]
Description=pan-fetcher server
Documentation=https://github.com/${REPO}
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
WorkingDirectory=${DATA_DIR}
ExecStart=${BIN_PATH} server

# HOME is set explicitly. systemd starts services with an empty environment, and
# without HOME the Jackett discovery cannot locate ~/.config/Jackett: os.UserHomeDir
# fails, the config file is never found, and the panel reports a running, correctly
# configured Jackett as "not configured".
Environment=HOME=${HOME_DIR}

# No KillMode override: the default (control-group) is what makes a restart
# clean. It stops every process in the unit's cgroup, including the managed
# Jackett, and pan-fetcher starts Jackett again on boot.
#
# Two earlier overrides were tried here and both were wrong:
#   - KillMode=process kept Jackett alive but also left pan-fetcher's own
#     replacement process running, so a self-update restart produced two servers
#     racing for the port and the unit looped on "address already in use".
#   - Delegate=yes was added on top, which handed cgroup cleanup to the service
#     and killed Jackett anyway, so it bought nothing.
# Letting the cgroup be swept and restarting Jackett is simpler and reliable.

Restart=always
RestartSec=10s
StartLimitIntervalSec=300
StartLimitBurst=2
UMask=0077
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=full
ReadWritePaths=${DATA_DIR} ${BIN_DIR}

[Install]
WantedBy=multi-user.target
EOF

  chmod 0644 "$SERVICE_FILE"
  systemctl daemon-reload
  info "installed: ${SERVICE_FILE}"
}

print_install_next_steps() {
  cat <<EOF

pan-fetcher is installed.

Config:
  ${CONFIG_FILE}

Cookies:
  ${COOKIES_FILE}

Start service after cookies are ready:
  systemctl enable --now ${APP_NAME}

Useful commands:
  systemctl status ${APP_NAME}
  journalctl -u ${APP_NAME} -f
  systemctl restart ${APP_NAME}
EOF
}

install_release() {
  local arch version tmp_dir tmp_file was_running

  require_linux_systemd
  require_command curl
  require_command sed
  require_command install
  require_command tar
  require_command mktemp

  arch="$(detect_arch)"
  version="$(latest_version)"
  tmp_dir="$(mktemp -d)"
  tmp_file="${tmp_dir}/${APP_NAME}.tar.gz"
  trap 'rm -rf "${tmp_dir:-}"' EXIT

  # Stop existing service before replacing binary
  if [ -f "$SERVICE_FILE" ] && systemctl is-active --quiet "$APP_NAME" 2>/dev/null; then
    systemctl stop "$APP_NAME"
    was_running=1
  fi

  download_binary "$version" "$arch" "$tmp_file"
  install_config_dir
  install_default_config
  install_binary "$tmp_file" "$tmp_dir"
  install_systemd_service

  # Start/restart service
  if [ "${was_running:-0}" = 1 ] || [ -f "$SERVICE_FILE" ]; then
    systemctl restart "$APP_NAME"
    systemctl enable "$APP_NAME" >/dev/null 2>&1 || true
    info "service restarted: ${APP_NAME}"
  else
    print_install_next_steps
    return
  fi

  cat <<EOF

pan-fetcher updated to ${version}.

Service:
  systemctl status ${APP_NAME}
  journalctl -u ${APP_NAME} -f
EOF
}

stop_service_if_present() {
  if [ -f "$SERVICE_FILE" ]; then
    systemctl stop "$APP_NAME" >/dev/null 2>&1 || true
    systemctl disable "$APP_NAME" >/dev/null 2>&1 || true
  fi
}

uninstall_release() {
  require_linux_systemd

  stop_service_if_present

  if [ -f "$SERVICE_FILE" ]; then
    rm -f "$SERVICE_FILE"
    info "removed: ${SERVICE_FILE}"
  fi

  systemctl daemon-reload
  systemctl reset-failed "$APP_NAME" >/dev/null 2>&1 || true

  if [ -f "$BIN_PATH" ]; then
    rm -f "$BIN_PATH"
    info "removed: ${BIN_PATH}"
  fi

  cat <<EOF

pan-fetcher is uninstalled.

Kept config and data:
  ${DATA_DIR}

Remove them too:
  curl -fsSL https://raw.githubusercontent.com/${REPO}/${BRANCH}/scripts/install-release.sh | sudo bash -s -- purge
EOF
}

purge_release() {
  uninstall_release

  if [ -d "$DATA_DIR" ]; then
    rm -rf "$DATA_DIR"
    info "removed: ${DATA_DIR}"
  fi
}

main() {
  local command

  command="${1:-install}"
  case "$command" in
    -h | --help | help)
      usage
      ;;
    install | update)
      require_root
      install_release
      ;;
    uninstall)
      require_root
      uninstall_release
      ;;
    purge)
      require_root
      purge_release
      ;;
    *)
      usage
      die "unknown command: ${command}"
      ;;
  esac
}

main "$@"
