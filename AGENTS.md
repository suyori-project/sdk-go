# Repository Instructions (`sdk-go`)

## Scope
Official Go contract bindings (`gen/suyori/...`), plugin runtime and conformance helpers (`secrets`, `plugin`, `conformance`), and typed Public/Ops API client facades (`client`) generated from `suyori-project/contracts`.

## Rules
- Preserve `MIT OR Apache-2.0` licensing across the module and keep all dependencies permissively licensed.
- Keep `gen/suyori/...` and `contracts.lock` committed and reproducible via `./scripts/generate.sh` so consumers never require `protoc` or `buf`.
- Keep the SDK strictly transport-, lifecycle-, conformance-, and client-focused; do not embed domain policies (ranking, sync conflict resolution, guardrails).
- Never log, marshal, or expose secret values in error messages, `String()`, `GoString()`, `MarshalJSON()`, or structured logs.
- Remain strictly protocol-generic and uphold the public repository legal firewall.

## Validation & Workflow
- Run `gofmt -l .`, `go vet ./...`, and `go test -race ./...` before committing.
- Sign commits with SSH (`git commit -S`) and keep history linear.
