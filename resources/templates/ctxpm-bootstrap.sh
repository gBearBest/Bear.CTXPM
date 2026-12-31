#!/bin/sh
# ctxpm-managed-bootstrap-wrapper
set -eu

SCRIPT_DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
SCRIPT_NAME="$(basename -- "$0")"
SELF_PATH="${SCRIPT_DIR}/${SCRIPT_NAME}"
PROJECT_ROOT="$(CDPATH= cd -- "${SCRIPT_DIR}/.." && pwd)"

CLI_DIR="${PROJECT_ROOT}/.ctxpm/dependencies/skills/ctxpm/cli"
LOCAL_CLI="${CLI_DIR}/ctxpm"
LOCAL_EXE="${CLI_DIR}/ctxpm.exe"

detect_os() {
  case "$(uname -s)" in
    Darwin) echo "darwin" ;;
    Linux) echo "linux" ;;
    MINGW*|MSYS*|CYGWIN*) echo "windows" ;;
    *)
      echo "ctxpm: unsupported OS: $(uname -s)" >&2
      exit 1
      ;;
  esac
}

detect_arch() {
  case "$(uname -m)" in
    x86_64|amd64) echo "amd64" ;;
    arm64|aarch64) echo "arm64" ;;
    *)
      echo "ctxpm: unsupported architecture: $(uname -m)" >&2
      exit 1
      ;;
  esac
}

# Fast path 1: project-local CLI binary
case "$(uname -s)" in
  MINGW*|MSYS*|CYGWIN*)
    if [ -x "$LOCAL_EXE" ] && [ ! -d "$LOCAL_EXE" ]; then
      exec "$LOCAL_EXE" "$@"
    fi
    ;;
esac
if [ -x "$LOCAL_CLI" ] && [ ! -d "$LOCAL_CLI" ]; then
  exec "$LOCAL_CLI" "$@"
fi

# Fast path 2: global ctxpm on PATH (skipping this wrapper itself)
if [ "${CTXPM_WRAPPER_IGNORE_GLOBAL:-}" != "1" ] && [ -n "${PATH:-}" ]; then
  old_ifs="$IFS"
  IFS=":"
  for dir in $PATH; do
    if [ -z "$dir" ]; then
      dir="."
    fi
    cand="${dir}/ctxpm"
    if [ -f "$cand" ] && [ -x "$cand" ]; then
      cand_dir="$(CDPATH= cd -- "$dir" 2>/dev/null && pwd || true)"
      if [ -n "$cand_dir" ] && [ "${cand_dir}/ctxpm" = "$SELF_PATH" ]; then
        continue
      fi
      if head -n 3 "$cand" 2>/dev/null | grep -q "ctxpm-managed-bootstrap-wrapper"; then
        continue
      fi
      IFS="$old_ifs"
      exec "$cand" "$@"
    fi
  done
  IFS="$old_ifs"
fi

# Bootstrap path: silent checksum-verified download of the ctxpm release
need_cmd() {
  command -v "$1" >/dev/null 2>&1 || {
    echo "ctxpm: required command not found for bootstrap: $1" >&2
    exit 1
  }
}

sha256_file() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | awk '{print $1}'
  else
    echo "ctxpm: neither sha256sum nor shasum is available for checksum verification." >&2
    exit 1
  fi
}

