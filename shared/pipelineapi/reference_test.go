package pipelineapi

import (
	"github.com/google/uuid"
	"testing"
)

func TestPipelineReferenceHasOneImmutableIdentity(t *testing.T) {
	builtin := BuiltinReference()
	if err := ValidateReference(builtin); err != nil {
		t.Fatal(err)
	}
	id := uuid.New()
	builtin.VersionId = &id
	if ValidateReference(builtin) == nil {
		t.Fatal("mixed builtin/published identity accepted")
	}
	builtin.VersionId = nil
	builtin.Digest = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if ValidateReference(builtin) == nil {
		t.Fatal("changed builtin definition accepted")
	}
}

// The builtin pipeline is what a deployment runs when nothing is configured: one Apply and no
// other step. Admission history stores its digest, so a change to the recipe or to the digest
// function would both change the default and orphan that history.
func TestBuiltinPipelineIsOneApplyWithoutSteps(t *testing.T) {
	const digest = "805938112b5c1a5de42e32d7b2413ad3e71d18d1e86d6bc30e6f8b6163f96fa2"
	apply, err := RecipeDigest("Apply", PipelineRecipe{Strategy: Apply, Steps: []PipelineRecipeStep{}})
	if err != nil || apply != digest {
		t.Fatalf("digest of one Apply without steps = %q, %v", apply, err)
	}
	builtin := BuiltinReference()
	if builtin.Digest != digest || builtin.Builtin == nil || *builtin.Builtin != Default || builtin.VersionId != nil {
		t.Fatalf("builtin reference = %+v", builtin)
	}
}
