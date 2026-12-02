#!/usr/bin/env bash
# Copy legacy ONGRID_* keys to NEXUS_HILBERT_* in an existing .env file.
# The old keys are kept; this is idempotent and safe to run on every upgrade.
migrate_legacy_env_keys() {
  local file=${1:?migrate_legacy_env_keys requires a file}
  [[ -f "$file" ]] || return 0

  local tmp line key value new
  tmp="$(mktemp)"
  while IFS= read -r line; do
    if [[ "$line" =~ ^ONGRID_([A-Z0-9_]+)=(.*)$ ]]; then
      key=${BASH_REMATCH[1]}
      value=${BASH_REMATCH[2]}
      new="NEXUS_HILBERT_$key"
      if ! grep -q "^${new}=" "$file"; then
        printf '%s=%s\n' "$new" "$value" >>"$tmp"
      fi
    fi
  done <"$file"

  if [[ -s "$tmp" ]]; then
    cat "$tmp" >>"$file"
  fi
  rm -f "$tmp"
}
