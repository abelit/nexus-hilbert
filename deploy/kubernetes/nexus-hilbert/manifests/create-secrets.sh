#!/usr/bin/env bash
set -euo pipefail

# Create the runtime Secrets required by the raw Kubernetes manifests.
# Secrets and TLS keys are generated locally and never committed to git.

script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
repo_root=$(cd "$script_dir/../../../.." && pwd)

namespace=${NAMESPACE:-cgzair-aiops}
secret_name=${SECRET_NAME:-nexus-hilbert-secrets}
tls_secret_name=${TLS_SECRET_NAME:-aiops-wildcard-tls}
# 统一使用共享通配符证书 *.aiops.cgzair.com
domain=${DOMAIN:-*.aiops.cgzair.com}
mysql_db=${MYSQL_DATABASE:-nexus_hilbert}
mysql_user=${MYSQL_USER:-nexus_hilbert}
mysql_host=${MYSQL_HOST:-nexus-hilbert-mysql}
mysql_port=${MYSQL_PORT:-3306}
force=false
skip_tls=false
env_file=${ENV_FILE:-}
explicit_env_file=false

usage() {
  cat <<'EOF'
Usage: create-secrets.sh [--force] [--skip-tls] [--env-file PATH]

Creates namespace cgzair-aiops (if needed), nexus-hilbert-secrets, and the
shared wildcard Ingress TLS Secret aiops-wildcard-tls (*.aiops.cgzair.com).

Secret values are taken from environment variables when set, otherwise from the
env file (default deploy/.env from the repository root when it exists), and
finally generated randomly when still empty. Namespace and TLS settings use the
environment variables below.

Options:
  --env-file PATH  Read Secret values from PATH instead of deploy/.env.
  --force          Overwrite nexus-hilbert-secrets even if it already exists.
                   Rotating MYSQL_PASSWORD/MYSQL_ROOT_PASSWORD after MySQL has
                   initialized requires updating the database users too.
  --skip-tls       Do not create the Ingress TLS Secret.
  -h, --help       Show this help.

Environment overrides:
  NAMESPACE, SECRET_NAME, TLS_SECRET_NAME, DOMAIN, ENV_FILE,
  MYSQL_DATABASE, MYSQL_USER, MYSQL_HOST, MYSQL_PORT,
  NEXUS_HILBERT_ADMIN_EMAIL, NEXUS_HILBERT_JWT_SECRET,
  NEXUS_HILBERT_SECRET_KEY, NEXUS_HILBERT_ADMIN_PASSWORD,
  NEXUS_HILBERT_PACKET_PARSER_TOKEN_SECRET,
  NEXUS_HILBERT_DB_DSN, NEXUS_HILBERT_YIDA_FORMS_TOKEN,
  NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN,
  NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN_PREVIOUS, MYSQL_ROOT_PASSWORD, MYSQL_PASSWORD,
  TLS_CERT, TLS_KEY (use existing PEM files instead of generating a self-signed cert)

The Alertmanager shadow webhook token is optional and never generated
automatically; set it only when intentionally enabling M1.5 shadow receive.
Use shadow-webhook-secret.sh to add or rotate it on an existing Secret without
rewriting the other keys.
EOF
}

while [[ "$#" -gt 0 ]]; do
  case "$1" in
    --force) force=true ;;
    --skip-tls) skip_tls=true ;;
    --env-file)
      [[ "$#" -ge 2 ]] || { echo "--env-file requires a path" >&2; exit 2; }
      env_file=$2
      explicit_env_file=true
      shift
      ;;
    -h|--help) usage; exit 0 ;;
    *) echo "unknown argument: $1" >&2; usage >&2; exit 2 ;;
  esac
  shift
done

if [[ -z "$env_file" && -f "$repo_root/deploy/.env" ]]; then
  env_file="$repo_root/deploy/.env"
fi
if [[ "$explicit_env_file" == true && ! -f "$env_file" ]]; then
  echo "env file not found: $env_file" >&2
  exit 1
fi

