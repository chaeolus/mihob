#!/usr/bin/env bash
set -euo pipefail

HUB_URL=""
NODE_TOKEN=""
INSTALL_DIR="/opt/mihob-agent"
MIHOB_REPO="${MIHOB_REPO:-tom2almighty/mihob}"
MIHOB_VERSION="${MIHOB_VERSION:-latest}"
MIHOB_BIN_URL="${MIHOB_BIN_URL:-}"
MIHOMO_VERSION="${MIHOMO_VERSION:-latest}"
CF_TUNNEL_TOKEN="${CF_TUNNEL_TOKEN:-}"
CF_TUNNEL_PROTOCOL="${CF_TUNNEL_PROTOCOL:-}"
CF_TUNNEL_EDGE_IP="${CF_TUNNEL_EDGE_IP:-}"
CF_TUNNEL_HA_CONNECTIONS="${CF_TUNNEL_HA_CONNECTIONS:-}"
CF_TUNNEL_LOGLEVEL="${CF_TUNNEL_LOGLEVEL:-}"
UNINSTALL=0
UPDATE=0
UPDATE_MIHOMO=0
WITH_MIHOMO=0

reject_newlines() {
  local name="$1"
  local val="$2"
  if [[ "$val" == *$'\n'* || "$val" == *$'\r'* ]]; then
    echo "[mihob] Error: ${name} must not contain newline characters" >&2
    exit 1
  fi
}

