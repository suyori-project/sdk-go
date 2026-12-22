package plugin_test

import (
	"strings"
	"testing"

	commonv1 "github.com/suyori-project/sdk-go/gen/suyori/common/v1"
	pluginv1 "github.com/suyori-project/sdk-go/gen/suyori/plugin/v1"
	"github.com/suyori-project/sdk-go/plugin"
)

func TestManifestBuilder(t *testing.T) {
	t.Parallel()

	builder := plugin.NewManifestBuilder("metadata_sample", "Sample Metadata Plugin", "1.2.3-rc.1+build.7", "MIT OR Apache-2.0").
		Category(pluginv1.PluginCategory_PLUGIN_CATEGORY_METADATA, pluginv1.PluginCategory_PLUGIN_CATEGORY_METADATA).
		Category(pluginv1.PluginCategory_PLUGIN_CATEGORY_MAPPING).
		Domain(commonv1.MediaDomain_MEDIA_DOMAIN_ANIME, commonv1.MediaDomain_MEDIA_DOMAIN_ANIME, commonv1.MediaDomain_MEDIA_DOMAIN_SHOW).
		EgressHost("api.example.test", "api.example.test", "cdn.example.test").
		SupportsBatching(true)

	manifest, err := builder.Build()
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	if manifest.GetId() != "metadata_sample" {
		t.Errorf("id = %q, want metadata_sample", manifest.GetId())
	}
	if manifest.GetContractVersion() != plugin.ContractVersion {
		t.Errorf("contract_version = %q, want %q", manifest.GetContractVersion(), plugin.ContractVersion)
	}
	if len(manifest.GetCategories()) != 2 {
		t.Errorf("categories len = %d, want 2 (deduplicated)", len(manifest.GetCategories()))
	}
	if len(manifest.GetSupportedDomains()) != 2 {
		t.Errorf("supported_domains len = %d, want 2 (deduplicated)", len(manifest.GetSupportedDomains()))
	}
	if len(manifest.GetEgressHostsHint()) != 2 {
		t.Errorf("egress_hosts_hint len = %d, want 2 (deduplicated)", len(manifest.GetEgressHostsHint()))
	}
	if !manifest.GetSupportsBatching() {
		t.Error("supports_batching = false, want true")
	}

	// Mutating returned manifest must not affect future Build() calls.
	manifest.Name = "mutated"
	second, err := builder.Build()
	if err != nil {
		t.Fatalf("second Build() error = %v", err)
	}
	if second.GetName() != "Sample Metadata Plugin" {
		t.Errorf("second Build() name = %q, want original", second.GetName())
	}
}

