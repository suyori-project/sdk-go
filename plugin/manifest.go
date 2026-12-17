// Package plugin provides validated manifest construction, mandatory PluginService
// lifecycle adapters, and an HTTP/1.1 + HTTP/2 (h2c) ConnectRPC server helper.
package plugin

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	commonv1 "github.com/suyori-project/sdk-go/gen/suyori/common/v1"
	pluginv1 "github.com/suyori-project/sdk-go/gen/suyori/plugin/v1"
	"google.golang.org/protobuf/proto"
)

// ContractVersion is the Suyori plugin contract version targeted by this SDK.
const ContractVersion = "v1"

var (
	identifierPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{1,62}$`)
	semverPattern     = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-((?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*)(?:\.(?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*))*))?(?:\+([0-9a-zA-Z-]+(?:\.[0-9a-zA-Z-]+)*))?$`)
)

// ValidateIdentifier enforces Suyori's identifier syntax (^[a-z][a-z0-9_-]{1,62}$).
func ValidateIdentifier(id string) error {
	if !identifierPattern.MatchString(id) {
		return fmt.Errorf("invalid plugin identifier %q: must match ^[a-z][a-z0-9_-]{1,62}$", id)
	}
	return nil
}

// ValidateSemVer enforces strict Semantic Versioning 2.0.0 syntax (without leading "v").
func ValidateSemVer(version string) error {
	if !semverPattern.MatchString(version) {
		return fmt.Errorf("invalid version %q: must be valid SemVer 2.0.0 (e.g. 1.0.0)", version)
	}
	return nil
}

// ValidateManifest checks all Suyori v1 PluginManifest invariants.
func ValidateManifest(m *pluginv1.PluginManifest) error {
	if m == nil {
		return errors.New("manifest must not be nil")
	}
	if err := ValidateIdentifier(m.GetId()); err != nil {
		return err
	}
	if strings.TrimSpace(m.GetName()) == "" {
		return errors.New("manifest name must not be empty")
	}
	if err := ValidateSemVer(m.GetVersion()); err != nil {
		return fmt.Errorf("manifest %w", err)
	}
	if m.GetContractVersion() != ContractVersion {
		return fmt.Errorf("manifest contract_version %q does not match expected %q", m.GetContractVersion(), ContractVersion)
	}
	if strings.TrimSpace(m.GetLicenseSpdx()) == "" {
		return errors.New("manifest license_spdx must not be empty")
	}
	categories := m.GetCategories()
	if len(categories) == 0 {
		return errors.New("manifest must declare at least one plugin category")
	}
	for _, cat := range categories {
		if cat == pluginv1.PluginCategory_PLUGIN_CATEGORY_UNSPECIFIED {
			return errors.New("manifest must not include PLUGIN_CATEGORY_UNSPECIFIED")
		}
		if _, ok := pluginv1.PluginCategory_name[int32(cat)]; !ok {
			return fmt.Errorf("manifest contains unknown plugin category %d", cat)
		}
	}
	for _, domain := range m.GetSupportedDomains() {
		if domain == commonv1.MediaDomain_MEDIA_DOMAIN_UNSPECIFIED {
			return errors.New("manifest must not include MEDIA_DOMAIN_UNSPECIFIED")
		}
		if _, ok := commonv1.MediaDomain_name[int32(domain)]; !ok {
			return fmt.Errorf("manifest contains unknown media domain %d", domain)
		}
	}
	return nil
}

// ManifestBuilder constructs and validates a suyori.plugin.v1.PluginManifest.
type ManifestBuilder struct {
	id               string
	name             string
	version          string
	licenseSPDX      string
	categories       []pluginv1.PluginCategory
	supportedDomains []commonv1.MediaDomain
	egressHostsHint  []string
	supportsBatching bool
}

// NewManifestBuilder initializes a builder with required plugin identity metadata.
func NewManifestBuilder(id, name, version, licenseSPDX string) *ManifestBuilder {
	return &ManifestBuilder{
		id:          id,
		name:        name,
		version:     version,
		licenseSPDX: licenseSPDX,
	}
}

// Category declares one or more implemented plugin categories, deduplicating repeated entries.
func (b *ManifestBuilder) Category(categories ...pluginv1.PluginCategory) *ManifestBuilder {
	for _, cat := range categories {
		if !slices.Contains(b.categories, cat) {
			b.categories = append(b.categories, cat)
		}
	}
	return b
}

// Domain declares one or more supported canonical media domains, deduplicating repeated entries.
func (b *ManifestBuilder) Domain(domains ...commonv1.MediaDomain) *ManifestBuilder {
	for _, domain := range domains {
		if !slices.Contains(b.supportedDomains, domain) {
			b.supportedDomains = append(b.supportedDomains, domain)
		}
	}
	return b
}

// EgressHost declares outbound host hints for narrow operator egress policies.
func (b *ManifestBuilder) EgressHost(hosts ...string) *ManifestBuilder {
	for _, host := range hosts {
		trimmed := strings.TrimSpace(host)
		if trimmed != "" && !slices.Contains(b.egressHostsHint, trimmed) {
			b.egressHostsHint = append(b.egressHostsHint, trimmed)
		}
	}
	return b
}

// SupportsBatching configures whether this plugin supports batched RPC operations.
func (b *ManifestBuilder) SupportsBatching(enabled bool) *ManifestBuilder {
	b.supportsBatching = enabled
	return b
}

// Build validates all fields and returns an immutable copy of the resulting PluginManifest.
func (b *ManifestBuilder) Build() (*pluginv1.PluginManifest, error) {
	manifest := &pluginv1.PluginManifest{
		Id:               b.id,
		Name:             b.name,
		Version:          b.version,
		ContractVersion:  ContractVersion,
		LicenseSpdx:      b.licenseSPDX,
		Categories:       slices.Clone(b.categories),
		SupportedDomains: slices.Clone(b.supportedDomains),
		EgressHostsHint:  slices.Clone(b.egressHostsHint),
		SupportsBatching: b.supportsBatching,
	}
	if err := ValidateManifest(manifest); err != nil {
		return nil, err
	}
	return proto.CloneOf(manifest), nil
}
