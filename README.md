# Suyori Go SDK

> **Status:** Pre-alpha SDK (`0.x`, targeting `suyori-project/contracts` `v1.1.0`). Generated ConnectRPC/Protobuf v1 bindings (including `suyori.relay.v1`), streaming auth error propagation, 16-category conformance probes, and binary Protobuf + ProtoJSON wire tests are verified locally and in CI. Live end-to-end integration against `suyori-core` is tracked on the [Suyori Roadmap](https://github.com/orgs/suyori-project/projects/1).

Official Go bindings, plugin runtime helpers, conformance harness, and API client facades for [Suyori](https://github.com/suyori-project), dual-licensed under `MIT OR Apache-2.0`.

## Installation

```bash
go get github.com/suyori-project/sdk-go
```

Generated Protobuf and ConnectRPC v1 bindings from [`suyori-project/contracts`](https://github.com/suyori-project/contracts) are committed under `gen/suyori/...`, so downstream Go consumers need neither `protoc` nor `buf`.

## Packages

- `gen/suyori/...` — Pre-generated `google.golang.org/protobuf` messages and `connectrpc.com/connect` v1 clients/handlers (`commonv1`, `apiv1`/`apiv1connect`, `opsv1`/`opsv1connect`, `pluginv1`/`pluginv1connect`, `relayv1`/`relayv1connect`), pinned in `contracts.lock`.
- `secrets` — Redacted `SecretString` (`String`, `GoString`, `MarshalJSON`, `MarshalText`, `LogValue`) and `ReadSecretFile` supporting `file://` URIs and local paths.
- `plugin` — Validated `ManifestBuilder`, `Lifecycle` interface + `NewLifecycleHandler` implementing `PluginServiceHandler`, and `Server` hosting `PluginService` plus category handlers over HTTP/1.1 and HTTP/2 (`h2c`) with graceful `Shutdown`.
- `conformance` — Live `httptest.Server` ConnectRPC conformance harness (`AssertPluginConformance`, `CheckPluginConformance`, `CheckPluginConformanceURL`, `CheckWireSemantics`) verifying all 4 base `PluginService` RPCs, declared category capability/list probes across all 16 `PluginCategory` values, `CodeUnimplemented` on undeclared categories, and ConnectRPC `application/proto` + `application/json` + HTTP 404/415 wire semantics.
- `client` — Typed `NewPublicClient` facade covering all 8 Public API services (`Auth`, `Profile`, `Library`, `Media`, `View`, `Playback`, `WatchTogether`, `DataPortability`), read-only `NewOpsClient`, bearer-token interceptors (propagating `tokenFn` errors cleanly on both unary and streaming RPCs without sending unauthenticated requests or leaking secrets), and RFC 7636 PKCE S256 helpers (`GeneratePKCE`, `DerivePKCEChallenge`).

## Quickstart

### Authoring & Testing a Plugin

```go
package main

import (
	"context"
	"log"

	commonv1 "github.com/suyori-project/sdk-go/gen/suyori/common/v1"
	pluginv1 "github.com/suyori-project/sdk-go/gen/suyori/plugin/v1"
	"github.com/suyori-project/sdk-go/plugin"
)

type myPlugin struct {
	plugin.BaseLifecycle
	manifest *pluginv1.PluginManifest
}

func (p *myPlugin) Manifest() *pluginv1.PluginManifest { return p.manifest }

func (*myPlugin) HealthCheck(context.Context) (plugin.HealthReport, error) {
	return plugin.Healthy("ok"), nil
}

func main() {
	manifest, err := plugin.NewManifestBuilder("example-meta", "Example Metadata", "0.1.0", "MIT OR Apache-2.0").
		Category(pluginv1.PluginCategory_PLUGIN_CATEGORY_METADATA).
		Domain(commonv1.MediaDomain_MEDIA_DOMAIN_ANIME).
		Build()
	if err != nil {
		log.Fatal(err)
	}

	srv := plugin.NewServer(&myPlugin{manifest: manifest})
	// Register category handlers via srv.Handle(pluginv1connect.NewMetadataPluginServiceHandler(...))
	log.Fatal(srv.ListenAndServe(":8080"))
}
```

Verify `PluginService`, declared category handlers, undeclared `CodeUnimplemented` behavior, and ConnectRPC wire semantics in your tests:

```go
conformance.AssertPluginConformance(t, srv.Handler())
```

### Calling Public & Ops APIs

```go
pkce, err := client.GeneratePKCE()
pub := client.NewPublicClient(http.DefaultClient, "https://suyori.example.com")
ops := client.NewOpsClient(http.DefaultClient, "https://ops.suyori.example.com")
```

## Development & Validation

CI runs `gofmt`, `go vet`, `staticcheck`, `go test -race`, and repository hygiene checks on every push and pull request:

```bash
test -z "$(gofmt -l .)"
go vet ./...
staticcheck ./...
go test -race ./...
```

To regenerate `gen/suyori/...` and `contracts.lock` from a local checkout of `suyori-project/contracts`:

```bash
./scripts/generate.sh ../contracts
```

## Documentation & Contributing

- Plugin authoring guide: [`suyori-project/docs`](https://github.com/suyori-project/docs/blob/main/developers/plugins.md).
- Contribution guidelines: [CONTRIBUTING.md](https://github.com/suyori-project/.github/blob/main/CONTRIBUTING.md).
