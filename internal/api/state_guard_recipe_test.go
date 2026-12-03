package api

import (
	"testing"

	p "github.com/stellwerk-labs/platform-orchestrator-cp/shared/v3/pipelineapi"
	"github.com/stretchr/testify/require"
)

// A job Runner that lists the state guard capability still cannot run the
// step, so plugin choices never offer such a recipe to it.
func TestRecipeWithTheStateGuardNeedsANativeAgent(t *testing.T) {
	recipe := p.PipelineRecipe{Strategy: p.Apply, Steps: []p.PipelineRecipeStep{{Id: "guard", ToolId: stateGuardTool, Phase: p.PrePlan, Parameters: map[string]any{}}}}
	available := map[string]bool{"stellwerk.pipeline/v1": true, "stellwerk.pipeline/v2": true, "pipeline.recipe.v1": true, "state.guard.v1": true}
	job := recipeCompatibility(recipe, available, "stellwerk.pipeline/v1")
	require.False(t, job.Compatible)
	require.Equal(t, "The state guard needs a native agent", *job.Reason)
	require.True(t, recipeCompatibility(recipe, available, string(NativeTargetPipelineV2)).Compatible)
}
