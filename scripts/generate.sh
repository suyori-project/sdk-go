#!/usr/bin/env bash
set -euo pipefail

contracts_dir="${1:-../contracts}"
repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
proto_root="${contracts_dir}/proto"
module_path="github.com/suyori-project/sdk-go"

if [ ! -f "${contracts_dir}/buf.yaml" ] || [ ! -d "${proto_root}" ]; then
  echo "Expected suyori-project/contracts checkout at: ${contracts_dir}" >&2
  exit 1
fi

for tool in protoc protoc-gen-go protoc-gen-connect-go; do
  if ! command -v "${tool}" >/dev/null 2>&1; then
    echo "Missing required codegen tool in PATH: ${tool}" >&2
    exit 1
  fi
done

mapfile -t proto_files < <(
  cd "${proto_root}"
  find suyori -type f -name '*.proto' | sort
)

if [ "${#proto_files[@]}" -eq 0 ]; then
  echo "No .proto files found under ${proto_root}/suyori" >&2
  exit 1
fi

go_opts=("--go_opt=module=${module_path}")
connect_opts=("--connect-go_opt=module=${module_path}")

for rel in "${proto_files[@]}"; do
  dir="$(dirname "${rel}")"
  # suyori/<area>/<ver> -> <area><ver> (e.g. suyori/plugin/v1 -> pluginv1)
  ver="$(basename "${dir}")"
  area="$(basename "$(dirname "${dir}")")"
  go_pkg="${module_path}/gen/${dir};${area}${ver}"
  go_opts+=("--go_opt=M${rel}=${go_pkg}")
  connect_opts+=("--connect-go_opt=M${rel}=${go_pkg}")
done

rm -rf "${repo_root}/gen/suyori"
mkdir -p "${repo_root}/gen"

protoc \
  -I "${proto_root}" \
  --go_out="${repo_root}" \
  "${go_opts[@]}" \
  --connect-go_out="${repo_root}" \
  "${connect_opts[@]}" \
  "${proto_files[@]}"

if git -C "${contracts_dir}" rev-parse HEAD >/dev/null 2>&1; then
  commit_sha="$(git -C "${contracts_dir}" rev-parse HEAD)"
  cat > "${repo_root}/contracts.lock" <<EOF
repository = "https://github.com/suyori-project/contracts"
commit = "${commit_sha}"
contract_version = "v1"
EOF
  echo "Generated Go Protobuf + ConnectRPC bindings for contracts commit ${commit_sha}"
else
  echo "Generated Go Protobuf + ConnectRPC bindings from ${contracts_dir}"
fi
