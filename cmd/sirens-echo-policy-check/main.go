package main

import (
	"fmt"
	"log"
	"os"

	"github.com/coilyco/sirens-echo/internal/community"
)

// This binary runs during the image build. It may only read paths the
// Dockerfile copies into the build stage.
func main() {
	for _, path := range []string{
		"agents/echo/definition.yaml",
	} {
		verify(path)
	}
	verifyContentTaxonomy("agent/content-classes.yaml")
	verifyPhraseRegistry("agent/phrases.yaml")
	verifyAccessPolicy("docs/access-policy.reference.yaml")
	// A deployment can point the gate at its own file, so an operator can check
	// a candidate ConfigMap before the rollout that would otherwise fail closed.
	if path := os.Getenv("SIRENS_ECHO_ACCESS_POLICY"); path != "" {
		verifyAccessPolicy(path)
	}
}

// A phrase that does not survive rendering says one thing in git and another
// in the channel. See docs/sirens-echo-phrases.md.
func verifyPhraseRegistry(path string) {
	registry, err := community.LoadPhraseRegistry(path)
	if err != nil {
		log.Fatalf("phrase registry %s: %v", path, err)
	}
	fmt.Printf("verified phrase registry %s with %d phrases\n", path, len(registry.Phrases))
}

// A taxonomy that is not closed forces a wrong classification rather than
// producing a bad one, which is harder to notice at a member.
func verifyContentTaxonomy(path string) {
	taxonomy, err := community.LoadContentTaxonomy(path)
	if err != nil {
		log.Fatalf("content taxonomy %s: %v", path, err)
	}
	denied := 0
	for _, class := range taxonomy.Classes {
		if class.Deny {
			denied++
		}
	}
	fmt.Printf(
		"verified content taxonomy %s with %d classes, %d denied\n",
		path,
		len(taxonomy.Classes),
		denied,
	)
}

func verifyAccessPolicy(path string) {
	policy, err := community.LoadAccessPolicy(path)
	if err != nil {
		log.Fatalf("access policy %s: %v", path, err)
	}
	fmt.Printf(
		"verified access policy %s with %d guilds and %d direct-message accounts\n",
		path,
		len(policy.Guilds),
		len(policy.DirectMessages.Allow),
	)
}

func verify(path string) {
	definition, err := community.LoadDefinition(path)
	if err != nil {
		log.Fatalf("definition %s: %v", path, err)
	}
	localPolicy, err := community.LoadSkillpack(definition.LocalSkillRoots)
	if err != nil {
		log.Fatalf("local policy %s: %v", path, err)
	}
	principal := community.PlaceholderPrincipal
	composed := ""
	if definition.Composed {
		composed = community.PlaceholderComposed
	}
	prompt := community.BuildSystemPrompt(definition, principal, composed, localPolicy)
	if err := community.ValidateSystemPrompt(definition, principal, prompt); err != nil {
		log.Fatalf("response policy %s: %v", path, err)
	}
	other := community.BuildTransportPrompt("http", definition, principal, composed, localPolicy)
	if err := community.ValidateTransportPrompt("http", definition, principal, other); err != nil {
		log.Fatalf("http response policy %s: %v", path, err)
	}
	fmt.Printf(
		"verified %s response policy with %d bytes and %d local roots\n",
		definition.ResponseStyle,
		len(prompt),
		len(definition.LocalSkillRoots),
	)
}
