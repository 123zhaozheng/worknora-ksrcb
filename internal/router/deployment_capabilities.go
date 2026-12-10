package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
)

func deploymentCapabilitiesFromRouter(params RouterParams) handler.DeploymentCapabilitiesData {
	return handler.BuildDeploymentCapabilities(handler.Edition, handler.DeploymentFeatureAvailability{
		Organizations: false,
		Agents:        false,
		IM:            false,
		// Match RegisterEmbedChannelRoutes: management routes depend on handler only.
		Embed: false,
		// Match RegisterMCPEndpointRoutes / RegisterMCPServerRoutes.
		MCPServer: params.MCPEndpointHandler != nil && params.MCPServer != nil && params.MCPEndpointService != nil,
		API:       params.TenantHandler != nil && params.TenantAPIKeyService != nil,
		MCP:       false,

		WebSearch: false,

		VectorStore:           params.VectorStoreHandler != nil,
		Storage:               params.StorageBackendHandler != nil,
		Sandbox:               false,
		SandboxDocker:         false,
		SandboxHost:           false,
		SandboxRemote:         false,
		SandboxUserAllocation: false,
	})
}