read_env_file() {
  local file=$1 key=$2 line k v
  [[ -f "$file" ]] || return 1
  while IFS= read -r line || [[ -n "$line" ]]; do
    line=${line%$'\r'}
    [[ "$line" =~ ^[[:space:]]*# ]] && continue
    line=${line#export }
    [[ "$line" == *=* ]] || continue
    k=${line%%=*}
    k=${k//[[:space:]]/}
    [[ "$k" == "$key" ]] || continue
    v=${line#*=}
    if [[ ${#v} -ge 2 && ( ( ${v:0:1} == '"' && ${v: -1} == '"' ) || ( ${v:0:1} == "'" && ${v: -1} == "'" ) ) ]]; then
      v=${v:1:${#v}-2}
    fi
    [[ -n "$v" ]] || return 1
    printf '%s' "$v"
    return 0
  done < "$file"
  return 1
}

resolve_value() {
  local key=$1
  local override=${!key:-}
  if [[ -n "$override" ]]; then
    printf '%s' "$override"
    return 0
  fi
  if [[ -n "$env_file" ]]; then
    read_env_file "$env_file" "$key" && return 0
  fi
  return 1
}

command -v kubectl >/dev/null 2>&1 || { echo "kubectl is required" >&2; exit 1; }
command -v openssl >/dev/null 2>&1 || { echo "openssl is required" >&2; exit 1; }

tmp_dir=""
cleanup() {
  if [[ -n "$tmp_dir" ]]; then
    rm -rf "$tmp_dir"
  fi
}
trap cleanup EXIT

if ! kubectl get namespace "$namespace" >/dev/null 2>&1; then
  if [[ -f "$script_dir/namespace.yaml" ]]; then
    kubectl apply -f "$script_dir/namespace.yaml"
  else
    kubectl create namespace "$namespace"
  fi
fi

if kubectl -n "$namespace" get secret "$secret_name" >/dev/null 2>&1 && [[ "$force" != true ]]; then
  echo "Secret $namespace/$secret_name already exists; skipping (use --force to recreate)." >&2
else
  if [[ -n "$env_file" && -f "$env_file" ]]; then
    echo "Reading Secret values from $env_file when present; missing values fall back to the environment or random generation." >&2
  fi
  mysql_db=$(resolve_value MYSQL_DATABASE || printf '%s' "nexus_hilbert")
  mysql_user=$(resolve_value MYSQL_USER || printf '%s' "nexus_hilbert")
  admin_email=$(resolve_value NEXUS_HILBERT_ADMIN_EMAIL || printf '%s' "admin@nexus-hilbert.local")
  jwt_secret=$(resolve_value NEXUS_HILBERT_JWT_SECRET || openssl rand -hex 32)
  secret_key=$(resolve_value NEXUS_HILBERT_SECRET_KEY || openssl rand -hex 32)
  admin_password_generated=false
  if admin_password=$(resolve_value NEXUS_HILBERT_ADMIN_PASSWORD); then
    :
  else
    admin_password=$(openssl rand -hex 12)
    admin_password_generated=true
  fi
  packet_parser_secret=$(resolve_value NEXUS_HILBERT_PACKET_PARSER_TOKEN_SECRET || openssl rand -hex 24)
  mysql_password=$(resolve_value MYSQL_PASSWORD || openssl rand -hex 16)
  mysql_root_password=$(resolve_value MYSQL_ROOT_PASSWORD || openssl rand -hex 16)
  if database_dsn=$(resolve_value NEXUS_HILBERT_DB_DSN); then
    :
  else
    database_dsn="${mysql_user}:${mysql_password}@tcp(${mysql_host}:${mysql_port})/${mysql_db}?parseTime=true&charset=utf8mb4&loc=Local"
  fi
  yida_forms_token=$(resolve_value NEXUS_HILBERT_YIDA_FORMS_TOKEN || true)
  alertmanager_webhook_token=$(resolve_value NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN || true)
  alertmanager_webhook_token_previous=$(resolve_value NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN_PREVIOUS || true)
  if [[ -n "$alertmanager_webhook_token_previous" && -z "$alertmanager_webhook_token" ]]; then
    echo "NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN_PREVIOUS requires NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN" >&2
    exit 1
  fi
  for value_name in alertmanager_webhook_token alertmanager_webhook_token_previous; do
    value=${!value_name}
    if [[ -n "$value" && "$value" =~ [[:space:]] ]]; then
      echo "$value_name must not contain whitespace" >&2
      exit 1
    fi
  done
  webhook_secret_args=()
  if [[ -n "$alertmanager_webhook_token" || -n "$alertmanager_webhook_token_previous" ]]; then
    if [[ -z "$tmp_dir" ]]; then
      tmp_dir=$(mktemp -d)
      chmod 700 "$tmp_dir"
    fi
    if [[ -n "$alertmanager_webhook_token" ]]; then
      printf '%s' "$alertmanager_webhook_token" >"$tmp_dir/NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN"
      chmod 600 "$tmp_dir/NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN"
      webhook_secret_args+=(--from-file="NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN=$tmp_dir/NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN")
    fi
    if [[ -n "$alertmanager_webhook_token_previous" ]]; then
      printf '%s' "$alertmanager_webhook_token_previous" >"$tmp_dir/NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN_PREVIOUS"
      chmod 600 "$tmp_dir/NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN_PREVIOUS"
      webhook_secret_args+=(--from-file="NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN_PREVIOUS=$tmp_dir/NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN_PREVIOUS")
    fi
  fi

  if [[ "$force" == true ]]; then
    echo "WARNING: overwriting $namespace/$secret_name; if MySQL has already initialized, update its users to match the new passwords." >&2
  fi

  kubectl -n "$namespace" create secret generic "$secret_name" \
    --from-literal=NEXUS_HILBERT_JWT_SECRET="$jwt_secret" \
    --from-literal=NEXUS_HILBERT_SECRET_KEY="$secret_key" \
    --from-literal=NEXUS_HILBERT_ADMIN_EMAIL="$admin_email" \
    --from-literal=NEXUS_HILBERT_ADMIN_PASSWORD="$admin_password" \
    --from-literal=NEXUS_HILBERT_PACKET_PARSER_TOKEN_SECRET="$packet_parser_secret" \
    --from-literal=NEXUS_HILBERT_DB_DSN="$database_dsn" \
    ${yida_forms_token:+--from-literal=NEXUS_HILBERT_YIDA_FORMS_TOKEN="$yida_forms_token"} \
    "${webhook_secret_args[@]}" \
    --from-literal=MYSQL_ROOT_PASSWORD="$mysql_root_password" \
    --from-literal=MYSQL_PASSWORD="$mysql_password" \
    --from-literal=MYSQL_DATABASE="$mysql_db" \
    --from-literal=MYSQL_USER="$mysql_user" \
    --dry-run=client -o yaml | kubectl apply -f -

  echo "Created Secret $namespace/$secret_name"
  if [[ "$admin_password_generated" == true ]]; then
    echo "Initial admin password: $admin_password"
    echo "Store this password securely; it is only printed once."
  else
    echo "Initial admin password came from the env file/environment (NEXUS_HILBERT_ADMIN_PASSWORD)."
  fi
fi

if [[ "$skip_tls" != true ]]; then
  if kubectl -n "$namespace" get secret "$tls_secret_name" >/dev/null 2>&1; then
    echo "TLS Secret $namespace/$tls_secret_name already exists; skipping." >&2
  else
    cert_file=${TLS_CERT:-}
    key_file=${TLS_KEY:-}
    if [[ -z "$cert_file" || -z "$key_file" ]]; then
      if [[ -z "$tmp_dir" ]]; then
        tmp_dir=$(mktemp -d)
        chmod 700 "$tmp_dir"
      fi
      cert_file="$tmp_dir/tls.crt"
      key_file="$tmp_dir/tls.key"
      openssl req -x509 -nodes -newkey rsa:2048 -days 3650 \
        -keyout "$key_file" \
        -out "$cert_file" \
        -subj "/CN=${domain}" \
        -addext "subjectAltName=DNS:${domain},DNS:aiops.cgzair.com" \
        -addext "basicConstraints=critical,CA:TRUE" \
        -addext "keyUsage=digitalSignature,keyEncipherment" \
        -addext "extendedKeyUsage=serverAuth" >/dev/null 2>&1
      echo "Generated self-signed certificate for ${domain}; clients must trust it or replace the Secret with an internal CA certificate." >&2
    else
      [[ -f "$cert_file" ]] || { echo "TLS_CERT not found: $cert_file" >&2; exit 1; }
      [[ -f "$key_file" ]] || { echo "TLS_KEY not found: $key_file" >&2; exit 1; }
    fi

    kubectl -n "$namespace" create secret tls "$tls_secret_name" \
      --cert="$cert_file" \
      --key="$key_file" \
      --dry-run=client -o yaml | kubectl apply -f -
    echo "Created TLS Secret $namespace/$tls_secret_name"
  fi
fi
