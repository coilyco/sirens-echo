package community

import (
	"path/filepath"
	"strings"
	"testing"
)

// The bundles under agent/bundles are committed, so this holds the tree itself to
// the loader and the prompt validators with no agent-compose on the machine.
func TestCommittedBundlesLoadAndValidate(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..")
	definition, err := LoadDefinition(filepath.Join(root, "agents", "echo", "definition.yaml"))
	if err != nil {
		t.Fatalf("load definition: %v", err)
	}
	roots := make([]string, 0, len(definition.LocalSkillRoots))
	for _, local := range definition.LocalSkillRoots {
		roots = append(roots, filepath.Join(root, local))
	}
	localPolicy, err := LoadSkillpack(roots)
	if err != nil {
		t.Fatalf("load local skills: %v", err)
	}
	loaded, err := LoadRoleBundles(filepath.Join(root, "agent", "bundles"), definition, PlaceholderPrincipal, localPolicy)
	if err != nil {
		t.Fatalf("load committed bundles: %v", err)
	}
	got := make([]string, 0, len(loaded))
	for _, bundle := range loaded {
		got = append(got, bundle.Role)
		// The core roster is private and this repository is public. A re-bake
		// that brings its bodies back must fail here, not ship.
		for _, skill := range bundle.Skills {
			if strings.HasPrefix(skill, "roster:core/") {
				t.Errorf("role %s commits core roster skill %s", bundle.Role, skill)
			}
			// A bundle answers strangers, so a private skill must not be in the tree.
			if reason, denied := deniedReason(filepath.Base(skill)); denied {
				t.Errorf("role %s commits denied skill %s: %s", bundle.Role, skill, reason)
			}
		}
	}
	// prod-manager is the role the deployment names, so losing it fails startup.
	if want := "librarian,prod-manager"; strings.Join(got, ",") != want {
		t.Fatalf("committed roles = %v, want %s", got, want)
	}
}
