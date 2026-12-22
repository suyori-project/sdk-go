package conformance

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"connectrpc.com/connect"
	commonv1 "github.com/suyori-project/sdk-go/gen/suyori/common/v1"
	pluginv1 "github.com/suyori-project/sdk-go/gen/suyori/plugin/v1"
	"github.com/suyori-project/sdk-go/gen/suyori/plugin/v1/pluginv1connect"
)

// CategoryCheckResult records the conformance probe outcome for one PluginCategory.
type CategoryCheckResult struct {
	Category  pluginv1.PluginCategory
	Declared  bool
	Procedure string
	ErrorCode connect.Code
}

type categoryProbe struct {
	category  pluginv1.PluginCategory
	procedure string
	// probe executes the category's capability or existence RPC.
	// When declared is true, it validates the success response (or, for categories
	// without a dedicated capability RPC, rejects CodeUnimplemented).
	// When declared is false, the caller asserts connect.CodeOf(err) == connect.CodeUnimplemented.
	probe func(ctx context.Context, httpClient connect.HTTPClient, baseURL string, opts []connect.ClientOption, declared bool) error
}

func probeRef() *commonv1.CanonicalRef {
	return &commonv1.CanonicalRef{
		CanonicalId: "conformance-probe",
		Domain:      commonv1.MediaDomain_MEDIA_DOMAIN_MOVIE,
	}
}

// checkCapabilitiesProbe handles categories with a dedicated Get*Capabilities RPC
// returning a non-nil capabilities message.
func checkCapabilitiesProbe(err error, hasCaps bool, declared bool, proc string) error {
	if !declared {
		return err
	}
	if err != nil {
		return fmt.Errorf("declared category RPC %s failed: %w", proc, err)
	}
	if !hasCaps {
		return fmt.Errorf("declared category RPC %s returned nil capabilities", proc)
	}
	return nil
}

// checkRouteOnlyProbe handles categories without a zero-arg capability RPC:
// any response other than CodeUnimplemented proves the service handler is wired.
func checkRouteOnlyProbe(err error, declared bool, proc string) error {
	if !declared {
		return err
	}
	if err != nil && connect.CodeOf(err) == connect.CodeUnimplemented {
		return fmt.Errorf("declared category RPC %s returned CodeUnimplemented", proc)
	}
	if err != nil {
		code := connect.CodeOf(err)
		if code != connect.CodeInvalidArgument && code != connect.CodeNotFound {
			return fmt.Errorf("declared category RPC %s failed with unexpected error: %w", proc, err)
		}
	}
	return nil
}

