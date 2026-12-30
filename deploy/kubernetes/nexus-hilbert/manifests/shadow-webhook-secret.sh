#!/usr/bin/env bash
set -euo pipefail

# Add, rotate, or disable only the Alertmanager shadow webhook bearer token
# keys in the existing nexus-hilbert-secrets Secret. Other Secret entries are
# never rewritten. Values are read from files or environment variables and are
# never printed or passed on the kubectl command line.

namespace=${NAMESPACE:-cgzair-aiops}
secret_name=${SECRET_NAME:-nexus-hilbert-secrets}
token_file=""
previous_file=""
clear_previous=false
disable=false

usage() {
  cat <<'USAGE'
Usage: shadow-webhook-secret.sh [options]

Updates only these optional keys in nexus-hilbert-secrets:
  NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN
  NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN_PREVIOUS

Options:
  --token-file PATH       Read the current token from PATH (preferred).
  --previous-file PATH    Read the previous rotation token from PATH.
  --clear-previous        Remove the previous token key; keep the current token.
  --disable               Remove both token keys (webhook stays disabled after restart).
  --namespace NAME        Namespace (default: cgzair-aiops).
  --secret-name NAME      Secret name (default: nexus-hilbert-secrets).
  -h, --help              Show this help.

Environment fallback when files are omitted:
  NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN
  NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN_PREVIOUS

Rotation:
  1. --token-file new --previous-file old   (old and new both accepted)
  2. Switch Alertmanager's bearer credential to the new token.
  3. --clear-previous                       (old token revoked)
  4. Restart the manager deployment so it reloads the Secret.

Setting a token without --previous-file clears any existing previous token.
A previous token alone never enables the webhook. Secret changes do not roll
pods automatically; manage the restart window explicitly.
USAGE
}

while [[ "$#" -gt 0 ]]; do
  case "$1" in
    --token-file)
      [[ "$#" -ge 2 ]] || { echo "--token-file requires a path" >&2; exit 2; }
      token_file=$2; shift ;;
    --previous-file)
      [[ "$#" -ge 2 ]] || { echo "--previous-file requires a path" >&2; exit 2; }
      previous_file=$2; shift ;;
    --clear-previous) clear_previous=true ;;
    --disable) disable=true ;;
    --namespace)
      [[ "$#" -ge 2 ]] || { echo "--namespace requires a value" >&2; exit 2; }
      namespace=$2; shift ;;
    --secret-name)
      [[ "$#" -ge 2 ]] || { echo "--secret-name requires a value" >&2; exit 2; }
      secret_name=$2; shift ;;
    -h|--help) usage; exit 0 ;;
    *) echo "unknown argument: $1" >&2; usage >&2; exit 2 ;;
  esac
  shift
done

read_secret_value() {
  local file=$1 env_name=$2
  if [[ -n "$file" ]]; then
    [[ -f "$file" ]] || { echo "file not found: $file" >&2; exit 1; }
    cat "$file"
    return 0
  fi
  printf '%s' "${!env_name:-}"
}

validate_token() {
  local label=$1 value=$2
  [[ -n "$value" ]] || { echo "$label must not be empty" >&2; exit 1; }
  if [[ "$value" =~ [[:space:]] ]]; then
    echo "$label must not contain whitespace" >&2
    exit 1
  fi
  if [[ ${#value} -gt 4096 ]]; then
    echo "$label exceeds 4096 characters" >&2
    exit 1
  fi
}

token=""
previous=""
if [[ "$disable" == true ]]; then
  if [[ -n "$token_file" || -n "$previous_file" || "$clear_previous" == true ]]; then
    echo "--disable cannot be combined with token/previous/--clear-previous" >&2
    exit 2
  fi
elif [[ "$clear_previous" == true && -z "$token_file" && -z "$previous_file" ]]; then
  # Clearing the previous token alone must not rotate the current token from
  # a leftover process environment variable.
  token=""
  previous=""
else
  token=$(read_secret_value "$token_file" NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN | tr -d '\r\n')
  previous=$(read_secret_value "$previous_file" NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN_PREVIOUS | tr -d '\r\n')
  if [[ -n "$previous" && -z "$token" ]]; then
    echo "a previous token requires a current token" >&2
    exit 2
  fi
  if [[ -z "$token" && "$clear_previous" != true ]]; then
    echo "provide --token-file/--previous-file (or environment token), --clear-previous, or --disable" >&2
    exit 2
  fi
  if [[ -n "$token" ]]; then
    validate_token "current token" "$token"
  fi
  if [[ -n "$previous" ]]; then
    validate_token "previous token" "$previous"
  fi
fi

command -v kubectl >/dev/null 2>&1 || { echo "kubectl is required" >&2; exit 1; }
command -v base64 >/dev/null 2>&1 || { echo "base64 is required" >&2; exit 1; }

tmp_dir=$(mktemp -d)
chmod 700 "$tmp_dir"
trap 'rm -rf "$tmp_dir"' EXIT
patch_file="$tmp_dir/patch.json"

b64() {
  printf '%s' "$1" | base64 | tr -d '\r\n'
}

token_key=NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN
previous_key=NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN_PREVIOUS

if [[ "$disable" == true ]]; then
  printf '{"data":{"%s":null,"%s":null}}\n' "$token_key" "$previous_key" >"$patch_file"
elif [[ -n "$token" ]]; then
  if [[ -n "$previous" ]]; then
    printf '{"data":{"%s":"%s","%s":"%s"}}\n' \
      "$token_key" "$(b64 "$token")" "$previous_key" "$(b64 "$previous")" >"$patch_file"
  else
    printf '{"data":{"%s":"%s","%s":null}}\n' \
      "$token_key" "$(b64 "$token")" "$previous_key" >"$patch_file"
  fi
else
  printf '{"data":{"%s":null}}\n' "$previous_key" >"$patch_file"
fi
chmod 600 "$patch_file"

kubectl -n "$namespace" patch secret "$secret_name" --type merge --patch-file "$patch_file" >/dev/null

if [[ "$disable" == true ]]; then
  echo "Disabled shadow webhook token keys in $namespace/$secret_name. Restart the manager deployment to apply."
elif [[ -n "$token" && -n "$previous" ]]; then
  echo "Set current and previous shadow webhook tokens in $namespace/$secret_name (values redacted). Restart the manager deployment to apply."
elif [[ -n "$token" ]]; then
  echo "Set current shadow webhook token in $namespace/$secret_name (value redacted; previous token cleared). Restart the manager deployment to apply."
else
  echo "Cleared previous shadow webhook token in $namespace/$secret_name. Restart the manager deployment to apply."
fi