parse_ctxpm_version() {
  manifest_path="$1"
  if [ ! -f "$manifest_path" ]; then
    echo "latest"
    return
  fi
  raw="$(awk '
    function strip_value(v,    q, rest, i, c) {
      sub(/^[[:space:]]+/, "", v)
      sub(/[[:space:]]+$/, "", v)
      if (v == "") return ""
      q = substr(v, 1, 1)
      if (q == "\"" || q == "\047") {
        rest = substr(v, 2)
        i = index(rest, q)
        if (i > 0) {
          return substr(rest, 1, i - 1)
        }
        return rest
      }
      # Unquoted value: strip inline comments preceded by whitespace or leading #
      if (substr(v, 1, 1) == "#") return ""
      sub(/[[:space:]]+#.*$/, "", v)
      sub(/[[:space:]]+$/, "", v)
      return v
    }
    function flush_item() {
      if (item_name == "ctxpm") {
        result = item_version
        found = 1
      }
      item_name = ""
      item_version = ""
      field_indent = -1
    }
    BEGIN {
      in_deps = 0
      item_indent = -1
      field_indent = -1
      item_name = ""
      item_version = ""
      result = ""
      found = 0
    }
    {
      if (found) next
      sub(/\r$/, "")
      if ($0 ~ /^[[:space:]]*$/ || $0 ~ /^[[:space:]]*#/) next

      match($0, /^[[:space:]]*/)
      indent = RLENGTH

      if (indent == 0 && $0 !~ /^-/) {
        if (in_deps) {
          flush_item()
          if (found) next
        }
        if ($0 ~ /^dependencies:[[:space:]]*(#.*)?$/) {
          in_deps = 1
        } else {
          in_deps = 0
        }
        item_indent = -1
        field_indent = -1
        next
      }

      if (!in_deps) next

      if ($0 ~ /^[[:space:]]*-([[:space:]]|$)/) {
        flush_item()
        if (found) next
        match($0, /^[[:space:]]*-[[:space:]]*/)
        item_indent = index($0, "-") - 1
        rest_start = RLENGTH + 1
        rest = substr($0, rest_start)
        if (rest != "" && rest !~ /^#/) {
          if (rest ~ /^[A-Za-z_][A-Za-z0-9_-]*:[[:space:]]*/ || rest ~ /^[A-Za-z_][A-Za-z0-9_-]*:$/) {
            field_indent = RLENGTH
            colon = index(rest, ":")
            key = substr(rest, 1, colon - 1)
            val = strip_value(substr(rest, colon + 1))
            if (key == "name") item_name = val
            else if (key == "version") item_version = val
          }
        }
        next
      }

      if (item_indent >= 0 && indent > item_indent) {
        if (field_indent < 0) {
          if ($0 ~ /^[[:space:]]*[A-Za-z_][A-Za-z0-9_-]*:/) {
            field_indent = indent
          }
        }
        if (indent == field_indent) {
          line = substr($0, indent + 1)
          colon = index(line, ":")
          if (colon > 0) {
            key = substr(line, 1, colon - 1)
            val = strip_value(substr(line, colon + 1))
            if (key == "name") item_name = val
            else if (key == "version") item_version = val
          }
        }
      }
    }
    END {
      if (!found && in_deps) flush_item()
      if (found) print result
    }
  ' "$manifest_path")"

  case "$raw" in
    ""|latest)
      echo "latest"
      return
      ;;
  esac
  if printf '%s\n' "$raw" | grep -Eq '^v?[0-9]+\.[0-9]+\.[0-9]+([-.][0-9A-Za-z.+-]+)?$'; then
    case "$raw" in
      v*) echo "$raw" ;;
      *) echo "v${raw}" ;;
    esac
  else
    echo "latest"
  fi
}

OWNER="${CTXPM_INSTALL_OWNER:-gBearBest}"
REPO="${CTXPM_INSTALL_REPO:-Bear.CTXPM}"
BASE_URL_OVERRIDE="${CTXPM_INSTALL_BASE_URL:-}"
LATEST_TAG_OVERRIDE="${CTXPM_INSTALL_LATEST_TAG:-}"

resolve_version() {
  ver="$1"
  if [ "$ver" != "latest" ]; then
    echo "$ver"
    return
  fi
  if [ -n "$LATEST_TAG_OVERRIDE" ]; then
    echo "$LATEST_TAG_OVERRIDE"
    return
  fi
  token="${GITHUB_TOKEN:-${GH_TOKEN:-}}"
  tag=""
  if [ -n "$token" ]; then
    tag="$(curl -fsSL \
      -H "Accept: application/vnd.github+json" \
      -H "Authorization: Bearer ${token}" \
      "https://api.github.com/repos/${OWNER}/${REPO}/releases/latest" 2>/dev/null \
      | sed -n 's/.*"tag_name":[[:space:]]*"\([^"]*\)".*/\1/p' \
      | head -n 1 || true)"
  else
    tag="$(curl -fsSL \
      -H "Accept: application/vnd.github+json" \
      "https://api.github.com/repos/${OWNER}/${REPO}/releases/latest" 2>/dev/null \
      | sed -n 's/.*"tag_name":[[:space:]]*"\([^"]*\)".*/\1/p' \
      | head -n 1 || true)"
  fi
  if [ -z "$tag" ]; then
    effective_url="$(curl -fsSI -o /dev/null -w '%{url_effective}' -L \
      "https://github.com/${OWNER}/${REPO}/releases/latest" 2>/dev/null || true)"
    case "$effective_url" in
      */releases/tag/*)
        tag="${effective_url##*/releases/tag/}"
        tag="${tag%%\?*}"
        tag="${tag%%\#*}"
        ;;
    esac
  fi
  echo "$tag"
}

resolve_base_url() {
  if [ -n "$BASE_URL_OVERRIDE" ]; then
    echo "$BASE_URL_OVERRIDE"
    return
  fi
  printf 'https://github.com/%s/%s/releases/download/%s\n' "$OWNER" "$REPO" "$1"
}

need_cmd uname
need_cmd curl
need_cmd mktemp
need_cmd awk
need_cmd sed
need_cmd cp
need_cmd chmod
need_cmd mkdir
need_cmd mv
need_cmd rm