func TestManifestValidationErrors(t *testing.T) {
	t.Parallel()

	longValidID := "a" + strings.Repeat("b", 62) // 63 chars
	tooLongID := "a" + strings.Repeat("b", 63)   // 64 chars

	if err := plugin.ValidateIdentifier("ab"); err != nil {
		t.Errorf("ValidateIdentifier(ab) error = %v", err)
	}
	if err := plugin.ValidateIdentifier(longValidID); err != nil {
		t.Errorf("ValidateIdentifier(63 chars) error = %v", err)
	}

	cases := []struct {
		name    string
		builder func() (*pluginv1.PluginManifest, error)
	}{
		{name: "id too short", builder: func() (*pluginv1.PluginManifest, error) {
			return plugin.NewManifestBuilder("a", "Name", "0.1.0", "MIT").Category(pluginv1.PluginCategory_PLUGIN_CATEGORY_METADATA).Build()
		}},
		{name: "id too long", builder: func() (*pluginv1.PluginManifest, error) {
			return plugin.NewManifestBuilder(tooLongID, "Name", "0.1.0", "MIT").Category(pluginv1.PluginCategory_PLUGIN_CATEGORY_METADATA).Build()
		}},
		{name: "id starts with digit", builder: func() (*pluginv1.PluginManifest, error) {
			return plugin.NewManifestBuilder("1plugin", "Name", "0.1.0", "MIT").Category(pluginv1.PluginCategory_PLUGIN_CATEGORY_METADATA).Build()
		}},
		{name: "id uppercase", builder: func() (*pluginv1.PluginManifest, error) {
			return plugin.NewManifestBuilder("MyPlugin", "Name", "0.1.0", "MIT").Category(pluginv1.PluginCategory_PLUGIN_CATEGORY_METADATA).Build()
		}},
		{name: "id illegal dot", builder: func() (*pluginv1.PluginManifest, error) {
			return plugin.NewManifestBuilder("my.plugin", "Name", "0.1.0", "MIT").Category(pluginv1.PluginCategory_PLUGIN_CATEGORY_METADATA).Build()
		}},
		{name: "empty name", builder: func() (*pluginv1.PluginManifest, error) {
			return plugin.NewManifestBuilder("valid-id", "   ", "0.1.0", "MIT").Category(pluginv1.PluginCategory_PLUGIN_CATEGORY_METADATA).Build()
		}},
		{name: "semver with v prefix", builder: func() (*pluginv1.PluginManifest, error) {
			return plugin.NewManifestBuilder("valid-id", "Name", "v0.1.0", "MIT").Category(pluginv1.PluginCategory_PLUGIN_CATEGORY_METADATA).Build()
		}},
		{name: "semver missing patch", builder: func() (*pluginv1.PluginManifest, error) {
			return plugin.NewManifestBuilder("valid-id", "Name", "1.0", "MIT").Category(pluginv1.PluginCategory_PLUGIN_CATEGORY_METADATA).Build()
		}},
		{name: "semver leading zero", builder: func() (*pluginv1.PluginManifest, error) {
			return plugin.NewManifestBuilder("valid-id", "Name", "01.2.3", "MIT").Category(pluginv1.PluginCategory_PLUGIN_CATEGORY_METADATA).Build()
		}},
		{name: "empty license", builder: func() (*pluginv1.PluginManifest, error) {
			return plugin.NewManifestBuilder("valid-id", "Name", "0.1.0", " ").Category(pluginv1.PluginCategory_PLUGIN_CATEGORY_METADATA).Build()
		}},
		{name: "no categories", builder: func() (*pluginv1.PluginManifest, error) {
			return plugin.NewManifestBuilder("valid-id", "Name", "0.1.0", "MIT").Build()
		}},
		{name: "unspecified category", builder: func() (*pluginv1.PluginManifest, error) {
			return plugin.NewManifestBuilder("valid-id", "Name", "0.1.0", "MIT").Category(pluginv1.PluginCategory_PLUGIN_CATEGORY_UNSPECIFIED).Build()
		}},
		{name: "unspecified domain", builder: func() (*pluginv1.PluginManifest, error) {
			return plugin.NewManifestBuilder("valid-id", "Name", "0.1.0", "MIT").Category(pluginv1.PluginCategory_PLUGIN_CATEGORY_METADATA).Domain(commonv1.MediaDomain_MEDIA_DOMAIN_UNSPECIFIED).Build()
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := tc.builder(); err == nil {
				t.Fatalf("Build() succeeded for %q, want error", tc.name)
			}
		})
	}

	if err := plugin.ValidateManifest(nil); err == nil {
		t.Error("ValidateManifest(nil) succeeded, want error")
	}
	wrongContract := &pluginv1.PluginManifest{
		Id: "sample-plugin", Name: "Sample", Version: "0.1.0", ContractVersion: "v2",
		LicenseSpdx: "MIT", Categories: []pluginv1.PluginCategory{pluginv1.PluginCategory_PLUGIN_CATEGORY_METADATA},
	}
	if err := plugin.ValidateManifest(wrongContract); err == nil {
		t.Error("ValidateManifest(v2) succeeded, want error")
	}
}
