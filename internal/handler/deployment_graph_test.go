package handler

import (
	"testing"

	"github.com/neo4j/neo4j-go-driver/v6/neo4j"
	"github.com/stretchr/testify/require"
)

type graphDriverStub struct{ neo4j.Driver }

func TestKnowledgeGraphAvailability(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		h := &SystemHandler{}
		if enabled {
			h.neo4jDriver = &graphDriverStub{}
		}
		h.BindDeploymentCapabilities(BuildDeploymentCapabilities("knowledge", DeploymentFeatureAvailability{Storage: true}))
		caps := h.deploymentCapabilities.Capabilities
		require.Contains(t, caps, "knowledge.graph")
		require.Equal(t, DeploymentCapability{Supported: enabled}, caps["knowledge.graph"])
		require.True(t, caps["settings.storage"].Supported)
	}
}
