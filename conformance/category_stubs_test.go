package conformance_test

import (
	"context"

	"connectrpc.com/connect"
	pluginv1 "github.com/suyori-project/sdk-go/gen/suyori/plugin/v1"
	"github.com/suyori-project/sdk-go/gen/suyori/plugin/v1/pluginv1connect"
	"github.com/suyori-project/sdk-go/plugin"
)

type stubIdentity struct {
	pluginv1connect.UnimplementedIdentityPluginServiceHandler
	nilCaps bool
}

func (s stubIdentity) GetIdentityCapabilities(context.Context, *connect.Request[pluginv1.GetIdentityCapabilitiesRequest]) (*connect.Response[pluginv1.GetIdentityCapabilitiesResponse], error) {
	if s.nilCaps {
		return connect.NewResponse(&pluginv1.GetIdentityCapabilitiesResponse{}), nil
	}
	return connect.NewResponse(&pluginv1.GetIdentityCapabilitiesResponse{Capabilities: &pluginv1.IdentityCapabilities{}}), nil
}

type stubLibrary struct {
	pluginv1connect.UnimplementedLibraryPluginServiceHandler
}

func (stubLibrary) GetLibraryCapabilities(context.Context, *connect.Request[pluginv1.GetLibraryCapabilitiesRequest]) (*connect.Response[pluginv1.GetLibraryCapabilitiesResponse], error) {
	return connect.NewResponse(&pluginv1.GetLibraryCapabilitiesResponse{Capabilities: &pluginv1.LibraryCapabilities{}}), nil
}

type stubMetadata struct {
	pluginv1connect.UnimplementedMetadataPluginServiceHandler
}

func (stubMetadata) GetMetadataCapabilities(context.Context, *connect.Request[pluginv1.GetMetadataCapabilitiesRequest]) (*connect.Response[pluginv1.GetMetadataCapabilitiesResponse], error) {
	return connect.NewResponse(&pluginv1.GetMetadataCapabilitiesResponse{Capabilities: &pluginv1.MetadataCapabilities{}}), nil
}

type stubMapping struct {
	pluginv1connect.UnimplementedMappingPluginServiceHandler
}

func (stubMapping) GetMappingCapabilities(context.Context, *connect.Request[pluginv1.GetMappingCapabilitiesRequest]) (*connect.Response[pluginv1.GetMappingCapabilitiesResponse], error) {
	return connect.NewResponse(&pluginv1.GetMappingCapabilitiesResponse{Capabilities: &pluginv1.MappingCapabilities{}}), nil
}

type stubCatalog struct {
	pluginv1connect.UnimplementedCatalogPluginServiceHandler
}

func (stubCatalog) ListCatalogDefinitions(context.Context, *connect.Request[pluginv1.ListCatalogDefinitionsRequest]) (*connect.Response[pluginv1.ListCatalogDefinitionsResponse], error) {
	return connect.NewResponse(&pluginv1.ListCatalogDefinitionsResponse{}), nil
}

type stubRecommendation struct {
	pluginv1connect.UnimplementedRecommendationPluginServiceHandler
}

func (stubRecommendation) GetRecommendationCapabilities(context.Context, *connect.Request[pluginv1.GetRecommendationCapabilitiesRequest]) (*connect.Response[pluginv1.GetRecommendationCapabilitiesResponse], error) {
	return connect.NewResponse(&pluginv1.GetRecommendationCapabilitiesResponse{Capabilities: &pluginv1.RecommendationCapabilities{}}), nil
}

type stubIndexer struct {
	pluginv1connect.UnimplementedIndexerPluginServiceHandler
}

func (stubIndexer) GetIndexerCapabilities(context.Context, *connect.Request[pluginv1.GetIndexerCapabilitiesRequest]) (*connect.Response[pluginv1.GetIndexerCapabilitiesResponse], error) {
	return connect.NewResponse(&pluginv1.GetIndexerCapabilitiesResponse{Capabilities: &pluginv1.IndexerCapabilities{}}), nil
}

type stubReleaseIntel struct {
	pluginv1connect.UnimplementedReleaseIntelligencePluginServiceHandler
}

func (stubReleaseIntel) GetReleaseIntelligenceCapabilities(context.Context, *connect.Request[pluginv1.GetReleaseIntelligenceCapabilitiesRequest]) (*connect.Response[pluginv1.GetReleaseIntelligenceCapabilitiesResponse], error) {
	return connect.NewResponse(&pluginv1.GetReleaseIntelligenceCapabilitiesResponse{Capabilities: &pluginv1.ReleaseIntelligenceCapabilities{}}), nil
}

type stubSource struct {
	pluginv1connect.UnimplementedSourcePluginServiceHandler
}

func (stubSource) GetSourceCapabilities(context.Context, *connect.Request[pluginv1.GetSourceCapabilitiesRequest]) (*connect.Response[pluginv1.GetSourceCapabilitiesResponse], error) {
	return connect.NewResponse(&pluginv1.GetSourceCapabilitiesResponse{Capabilities: &pluginv1.SourceCapabilities{}}), nil
}

type stubStorage struct {
	pluginv1connect.UnimplementedStoragePluginServiceHandler
}

func (stubStorage) GetStorageCapabilities(context.Context, *connect.Request[pluginv1.GetStorageCapabilitiesRequest]) (*connect.Response[pluginv1.GetStorageCapabilitiesResponse], error) {
	return connect.NewResponse(&pluginv1.GetStorageCapabilitiesResponse{Capabilities: &pluginv1.StorageCapabilities{}}), nil
}