func allCategoryProbes() []categoryProbe {
	return []categoryProbe{
		{
			category:  pluginv1.PluginCategory_PLUGIN_CATEGORY_IDENTITY,
			procedure: pluginv1connect.IdentityPluginServiceGetIdentityCapabilitiesProcedure,
			probe: func(ctx context.Context, c connect.HTTPClient, u string, opts []connect.ClientOption, declared bool) error {
				resp, err := pluginv1connect.NewIdentityPluginServiceClient(c, u, opts...).
					GetIdentityCapabilities(ctx, connect.NewRequest(&pluginv1.GetIdentityCapabilitiesRequest{}))
				return checkCapabilitiesProbe(err, resp != nil && resp.Msg.GetCapabilities() != nil, declared,
					pluginv1connect.IdentityPluginServiceGetIdentityCapabilitiesProcedure)
			},
		},
		{
			category:  pluginv1.PluginCategory_PLUGIN_CATEGORY_LIBRARY,
			procedure: pluginv1connect.LibraryPluginServiceGetLibraryCapabilitiesProcedure,
			probe: func(ctx context.Context, c connect.HTTPClient, u string, opts []connect.ClientOption, declared bool) error {
				resp, err := pluginv1connect.NewLibraryPluginServiceClient(c, u, opts...).
					GetLibraryCapabilities(ctx, connect.NewRequest(&pluginv1.GetLibraryCapabilitiesRequest{}))
				return checkCapabilitiesProbe(err, resp != nil && resp.Msg.GetCapabilities() != nil, declared,
					pluginv1connect.LibraryPluginServiceGetLibraryCapabilitiesProcedure)
			},
		},
		{
			category:  pluginv1.PluginCategory_PLUGIN_CATEGORY_METADATA,
			procedure: pluginv1connect.MetadataPluginServiceGetMetadataCapabilitiesProcedure,
			probe: func(ctx context.Context, c connect.HTTPClient, u string, opts []connect.ClientOption, declared bool) error {
				resp, err := pluginv1connect.NewMetadataPluginServiceClient(c, u, opts...).
					GetMetadataCapabilities(ctx, connect.NewRequest(&pluginv1.GetMetadataCapabilitiesRequest{}))
				return checkCapabilitiesProbe(err, resp != nil && resp.Msg.GetCapabilities() != nil, declared,
					pluginv1connect.MetadataPluginServiceGetMetadataCapabilitiesProcedure)
			},
		},
		{
			category:  pluginv1.PluginCategory_PLUGIN_CATEGORY_MAPPING,
			procedure: pluginv1connect.MappingPluginServiceGetMappingCapabilitiesProcedure,
			probe: func(ctx context.Context, c connect.HTTPClient, u string, opts []connect.ClientOption, declared bool) error {
				resp, err := pluginv1connect.NewMappingPluginServiceClient(c, u, opts...).
					GetMappingCapabilities(ctx, connect.NewRequest(&pluginv1.GetMappingCapabilitiesRequest{}))
				return checkCapabilitiesProbe(err, resp != nil && resp.Msg.GetCapabilities() != nil, declared,
					pluginv1connect.MappingPluginServiceGetMappingCapabilitiesProcedure)
			},
		},
		{
			category:  pluginv1.PluginCategory_PLUGIN_CATEGORY_CATALOG,
			procedure: pluginv1connect.CatalogPluginServiceListCatalogDefinitionsProcedure,
			probe: func(ctx context.Context, c connect.HTTPClient, u string, opts []connect.ClientOption, declared bool) error {
				_, err := pluginv1connect.NewCatalogPluginServiceClient(c, u, opts...).
					ListCatalogDefinitions(ctx, connect.NewRequest(&pluginv1.ListCatalogDefinitionsRequest{}))
				if declared && err != nil {
					return fmt.Errorf("declared category RPC %s failed: %w",
						pluginv1connect.CatalogPluginServiceListCatalogDefinitionsProcedure, err)
				}
				return err
			},
		},
		{
			category:  pluginv1.PluginCategory_PLUGIN_CATEGORY_RECOMMENDATION,
			procedure: pluginv1connect.RecommendationPluginServiceGetRecommendationCapabilitiesProcedure,
			probe: func(ctx context.Context, c connect.HTTPClient, u string, opts []connect.ClientOption, declared bool) error {
				resp, err := pluginv1connect.NewRecommendationPluginServiceClient(c, u, opts...).
					GetRecommendationCapabilities(ctx, connect.NewRequest(&pluginv1.GetRecommendationCapabilitiesRequest{}))
				return checkCapabilitiesProbe(err, resp != nil && resp.Msg.GetCapabilities() != nil, declared,
					pluginv1connect.RecommendationPluginServiceGetRecommendationCapabilitiesProcedure)
			},
		},
		{
			category:  pluginv1.PluginCategory_PLUGIN_CATEGORY_INDEXER,
			procedure: pluginv1connect.IndexerPluginServiceGetIndexerCapabilitiesProcedure,
			probe: func(ctx context.Context, c connect.HTTPClient, u string, opts []connect.ClientOption, declared bool) error {
				resp, err := pluginv1connect.NewIndexerPluginServiceClient(c, u, opts...).
					GetIndexerCapabilities(ctx, connect.NewRequest(&pluginv1.GetIndexerCapabilitiesRequest{}))
				return checkCapabilitiesProbe(err, resp != nil && resp.Msg.GetCapabilities() != nil, declared,
					pluginv1connect.IndexerPluginServiceGetIndexerCapabilitiesProcedure)
			},
		},
		{
			category:  pluginv1.PluginCategory_PLUGIN_CATEGORY_RELEASE_INTELLIGENCE,
			procedure: pluginv1connect.ReleaseIntelligencePluginServiceGetReleaseIntelligenceCapabilitiesProcedure,
			probe: func(ctx context.Context, c connect.HTTPClient, u string, opts []connect.ClientOption, declared bool) error {
				resp, err := pluginv1connect.NewReleaseIntelligencePluginServiceClient(c, u, opts...).
					GetReleaseIntelligenceCapabilities(ctx, connect.NewRequest(&pluginv1.GetReleaseIntelligenceCapabilitiesRequest{}))
				return checkCapabilitiesProbe(err, resp != nil && resp.Msg.GetCapabilities() != nil, declared,
					pluginv1connect.ReleaseIntelligencePluginServiceGetReleaseIntelligenceCapabilitiesProcedure)
			},
		},
		{
			category:  pluginv1.PluginCategory_PLUGIN_CATEGORY_SOURCE,
			procedure: pluginv1connect.SourcePluginServiceGetSourceCapabilitiesProcedure,
			probe: func(ctx context.Context, c connect.HTTPClient, u string, opts []connect.ClientOption, declared bool) error {
				resp, err := pluginv1connect.NewSourcePluginServiceClient(c, u, opts...).
					GetSourceCapabilities(ctx, connect.NewRequest(&pluginv1.GetSourceCapabilitiesRequest{}))
				return checkCapabilitiesProbe(err, resp != nil && resp.Msg.GetCapabilities() != nil, declared,
					pluginv1connect.SourcePluginServiceGetSourceCapabilitiesProcedure)
			},
		},
		{
			category:  pluginv1.PluginCategory_PLUGIN_CATEGORY_STORAGE,
			procedure: pluginv1connect.StoragePluginServiceGetStorageCapabilitiesProcedure,
			probe: func(ctx context.Context, c connect.HTTPClient, u string, opts []connect.ClientOption, declared bool) error {
				resp, err := pluginv1connect.NewStoragePluginServiceClient(c, u, opts...).
					GetStorageCapabilities(ctx, connect.NewRequest(&pluginv1.GetStorageCapabilitiesRequest{}))
				return checkCapabilitiesProbe(err, resp != nil && resp.Msg.GetCapabilities() != nil, declared,
					pluginv1connect.StoragePluginServiceGetStorageCapabilitiesProcedure)
			},
		},
		{
			category:  pluginv1.PluginCategory_PLUGIN_CATEGORY_SUBTITLES,
			procedure: pluginv1connect.SubtitlesPluginServiceSearchSubtitlesProcedure,
			probe: func(ctx context.Context, c connect.HTTPClient, u string, opts []connect.ClientOption, declared bool) error {
				_, err := pluginv1connect.NewSubtitlesPluginServiceClient(c, u, opts...).
					SearchSubtitles(ctx, connect.NewRequest(&pluginv1.SearchSubtitlesRequest{Media: probeRef()}))
				return checkRouteOnlyProbe(err, declared, pluginv1connect.SubtitlesPluginServiceSearchSubtitlesProcedure)
			},
		},
		{
			category:  pluginv1.PluginCategory_PLUGIN_CATEGORY_PLAYBACK_ENRICHMENT,
			procedure: pluginv1connect.PlaybackEnrichmentPluginServiceGetPlaybackSegmentsProcedure,
			probe: func(ctx context.Context, c connect.HTTPClient, u string, opts []connect.ClientOption, declared bool) error {
				_, err := pluginv1connect.NewPlaybackEnrichmentPluginServiceClient(c, u, opts...).
					GetPlaybackSegments(ctx, connect.NewRequest(&pluginv1.GetPlaybackSegmentsRequest{Media: probeRef()}))
				return checkRouteOnlyProbe(err, declared, pluginv1connect.PlaybackEnrichmentPluginServiceGetPlaybackSegmentsProcedure)
			},
		},
		{
			category:  pluginv1.PluginCategory_PLUGIN_CATEGORY_PLAYBACK_TRANSFORM,
			procedure: pluginv1connect.PlaybackTransformPluginServiceGetTransformCapabilitiesProcedure,
			probe: func(ctx context.Context, c connect.HTTPClient, u string, opts []connect.ClientOption, declared bool) error {
				resp, err := pluginv1connect.NewPlaybackTransformPluginServiceClient(c, u, opts...).
					GetTransformCapabilities(ctx, connect.NewRequest(&pluginv1.GetTransformCapabilitiesRequest{}))
				return checkCapabilitiesProbe(err, resp != nil && resp.Msg.GetCapabilities() != nil, declared,
					pluginv1connect.PlaybackTransformPluginServiceGetTransformCapabilitiesProcedure)
			},
		},
		{
			category:  pluginv1.PluginCategory_PLUGIN_CATEGORY_NOTIFICATIONS,
			procedure: pluginv1connect.NotificationsPluginServiceGetNotificationCapabilitiesProcedure,
			probe: func(ctx context.Context, c connect.HTTPClient, u string, opts []connect.ClientOption, declared bool) error {
				resp, err := pluginv1connect.NewNotificationsPluginServiceClient(c, u, opts...).
					GetNotificationCapabilities(ctx, connect.NewRequest(&pluginv1.GetNotificationCapabilitiesRequest{}))
				return checkCapabilitiesProbe(err, resp != nil && resp.Msg.GetCapabilities() != nil, declared,
					pluginv1connect.NotificationsPluginServiceGetNotificationCapabilitiesProcedure)
			},
		},
		{
			category:  pluginv1.PluginCategory_PLUGIN_CATEGORY_PRESENCE,
			procedure: pluginv1connect.PresencePluginServiceGetPresenceCapabilitiesProcedure,
			probe: func(ctx context.Context, c connect.HTTPClient, u string, opts []connect.ClientOption, declared bool) error {
				resp, err := pluginv1connect.NewPresencePluginServiceClient(c, u, opts...).
					GetPresenceCapabilities(ctx, connect.NewRequest(&pluginv1.GetPresenceCapabilitiesRequest{}))
				return checkCapabilitiesProbe(err, resp != nil && resp.Msg.GetCapabilities() != nil, declared,
					pluginv1connect.PresencePluginServiceGetPresenceCapabilitiesProcedure)
			},
		},
		{
			category:  pluginv1.PluginCategory_PLUGIN_CATEGORY_IMPORT_EXPORT,
			procedure: pluginv1connect.ImportExportPluginServiceGetImportExportCapabilitiesProcedure,
			probe: func(ctx context.Context, c connect.HTTPClient, u string, opts []connect.ClientOption, declared bool) error {
				resp, err := pluginv1connect.NewImportExportPluginServiceClient(c, u, opts...).
					GetImportExportCapabilities(ctx, connect.NewRequest(&pluginv1.GetImportExportCapabilitiesRequest{}))
				return checkCapabilitiesProbe(err, resp != nil && resp.Msg.GetCapabilities() != nil, declared,
					pluginv1connect.ImportExportPluginServiceGetImportExportCapabilitiesProcedure)
			},
		},
	}
}

