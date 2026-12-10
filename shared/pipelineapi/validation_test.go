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

func TestApprovalToolsAndHistoricalRecipes(t *testing.T) {
	manual := PipelineRecipeStep{Id: "review", ToolId: ManualApproval, Phase: PlanCheck, Parameters: map[string]any{}}
	cost := PipelineRecipeStep{Id: "cost", ToolId: CostIncrease, Phase: PlanCheck, Parameters: map[string]any{}}
	old := PipelineRecipeStep{Id: "policy", ToolId: ResourcePolicy, Phase: PlanCheck, Parameters: map[string]any{}}
	recipe := PipelineRecipe{Strategy: Reviewed, Steps: []PipelineRecipeStep{manual}}
	if err := ValidateDraft("example", "Example", recipe); err != nil {
		t.Fatal(err)
	}
	recipe.Steps = []PipelineRecipeStep{cost}
	if err := ValidateDraft("example", "Example", recipe); err == nil {
		t.Fatal("cost approval accepted with estimation disabled")
	}
	recipe.Cost = &struct {
		Enabled bool `json:"enabled"`
	}{true}
	if err := ValidateDraft("example", "Example", recipe); err != nil {
		t.Fatal(err)
	}
	recipe.Steps = []PipelineRecipeStep{manual, cost}
	if err := ValidateDraft("example", "Example", recipe); err == nil {
		t.Fatal("duplicate approval tools accepted")
	}
	recipe.Steps = []PipelineRecipeStep{old}
	if err := ValidateDraft("example", "Example", recipe); err == nil {
		t.Fatal("retired tool accepted in new authoring")
	}
	if _, err := RecipeDigest("Example", recipe); err != nil {
		t.Fatal("historical recipe digest unavailable:", err)
	}
}

func TestCurlUsesTypedBoundedParametersInBothPhases(t *testing.T) {
	step := PipelineRecipeStep{Id: "notify", ToolId: Curl, Phase: PrePlan, Parameters: map[string]any{
		"url": "https://notify.example/path", "timeout_seconds": 3, "query": map[string]string{"deployment": "/deployment/id"},
	}}
	recipe := PipelineRecipe{Strategy: Apply, Steps: []PipelineRecipeStep{step}}
	for _, phase := range []PipelineRecipeStepPhase{PrePlan, PostApply} {
		recipe.Steps[0].Phase = phase
		if err := ValidateDraft("example", "Example", recipe); err != nil {
			t.Fatal(err)
		}
	}
	for _, parameters := range []map[string]any{
		{"url": "file:///etc/hosts", "timeout_seconds": 1},
		{"url": "https://notify.example", "timeout_seconds": 0},
		{"url": "https://notify.example", "timeout_seconds": 1, "send_context": true},
		{"url": "https://notify.example", "timeout_seconds": 1, "headers": map[string]string{}},
	} {
		recipe.Steps[0].Parameters = parameters
		if ValidateDraft("example", "Example", recipe) == nil {
			t.Fatalf("invalid curl parameters accepted: %+v", parameters)
		}
	}
}