type stubSubtitles struct {
	pluginv1connect.UnimplementedSubtitlesPluginServiceHandler
	nilCaps bool
}

func (s stubSubtitles) GetSubtitleCapabilities(context.Context, *connect.Request[pluginv1.GetSubtitleCapabilitiesRequest]) (*connect.Response[pluginv1.GetSubtitleCapabilitiesResponse], error) {
	if s.nilCaps {
		return connect.NewResponse(&pluginv1.GetSubtitleCapabilitiesResponse{}), nil
	}
	return connect.NewResponse(&pluginv1.GetSubtitleCapabilitiesResponse{Capabilities: &pluginv1.SubtitleCapabilities{}}), nil
}

type stubPlaybackEnrichment struct {
	pluginv1connect.UnimplementedPlaybackEnrichmentPluginServiceHandler
	nilCaps bool
}

func (s stubPlaybackEnrichment) GetEnrichmentCapabilities(context.Context, *connect.Request[pluginv1.GetEnrichmentCapabilitiesRequest]) (*connect.Response[pluginv1.GetEnrichmentCapabilitiesResponse], error) {
	if s.nilCaps {
		return connect.NewResponse(&pluginv1.GetEnrichmentCapabilitiesResponse{}), nil
	}
	return connect.NewResponse(&pluginv1.GetEnrichmentCapabilitiesResponse{Capabilities: &pluginv1.EnrichmentCapabilities{}}), nil
}

type stubPlaybackTransform struct {
	pluginv1connect.UnimplementedPlaybackTransformPluginServiceHandler
}

func (stubPlaybackTransform) GetTransformCapabilities(context.Context, *connect.Request[pluginv1.GetTransformCapabilitiesRequest]) (*connect.Response[pluginv1.GetTransformCapabilitiesResponse], error) {
	return connect.NewResponse(&pluginv1.GetTransformCapabilitiesResponse{Capabilities: &pluginv1.TransformCapabilities{}}), nil
}

type stubNotifications struct {
	pluginv1connect.UnimplementedNotificationsPluginServiceHandler
}

func (stubNotifications) GetNotificationCapabilities(context.Context, *connect.Request[pluginv1.GetNotificationCapabilitiesRequest]) (*connect.Response[pluginv1.GetNotificationCapabilitiesResponse], error) {
	return connect.NewResponse(&pluginv1.GetNotificationCapabilitiesResponse{Capabilities: &pluginv1.NotificationCapabilities{}}), nil
}

type stubPresence struct {
	pluginv1connect.UnimplementedPresencePluginServiceHandler
}

func (stubPresence) GetPresenceCapabilities(context.Context, *connect.Request[pluginv1.GetPresenceCapabilitiesRequest]) (*connect.Response[pluginv1.GetPresenceCapabilitiesResponse], error) {
	return connect.NewResponse(&pluginv1.GetPresenceCapabilitiesResponse{Capabilities: &pluginv1.PresenceCapabilities{}}), nil
}

type stubImportExport struct {
	pluginv1connect.UnimplementedImportExportPluginServiceHandler
}

func (stubImportExport) GetImportExportCapabilities(context.Context, *connect.Request[pluginv1.GetImportExportCapabilitiesRequest]) (*connect.Response[pluginv1.GetImportExportCapabilitiesResponse], error) {
	return connect.NewResponse(&pluginv1.GetImportExportCapabilitiesResponse{Capabilities: &pluginv1.ImportExportCapabilities{}}), nil
}

func registerAllCategoryStubs(srv *plugin.Server) {
	srv.Handle(pluginv1connect.NewIdentityPluginServiceHandler(stubIdentity{}))
	srv.Handle(pluginv1connect.NewLibraryPluginServiceHandler(stubLibrary{}))
	srv.Handle(pluginv1connect.NewMetadataPluginServiceHandler(stubMetadata{}))
	srv.Handle(pluginv1connect.NewMappingPluginServiceHandler(stubMapping{}))
	srv.Handle(pluginv1connect.NewCatalogPluginServiceHandler(stubCatalog{}))
	srv.Handle(pluginv1connect.NewRecommendationPluginServiceHandler(stubRecommendation{}))
	srv.Handle(pluginv1connect.NewIndexerPluginServiceHandler(stubIndexer{}))
	srv.Handle(pluginv1connect.NewReleaseIntelligencePluginServiceHandler(stubReleaseIntel{}))
	srv.Handle(pluginv1connect.NewSourcePluginServiceHandler(stubSource{}))
	srv.Handle(pluginv1connect.NewStoragePluginServiceHandler(stubStorage{}))
	srv.Handle(pluginv1connect.NewSubtitlesPluginServiceHandler(stubSubtitles{}))
	srv.Handle(pluginv1connect.NewPlaybackEnrichmentPluginServiceHandler(stubPlaybackEnrichment{}))
	srv.Handle(pluginv1connect.NewPlaybackTransformPluginServiceHandler(stubPlaybackTransform{}))
	srv.Handle(pluginv1connect.NewNotificationsPluginServiceHandler(stubNotifications{}))
	srv.Handle(pluginv1connect.NewPresencePluginServiceHandler(stubPresence{}))
	srv.Handle(pluginv1connect.NewImportExportPluginServiceHandler(stubImportExport{}))
}