func checkCategories(
	ctx context.Context,
	httpClient connect.HTTPClient,
	baseURL string,
	manifest *pluginv1.PluginManifest,
	opts []connect.ClientOption,
) (map[pluginv1.PluginCategory]CategoryCheckResult, error) {
	declared := manifest.GetCategories()
	results := make(map[pluginv1.PluginCategory]CategoryCheckResult, 16)

	for _, p := range allCategoryProbes() {
		isDeclared := slices.Contains(declared, p.category)
		err := p.probe(ctx, httpClient, baseURL, opts, isDeclared)
		if isDeclared {
			if err != nil {
				return nil, fmt.Errorf("category %s: %w", p.category, err)
			}
			results[p.category] = CategoryCheckResult{
				Category:  p.category,
				Declared:  true,
				Procedure: p.procedure,
			}
			continue
		}

		// Undeclared categories must fail closed with CodeUnimplemented.
		if err == nil {
			return nil, fmt.Errorf("undeclared category %s (%s) succeeded, want CodeUnimplemented", p.category, p.procedure)
		}
		code := connect.CodeOf(err)
		if code != connect.CodeUnimplemented {
			return nil, fmt.Errorf("undeclared category %s (%s) returned %v, want CodeUnimplemented", p.category, p.procedure, code)
		}
		results[p.category] = CategoryCheckResult{
			Category:  p.category,
			Declared:  false,
			Procedure: p.procedure,
			ErrorCode: code,
		}
	}

	if len(results) == 0 {
		return nil, errors.New("no category probes executed")
	}
	return results, nil
}
