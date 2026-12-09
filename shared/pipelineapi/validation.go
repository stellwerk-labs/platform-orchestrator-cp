package pipelineapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

var recipeIdentifier = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)

// TrustedTools is an operator-owned catalogue. Recipes select handlers, never executables.
func TrustedTools() []PipelineTool {
	return slices.DeleteFunc(recipeTools(), func(tool PipelineTool) bool {
		return retiredTool(PipelineRecipeStepToolId(tool.Id))
	})
}

// ToolRequirements also resolves historical published recipes.
func ToolRequirements(id PipelineRecipeStepToolId) []string {
	for _, tool := range recipeTools() {
		if string(id) == tool.Id {
			return tool.RequiredCapabilities
		}
	}
	return nil
}

func recipeTools() []PipelineTool {
	const localExecutionCapability = "local.exec"
	return []PipelineTool{
		{Id: "validate-manifest", Name: "Validate manifest", Phase: string(PrePlan), Description: "Validate the captured deployment manifest against its schema before planning.", RequiredCapabilities: []string{"manifest.validate.v1"}},
		{Id: "manual-approval", Name: "Manual approval", Phase: string(PlanCheck), Description: "Wait for an authorized person to approve the exact plan.", RequiredCapabilities: []string{}},
		{Id: "cost-increase", Name: "Cost increase", Phase: string(PlanCheck), Description: "Continue automatically only with a complete non-increasing cost estimate.", RequiredCapabilities: []string{}},
		{Id: "curl", Name: "Curl", Phase: string(PrePlan), Description: "Call an HTTP endpoint before deployment using the captured deployment context.", RequiredCapabilities: []string{"pipeline.curl.v1"}},
		{Id: "curl", Name: "Curl", Phase: string(PostApply), Description: "Call an HTTP endpoint after Apply using the deployment context and outputs.", RequiredCapabilities: []string{"pipeline.curl.v1"}},
		{Id: "resource-policy", Name: "Resource policy", Phase: string(PlanCheck), Description: "Require a successful exact-plan resource-policy check.", RequiredCapabilities: []string{localExecutionCapability, "artifacts.read"}},
		{Id: "bootstrap-database", Name: "Bootstrap database", Phase: string(PostApply), Description: "Run the operator-approved local database bootstrap task with its durable receipt.", RequiredCapabilities: []string{localExecutionCapability, "database.local"}},
		{Id: "bootstrap-lost-ack", Name: "Database bootstrap (recovery demo)", Phase: string(PostApply), Description: "Demo task deliberately loses its acknowledgement; retry resumes only this task.", RequiredCapabilities: []string{localExecutionCapability, "database.local"}},
		// Built into native agents, not an installed executable. It holds only a
		// direct Apply: a reviewed recipe's exact Plan is approved by a human anyway.
		{Id: string(StateGuard), Name: "State guard", Phase: string(PrePlan), Description: "Hold a direct Apply for a human approval when the state is empty although the platform recorded resources. Built into native agents.", RequiredCapabilities: []string{"state.guard.v1"}},
	}
}

func ValidateDraft(slug, name string, recipe PipelineRecipe) error {
	if !recipeIdentifier.MatchString(slug) {
		return fmt.Errorf("pipeline slug must contain 1-64 lowercase letters, digits or hyphens")
	}
	if strings.TrimSpace(name) == "" || utf8.RuneCountInString(name) > 120 {
		return fmt.Errorf("pipeline name must contain 1-120 characters")
	}
	for _, step := range recipe.Steps {
		if retiredTool(step.ToolId) {
			return fmt.Errorf("tool %q is no longer available for new pipeline definitions", step.ToolId)
		}
	}
	return ValidateRecipe(recipe)
}

func ValidateRecipe(recipe PipelineRecipe) error {
	if !recipe.Strategy.Valid() || recipe.Steps == nil || len(recipe.Steps) > 16 {
		return fmt.Errorf("pipeline requires a known strategy and at most 16 steps")
	}
	if recipe.Approval != nil && (!recipe.Approval.Mode.Valid() || recipe.Strategy != Reviewed) {
		return fmt.Errorf("approval requires a reviewed pipeline and known mode")
	}
	if recipe.Cost != nil && recipe.Cost.Enabled && recipe.Strategy != Reviewed {
		return fmt.Errorf("cost estimation requires a reviewed pipeline")
	}
	if recipe.Approval != nil && recipe.Approval.Mode == CostNonIncreasing && (recipe.Cost == nil || !recipe.Cost.Enabled) {
		return fmt.Errorf("conditional approval requires enabled cost estimation")
	}
	tools := map[[2]string]bool{}
	for _, tool := range recipeTools() {
		tools[[2]string{tool.Id, tool.Phase}] = true
	}
	seen := map[string]bool{}
	previous, guards, approvals := 0, 0, 0
	phases := map[PipelineRecipeStepPhase]int{PrePlan: 1, PlanCheck: 2, PostApply: 3}
	for _, step := range recipe.Steps {
		if step.ToolId == ManualApproval || step.ToolId == CostIncrease {
			approvals++
			if approvals > 1 {
				return fmt.Errorf("a pipeline may select only one approval tool")
			}
			if step.ToolId == CostIncrease && (recipe.Cost == nil || !recipe.Cost.Enabled) {
				return fmt.Errorf("cost increase approval requires enabled cost estimation")
			}
		}
		if step.ToolId == StateGuard {
			if guards++; guards > 1 || recipe.Strategy != Apply {
				return fmt.Errorf("the state guard holds only a direct Apply and may appear once")
			}
		}
		if !tools[[2]string{string(step.ToolId), string(step.Phase)}] || !recipeIdentifier.MatchString(step.Id) || seen[step.Id] || step.Parameters == nil {
			return fmt.Errorf("steps require unique bounded IDs and approved tools in their declared phases")
		}
		if step.ToolId == Curl {
			if err := validateCurlParameters(step.Parameters); err != nil {
				return err
			}
		} else if len(step.Parameters) != 0 {
			return fmt.Errorf("this tool requires empty parameters")
		}
		if recipe.Strategy == Apply && step.Phase == PlanCheck {
			return fmt.Errorf("plan checks require reviewed strategy; direct Apply supports preparation and post-Apply tasks")
		}
		if phases[step.Phase] < previous {
			return fmt.Errorf("steps must follow preparation, checks, post-Apply order")
		}
		previous = phases[step.Phase]
		seen[step.Id] = true
	}
	return nil
}

// RecipeDigest is stable across JSON object key order and includes the frozen display name.
func RecipeDigest(name string, recipe PipelineRecipe) (string, error) {
	if err := ValidateRecipe(recipe); err != nil {
		return "", err
	}
	raw, err := json.Marshal(struct {
		Name       string         `json:"name"`
		Definition PipelineRecipe `json:"definition"`
	}{name, recipe})
	if err != nil {
		return "", err
	}
	hash := sha256.Sum256(raw)
	return hex.EncodeToString(hash[:]), nil
}

func retiredTool(id PipelineRecipeStepToolId) bool {
	return id == ResourcePolicy || id == BootstrapDatabase || id == BootstrapLostAck
}