validate_install_dir() {
  local dir="$1"
  reject_newlines "INSTALL_DIR" "$dir"
  if [[ -z "$dir" || "$dir" != /* || "$dir" =~ [[:space:]] ]]; then
    echo "[mihob] Error: --dir must be an absolute path without whitespace: $dir" >&2
    exit 1
  fi
  # Normalize trailing slashes (keep single / as /)
  local norm="${dir%/}"
  [[ -z "$norm" ]] && norm="/"
  case "$norm" in
    /|/bin|/sbin|/usr|/usr/local|/usr/bin|/etc|/var|/opt|/home|/root|/tmp|/boot|/lib|/lib64|/proc|/sys|/dev|/run)
      echo "[mihob] Error: refusing unsafe install directory: $norm" >&2
      exit 1
      ;;
  esac
  INSTALL_DIR="$norm"
}

verify_sha256_file() {
  local file_path="$1"
  local expected="$2"
  local actual=""
  if command -v sha256sum >/dev/null 2>&1; then
    actual="$(sha256sum "$file_path" | awk '{print $1}')"
  elif command -v shasum >/dev/null 2>&1; then
    actual="$(shasum -a 256 "$file_path" | awk '{print $1}')"
  else
    echo "[mihob] Warning: sha256sum/shasum not found, skipping checksum verification" >&2
    return 0
  fi
  if [[ "${actual,,}" != "${expected,,}" ]]; then
    echo "[mihob] Error: SHA-256 checksum mismatch for ${file_path} (expected ${expected}, got ${actual})" >&2
    return 1
  fi
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --hub) HUB_URL="$2"; shift 2 ;;
    --token) NODE_TOKEN="$2"; shift 2 ;;
    --dir) INSTALL_DIR="$2"; shift 2 ;;
    --version) MIHOB_VERSION="$2"; shift 2 ;;
    --mihomo-version) MIHOMO_VERSION="$2"; shift 2 ;;
    --cf-token) CF_TUNNEL_TOKEN="$2"; shift 2 ;;
    --cf-protocol) CF_TUNNEL_PROTOCOL="$2"; shift 2 ;;
    --cf-edge-ip) CF_TUNNEL_EDGE_IP="$2"; shift 2 ;;
    --cf-ha-connections) CF_TUNNEL_HA_CONNECTIONS="$2"; shift 2 ;;
    --cf-loglevel) CF_TUNNEL_LOGLEVEL="$2"; shift 2 ;;
    --update|update) UPDATE=1; shift ;;
    --update-mihomo|update-mihomo) UPDATE_MIHOMO=1; shift ;;
    --with-mihomo) WITH_MIHOMO=1; shift ;;
    --uninstall|uninstall) UNINSTALL=1; shift ;;
    *) shift ;;
  esac
done

validate_install_dir "$INSTALL_DIR"

if [[ "$UNINSTALL" -eq 1 ]]; then
  echo "[mihob] Uninstalling mihob-agent..."
  systemctl disable --now mihob-agent 2>/dev/null || true
  rm -f /etc/systemd/system/mihob-agent.service
  systemctl daemon-reload 2>/dev/null || true
  rm -rf "$INSTALL_DIR"
  rm -f /usr/local/bin/mihob-agent /usr/local/bin/mihob /usr/local/bin/mihomo /usr/local/bin/cloudflared
  echo "[mihob] mihob-agent uninstalled and cleaned up."
  exit 0
fi

ARCH="$(uname -m)"
case "$ARCH" in
  x86_64|amd64) GO_ARCH="amd64" ;;
  aarch64|arm64) GO_ARCH="arm64" ;;
  *) echo "Unsupported architecture: $ARCH"; exit 1 ;;
esac

download_cloudflared_bin() {
  local target_bin="/usr/local/bin/cloudflared"
  local tmp_file
  tmp_file="$(mktemp)"
  trap 'rm -f "$tmp_file"' RETURN
  echo "[mihob] Downloading cloudflared (linux/${GO_ARCH})..."
  curl -fL "https://github.com/cloudflare/cloudflared/releases/latest/download/cloudflared-linux-${GO_ARCH}" -o "$tmp_file"
  install -m 0755 "$tmp_file" "${target_bin}.new"
  mv -f "${target_bin}.new" "$target_bin"
}

download_agent_bin() {
  local target_bin="/usr/local/bin/mihob-agent"
  local tmp_dir
  tmp_dir="$(mktemp -d)"
  trap 'rm -rf "$tmp_dir"' RETURN

  if [[ -n "$MIHOB_BIN_URL" ]]; then
    echo "[mihob] Downloading agent binary from MIHOB_BIN_URL..."
    curl -fsSL "$MIHOB_BIN_URL" -o "${tmp_dir}/mihob-agent"
    install -m 0755 "${tmp_dir}/mihob-agent" "${target_bin}.new"
    mv -f "${target_bin}.new" "$target_bin"
    return 0
  fi

  local asset_url=""
  local legacy_url=""
  local bin_inside="mihob-agent"
  local agent_re="https://github\.com/${MIHOB_REPO}/releases/download/[^\"]*mihob-agent_[^\"]*_linux_${GO_ARCH}\.tar\.gz"
  local legacy_re="https://github\.com/${MIHOB_REPO}/releases/download/[^\"]*mihob_[^\"]*_linux_${GO_ARCH}\.tar\.gz"

  echo "[mihob] Resolving mihob-agent (${MIHOB_VERSION}, linux/${GO_ARCH}) from ${MIHOB_REPO}..."

  if [[ "$MIHOB_VERSION" == "latest" ]]; then
    local latest_json=""
    latest_json="$(curl -fsSL -H "Accept: application/vnd.github+json" "https://api.github.com/repos/${MIHOB_REPO}/releases/latest" 2>/dev/null || true)"
    if [[ -n "$latest_json" ]]; then
      asset_url="$(printf '%s' "$latest_json" | grep -Eo "$agent_re" | head -n 1 || true)"
      if [[ -z "$asset_url" ]]; then
        legacy_url="$(printf '%s' "$latest_json" | grep -Eo "$legacy_re" | head -n 1 || true)"
      fi
    fi

    if [[ -z "$asset_url" ]]; then
      local page json page_filtered
      for page in 1 2 3; do
        json="$(curl -fsSL -H "Accept: application/vnd.github+json" "https://api.github.com/repos/${MIHOB_REPO}/releases?per_page=100&page=${page}" 2>/dev/null || true)"
        if [[ -z "$json" || "$json" == "[]" ]]; then
          break
        fi

        page_filtered="$json"
        if command -v jq >/dev/null 2>&1; then
          page_filtered="$(printf '%s' "$json" | jq -c '[.[] | select(.draft == false and .prerelease == false)]' 2>/dev/null || printf '%s' "$json")"
        fi

        asset_url="$(printf '%s' "$page_filtered" | grep -Eo "$agent_re" | head -n 1 || true)"
        if [[ -n "$asset_url" ]]; then
          break
        fi
        if [[ -z "$legacy_url" ]]; then
          legacy_url="$(printf '%s' "$page_filtered" | grep -Eo "$legacy_re" | head -n 1 || true)"
        fi
      done
    fi
  else
    local tag_json=""
    local tag_candidates=("$MIHOB_VERSION")
    if [[ "$MIHOB_VERSION" != agent-* ]]; then
      tag_candidates+=("agent-${MIHOB_VERSION}")
    fi

    local cand
    for cand in "${tag_candidates[@]}"; do
      tag_json="$(curl -fsSL -H "Accept: application/vnd.github+json" "https://api.github.com/repos/${MIHOB_REPO}/releases/tags/${cand}" 2>/dev/null || true)"
      if [[ -n "$tag_json" ]]; then
        asset_url="$(printf '%s' "$tag_json" | grep -Eo "$agent_re" | head -n 1 || true)"
        if [[ -n "$asset_url" ]]; then
          break
        fi
        if [[ -z "$legacy_url" ]]; then
          legacy_url="$(printf '%s' "$tag_json" | grep -Eo "$legacy_re" | head -n 1 || true)"
        fi
      fi
    done
  fi

  if [[ -z "$asset_url" && -n "$legacy_url" ]]; then
    asset_url="$legacy_url"
    bin_inside="mihob"
  fi

  if [[ -z "$asset_url" ]]; then
    echo "[mihob] Failed to find release archive for linux/${GO_ARCH}. Set MIHOB_BIN_URL manually."
    return 1
  fi

  echo "[mihob] Downloading ${asset_url}..."
  curl -fsSL "$asset_url" -o "${tmp_dir}/archive.tar.gz"

  # Verify archive SHA-256 against release checksums.txt when published alongside the archive
  local asset_name checksums_url expected_sha
  asset_name="$(basename "$asset_url")"
  checksums_url="${asset_url%/*}/checksums.txt"
  if curl -fsSL "$checksums_url" -o "${tmp_dir}/checksums.txt" 2>/dev/null; then
    expected_sha="$(awk -v name="$asset_name" '$2 == name || $2 == ("*" name) {print $1; exit}' "${tmp_dir}/checksums.txt")"
    if [[ -n "$expected_sha" ]]; then
      verify_sha256_file "${tmp_dir}/archive.tar.gz" "$expected_sha"
    fi
  fi

  tar -xzf "${tmp_dir}/archive.tar.gz" -C "$tmp_dir"
  install -m 0755 "${tmp_dir}/${bin_inside}" "${target_bin}.new"
  mv -f "${target_bin}.new" "$target_bin"

  # Keep legacy /usr/local/bin/mihob symlinked if old systemd unit references it
  if [[ -f /etc/systemd/system/mihob-agent.service ]] && grep -q "/usr/local/bin/mihob agent" /etc/systemd/system/mihob-agent.service; then
    sed -i 's|ExecStart=/usr/local/bin/mihob agent|ExecStart=/usr/local/bin/mihob-agent|g' /etc/systemd/system/mihob-agent.service
    systemctl daemon-reload
  fi
}

install_mihomo_bin() {
  local validate_existing="${1:-0}"
  local rel_json=""
  if [[ "$MIHOMO_VERSION" == "latest" ]]; then
    rel_json="$(curl -fsSL -H "Accept: application/vnd.github+json" "https://api.github.com/repos/MetaCubeX/mihomo/releases/latest" 2>/dev/null || true)"
    if [[ -n "$rel_json" ]]; then
      MIHOMO_VERSION="$(printf '%s' "$rel_json" | grep -Eo '"tag_name"[[:space:]]*:[[:space:]]*"v[^"]+"' | head -n 1 | sed -E 's/.*"([^"]+)"/\1/' || true)"
    fi
    if [[ -z "$MIHOMO_VERSION" ]]; then
      MIHOMO_VERSION="$(curl -fsSL "https://github.com/MetaCubeX/mihomo/releases/latest/download/version.txt" 2>/dev/null | tr -d '[:space:]' || true)"
    fi
    if [[ -z "$MIHOMO_VERSION" ]]; then
      echo "[mihob] Failed to resolve latest mihomo version from GitHub. Set --mihomo-version manually." >&2
      exit 1
    fi
  else
    rel_json="$(curl -fsSL -H "Accept: application/vnd.github+json" "https://api.github.com/repos/MetaCubeX/mihomo/releases/tags/${MIHOMO_VERSION}" 2>/dev/null || true)"
  fi

  local asset_name="mihomo-linux-${GO_ARCH}-${MIHOMO_VERSION}.gz"
  echo "[mihob] Installing mihomo ${MIHOMO_VERSION} (${GO_ARCH})..."
  local tmp_dir
  tmp_dir="$(mktemp -d)"
  trap 'rm -rf "$tmp_dir"' RETURN
  local gz_path="${tmp_dir}/mihomo.gz"
  local bin_path="${tmp_dir}/mihomo"
  curl -fL "https://github.com/MetaCubeX/mihomo/releases/download/${MIHOMO_VERSION}/${asset_name}" -o "$gz_path"

  # Verify archive SHA-256 against GitHub release API digest when available
  if [[ -n "$rel_json" ]] && command -v jq >/dev/null 2>&1; then
    local expected_digest expected_sha
    expected_digest="$(printf '%s' "$rel_json" | jq -r --arg name "$asset_name" '.assets[]? | select(.name == $name) | .digest // empty' 2>/dev/null | head -n 1 || true)"
    if [[ "$expected_digest" == sha256:* ]]; then
      expected_sha="${expected_digest#sha256:}"
      verify_sha256_file "$gz_path" "$expected_sha"
    fi
  fi

  gunzip -c "$gz_path" >"$bin_path"
  chmod 0755 "$bin_path"

  if ! "$bin_path" -v >/dev/null 2>&1; then
    echo "[mihob] Error: downloaded mihomo binary failed execution check (-v)" >&2
    return 1
  fi

  local cfg_path="${INSTALL_DIR}/data/config.yaml"
  if [[ "$validate_existing" -eq 1 && -f "$cfg_path" ]]; then
    echo "[mihob] Validating existing config.yaml against mihomo ${MIHOMO_VERSION}..."
    if ! "$bin_path" -t -d "${INSTALL_DIR}/data" -f "$cfg_path"; then
      echo "[mihob] Error: pre-flight config validation failed; keeping existing mihomo binary" >&2
      return 1
    fi
  fi

  if [[ -x /usr/local/bin/mihomo ]]; then
    cp -f /usr/local/bin/mihomo /usr/local/bin/mihomo.bak
  fi
  install -m 0755 "$bin_path" /usr/local/bin/mihomo.new
  mv -f /usr/local/bin/mihomo.new /usr/local/bin/mihomo
}

if [[ "$UPDATE" -eq 1 || "$UPDATE_MIHOMO" -eq 1 ]]; then
  if [[ "$UPDATE" -eq 1 ]]; then
    echo "[mihob] Updating mihob-agent..."
    download_agent_bin
    if [[ -x /usr/local/bin/cloudflared ]]; then
      download_cloudflared_bin || echo "[mihob] Warning: failed to update cloudflared, keeping existing binary"
    fi
  fi

  if [[ "$UPDATE_MIHOMO" -eq 1 || "$WITH_MIHOMO" -eq 1 ]]; then
    install_mihomo_bin 1
  fi

  systemctl restart mihob-agent
  sleep 2
  if ! systemctl is-active --quiet mihob-agent; then
    if [[ -x /usr/local/bin/mihomo.bak && ( "$UPDATE_MIHOMO" -eq 1 || "$WITH_MIHOMO" -eq 1 ) ]]; then
      echo "[mihob] Error: mihob-agent failed to start after mihomo upgrade; rolling back..." >&2
      mv -f /usr/local/bin/mihomo.bak /usr/local/bin/mihomo
      systemctl restart mihob-agent || true
    fi
    exit 1
  fi
  rm -f /usr/local/bin/mihomo.bak
  echo "[mihob] Updated successfully: agent=$(/usr/local/bin/mihob-agent --version 2>/dev/null || true) mihomo=$(/usr/local/bin/mihomo -v 2>/dev/null | head -n 1 || true)"
  exit 0
fi

if [[ -z "$HUB_URL" || -z "$NODE_TOKEN" ]]; then
  echo "Usage: install-agent.sh --hub <HUB_URL> --token <NODE_TOKEN> [--cf-token <CF_TOKEN>] | --update [--with-mihomo] | --update-mihomo [--mihomo-version <ver>] | --uninstall"
  exit 1
fi

reject_newlines "HUB_URL" "$HUB_URL"
reject_newlines "NODE_TOKEN" "$NODE_TOKEN"
reject_newlines "CF_TUNNEL_TOKEN" "$CF_TUNNEL_TOKEN"
reject_newlines "CF_TUNNEL_PROTOCOL" "$CF_TUNNEL_PROTOCOL"
reject_newlines "CF_TUNNEL_EDGE_IP" "$CF_TUNNEL_EDGE_IP"
reject_newlines "CF_TUNNEL_HA_CONNECTIONS" "$CF_TUNNEL_HA_CONNECTIONS"
reject_newlines "CF_TUNNEL_LOGLEVEL" "$CF_TUNNEL_LOGLEVEL"

mkdir -p "$INSTALL_DIR/data"

if ! command -v mihomo >/dev/null 2>&1; then
  install_mihomo_bin
fi

if [[ ! -x /usr/local/bin/mihob-agent ]]; then
  download_agent_bin
fi

if [[ -n "$CF_TUNNEL_TOKEN" ]] && ! command -v cloudflared >/dev/null 2>&1; then
  download_cloudflared_bin
fi

(
  umask 077
  {
    printf 'MIHOB_HUB_URL=%s\n' "$HUB_URL"
    printf 'MIHOB_NODE_TOKEN=%s\n' "$NODE_TOKEN"
    printf 'MIHOB_DATA_DIR=%s/data\n' "$INSTALL_DIR"
    if [[ -n "$CF_TUNNEL_TOKEN" ]]; then
      printf 'CF_TUNNEL_TOKEN=%s\n' "$CF_TUNNEL_TOKEN"
      [[ -n "$CF_TUNNEL_PROTOCOL" && "$CF_TUNNEL_PROTOCOL" != "auto" ]] && printf 'CF_TUNNEL_PROTOCOL=%s\n' "$CF_TUNNEL_PROTOCOL"
      [[ -n "$CF_TUNNEL_EDGE_IP" && "$CF_TUNNEL_EDGE_IP" != "auto" ]] && printf 'CF_TUNNEL_EDGE_IP=%s\n' "$CF_TUNNEL_EDGE_IP"
      [[ -n "$CF_TUNNEL_HA_CONNECTIONS" && "$CF_TUNNEL_HA_CONNECTIONS" != "4" ]] && printf 'CF_TUNNEL_HA_CONNECTIONS=%s\n' "$CF_TUNNEL_HA_CONNECTIONS"
      [[ -n "$CF_TUNNEL_LOGLEVEL" && "$CF_TUNNEL_LOGLEVEL" != "info" ]] && printf 'CF_TUNNEL_LOGLEVEL=%s\n' "$CF_TUNNEL_LOGLEVEL"
    fi
  } >"${INSTALL_DIR}/agent.env"
)
chmod 0600 "${INSTALL_DIR}/agent.env"

cat >/etc/systemd/system/mihob-agent.service <<EOF
[Unit]
Description=Mihob Node Agent
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
WorkingDirectory=${INSTALL_DIR}
EnvironmentFile=${INSTALL_DIR}/agent.env
ExecStart=/usr/local/bin/mihob-agent
Restart=always
RestartSec=3
LimitNOFILE=1048576

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl enable --now mihob-agent
echo "[mihob] Agent installed and started! Check status with: systemctl status mihob-agent"
