#!/usr/bin/env bash
# Checks the examples: `terraform fmt -check` over examples/, then
# `terraform validate -query` (which also checks .tfquery.hcl files) in each
# examples/scenarios directory, against a provider built from this checkout
# via dev_overrides.
#
# Scenarios using other providers (cloudflare, aws, ...) download them from
# the Registry. Offline, set SKIP_REMOTE_PROVIDERS=1 to report them as
# skipped.
#
# Usage: scripts/validate-examples.sh [scenario ...]
set -euo pipefail

repo=$(cd "$(dirname "$0")/.." && pwd)
cd "$repo"

export CHECKPOINT_DISABLE=1
export CGO_ENABLED=0
terraform=${TERRAFORM:-terraform}

work=$(mktemp -d "${TMPDIR:-/tmp}/validate-examples.XXXXXX")
trap 'rm -rf "$work"' EXIT

echo "==> terraform fmt -check -recursive examples"
"$terraform" fmt -check -recursive -diff examples

echo "==> building the provider"
mkdir -p "$work/bin"
go build -o "$work/bin/terraform-provider-resend" .

cat >"$work/terraformrc" <<RC
provider_installation {
  dev_overrides {
    "mattoddie/resend" = "$work/bin"
  }
  direct {}
}
RC
export TF_CLI_CONFIG_FILE="$work/terraformrc"
# Downloaded providers are shared across scenarios; set TF_PLUGIN_CACHE_DIR to
# keep them between runs (CI caches it).
export TF_PLUGIN_CACHE_DIR="${TF_PLUGIN_CACHE_DIR:-$work/plugin-cache}"
mkdir -p "$TF_PLUGIN_CACHE_DIR"

if [ $# -gt 0 ]; then
  scenarios=("$@")
else
  scenarios=()
  for d in examples/scenarios/*/; do
    scenarios+=("$(basename "$d")")
  done
fi

failed=()
skipped=()
for name in "${scenarios[@]}"; do
  src="examples/scenarios/$name"
  echo "==> $src"
  dir="$work/scenarios/$name"
  mkdir -p "$dir"
  cp -R "$src/." "$dir/"

  # init installs other providers; dev_overrides makes it skip resend.
  # Captured, not piped into grep -q, whose early exit fails pipefail.
  others=$(grep -Eho 'source[[:space:]]*=[[:space:]]*"[^"]+"' "$dir"/*.tf | grep -v '"mattoddie/resend"' || true)
  if [ -n "$others" ]; then
    if [ "${SKIP_REMOTE_PROVIDERS:-}" = 1 ]; then
      echo "    skipped: needs providers from the Terraform Registry (SKIP_REMOTE_PROVIDERS=1)"
      skipped+=("$name")
      continue
    fi
    if ! (cd "$dir" && "$terraform" init -backend=false -input=false -no-color >"$dir/init.log" 2>&1); then
      cat "$dir/init.log"
      echo "    terraform init failed. Without network access, run with SKIP_REMOTE_PROVIDERS=1."
      failed+=("$name")
      continue
    fi
  fi

  if (cd "$dir" && "$terraform" validate -query -no-color); then
    :
  else
    failed+=("$name")
  fi
done

echo
if [ ${#failed[@]} -gt 0 ]; then
  echo "FAILED: ${failed[*]}"
  exit 1
fi
if [ ${#skipped[@]} -gt 0 ]; then
  echo "Examples are formatted; validated every scenario except: ${skipped[*]}"
  exit 0
fi
echo "Examples are formatted and every scenario validates."
