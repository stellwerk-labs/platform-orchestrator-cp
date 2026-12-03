package pipelineapi

import (
	"slices"
	"testing"
)

func TestTrustedRecipeRejectsExecutableAndPhaseEscapes(t *testing.T) {
	for _, step := range []PipelineRecipeStep{
		{Id: "exec", ToolId: "exec", Phase: PrePlan, Parameters: map[string]any{}},
		{Id: "policy", ToolId: ResourcePolicy, Phase: PostApply, Parameters: map[string]any{}},
		{Id: "policy", ToolId: ResourcePolicy, Phase: PlanCheck, Parameters: map[string]any{"url": "https://untrusted.invalid"}},
	} {
		recipe := PipelineRecipe{Strategy: Reviewed, Steps: []PipelineRecipeStep{step}}
		if err := ValidateRecipe(recipe); err == nil {
			t.Fatal("unsafe recipe accepted", step)
		}
	}
}
func TestConditionalCostApprovalRequiresReviewedComparableEvidence(t *testing.T) {
	recipe := PipelineRecipe{Strategy: Reviewed, Steps: []PipelineRecipeStep{}, Approval: &struct {
		Mode PipelineRecipeApprovalMode `json:"mode"`
	}{CostNonIncreasing}}
	if ValidateRecipe(recipe) == nil {
		t.Fatal("conditional approval without estimator accepted")
	}
	recipe.Cost = &struct {
		Enabled bool `json:"enabled"`
	}{true}
	if err := ValidateRecipe(recipe); err != nil {
		t.Fatal(err)
	}
	recipe.Strategy = Apply
	if ValidateRecipe(recipe) == nil {
		t.Fatal("direct Apply bypassed review")
	}
}

func TestStateGuardHoldsOnlyADirectApplyOnce(t *testing.T) {
	index := slices.IndexFunc(TrustedTools(), func(tool PipelineTool) bool { return tool.Id == string(StateGuard) })
	if index < 0 || TrustedTools()[index].Phase != string(PrePlan) || !slices.Equal(TrustedTools()[index].RequiredCapabilities, []string{"state.guard.v1"}) {
		t.Fatal("the catalogue does not offer the state guard to agents announcing state.guard.v1")
	}
	guard := PipelineRecipeStep{Id: "state-guard", ToolId: StateGuard, Phase: PrePlan, Parameters: map[string]any{}}
	check := PipelineRecipeStep{Id: "policy", ToolId: ResourcePolicy, Phase: PlanCheck, Parameters: map[string]any{}}
	if err := ValidateRecipe(PipelineRecipe{Strategy: Apply, Steps: []PipelineRecipeStep{guard}}); err != nil {
		t.Fatal("direct Apply refused the state guard:", err)
	}
	second := guard
	second.Id = "second-guard"
	for name, recipe := range map[string]PipelineRecipe{
		"reviewed":    {Strategy: Reviewed, Steps: []PipelineRecipeStep{guard, check}},
		"twice":       {Strategy: Apply, Steps: []PipelineRecipeStep{guard, second}},
		"other phase": {Strategy: Apply, Steps: []PipelineRecipeStep{{Id: "state-guard", ToolId: StateGuard, Phase: PostApply, Parameters: map[string]any{}}}},
	} {
		if ValidateRecipe(recipe) == nil {
			t.Fatal("state guard accepted:", name)
		}
	}
}