OS="$(detect_os)"
ARCH="$(detect_arch)"
REQUESTED_VERSION="$(parse_ctxpm_version "${PROJECT_ROOT}/ctxpm.yaml")"
TAG="$(resolve_version "$REQUESTED_VERSION")"
if [ -z "$TAG" ]; then
  echo "ctxpm: failed to resolve release version (requested: ${REQUESTED_VERSION})." >&2
  exit 1
fi

ARCHIVE_EXT="tar.gz"
ARCHIVE_BINARY_NAME="ctxpm"
if [ "$OS" = "windows" ]; then
  ARCHIVE_EXT="zip"
  ARCHIVE_BINARY_NAME="ctxpm.exe"
  need_cmd unzip
else
  need_cmd tar
fi

ASSET_VERSION="${TAG#v}"
ASSET="ctxpm_${ASSET_VERSION}_${OS}_${ARCH}.${ARCHIVE_EXT}"
BASE_URL="$(resolve_base_url "$TAG")"
TMPDIR_ROOT="${TMPDIR:-/tmp}"
WORKDIR="$(mktemp -d "${TMPDIR_ROOT%/}/ctxpm-bootstrap-XXXXXX")"
ARCHIVE_PATH="${WORKDIR}/${ASSET}"
CHECKSUMS_PATH="${WORKDIR}/checksums.txt"
EXTRACT_DIR="${WORKDIR}/extract"

cleanup() {
  rm -rf "$WORKDIR"
}
trap cleanup EXIT INT TERM

mkdir -p "$EXTRACT_DIR" "$CLI_DIR"

echo "ctxpm: bootstrapping ${TAG} (${OS}/${ARCH}) into ${CLI_DIR}..." >&2
curl -fsSL "${BASE_URL}/${ASSET}" -o "$ARCHIVE_PATH"
curl -fsSL "${BASE_URL}/checksums.txt" -o "$CHECKSUMS_PATH"

EXPECTED_SUM="$(awk -v file="$ASSET" '$2 == file || $2 == "*" file {print $1; exit}' "$CHECKSUMS_PATH")"
if [ -z "$EXPECTED_SUM" ]; then
  echo "ctxpm: could not find checksum entry for ${ASSET}." >&2
  exit 1
fi

ACTUAL_SUM="$(sha256_file "$ARCHIVE_PATH")"
if [ "$EXPECTED_SUM" != "$ACTUAL_SUM" ]; then
  echo "ctxpm: checksum mismatch for ${ASSET}." >&2
  echo "Expected: ${EXPECTED_SUM}" >&2
  echo "Actual:   ${ACTUAL_SUM}" >&2
  exit 1
fi

if [ "$ARCHIVE_EXT" = "zip" ]; then
  unzip -q "$ARCHIVE_PATH" -d "$EXTRACT_DIR"
else
  tar -xzf "$ARCHIVE_PATH" -C "$EXTRACT_DIR"
fi

if [ ! -f "${EXTRACT_DIR}/${ARCHIVE_BINARY_NAME}" ]; then
  echo "ctxpm: archive did not contain expected binary: ${ARCHIVE_BINARY_NAME}" >&2
  exit 1
fi

if [ "$OS" = "windows" ]; then
  TEMP_EXE="${LOCAL_EXE}.tmp.$$"
  TEMP_CMD="${CLI_DIR}/ctxpm.cmd.tmp.$$"
  TEMP_SH="${LOCAL_CLI}.tmp.$$"

  cp "${EXTRACT_DIR}/${ARCHIVE_BINARY_NAME}" "$TEMP_EXE"
  chmod 755 "$TEMP_EXE"
  cat > "$TEMP_SH" <<'EOF'
#!/bin/sh
SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
exec "${SCRIPT_DIR}/ctxpm.exe" "$@"
EOF
  cat > "$TEMP_CMD" <<'EOF'
@echo off
"%~dp0ctxpm.exe" %*
EOF
  chmod 755 "$TEMP_SH" "$TEMP_CMD"
  mv "$TEMP_EXE" "$LOCAL_EXE"
  mv "$TEMP_CMD" "${CLI_DIR}/ctxpm.cmd"
  mv "$TEMP_SH" "$LOCAL_CLI"
  exec "$LOCAL_EXE" "$@"
else
  TEMP_CLI="${LOCAL_CLI}.tmp.$$"
  cp "${EXTRACT_DIR}/${ARCHIVE_BINARY_NAME}" "$TEMP_CLI"
  chmod 755 "$TEMP_CLI"
  mv "$TEMP_CLI" "$LOCAL_CLI"
  exec "$LOCAL_CLI" "$@"
fi
