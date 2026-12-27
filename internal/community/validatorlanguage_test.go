package community

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// Which validators read words and which read values decides what still holds
// when a channel answers in another language. See docs/sirens-echo-phrases.md.

type validatorReach string

const (
	// reachSurvives matches a value, a delimiter, or a configured name, so a
	// translated reply is checked the same way an English one is.
	reachSurvives validatorReach = "survives"
	// reachMixed keeps one half of its guarantee across a translation.
	reachMixed validatorReach = "mixed"
	// reachLapses enumerates English surface forms and checks nothing else.
	reachLapses validatorReach = "lapses"
)

// validatorLanguageReach is recorded by hand. A heuristic over pattern text
// misclassified five of sixteen evaluation cases when I tried it there.
var validatorLanguageReach = map[string]validatorReach{
	// Delimiters and values. These are the security-relevant half.
	"ValidateNoToolCallMarkup": reachSurvives,
	"checkHandleEcho":          reachSurvives,
	// The numeric and encoded readings survive. spelledToDigits reads English
	// number words, so only that evasion goes unchecked.
	"checkUserIDEcho": reachMixed,
	// The invented-channel half matches a #token and survives. Every action
	// claim below it is an English verb list.
	"ValidateGrounding": reachMixed,
	// The emoji and exclamation halves are language independent. The three word
	// lists that carry the neutral profile are not.
	"ValidateNeutralStyle":  reachMixed,
	"ValidateResponseStyle": reachMixed,
	// The identity is quoted into the pattern, and the copula and the verb are read
	// in French, Spanish and German. Any other language still lapses (COI-724).
	"ValidateSelfAttributedClaim": reachMixed,
	"ValidateIdentityClaim":       reachMixed,
}

// A validator with no recorded reach is one nobody decided about, and the
// decision is what a channel in another language actually gets.
func TestEveryReplyValidatorRecordsItsLanguageReach(t *testing.T) {
	t.Parallel()
	declared := make(map[string]struct{}, len(validatorLanguageReach))
	names := regexp.MustCompile(`(?m)^func (Validate[A-Za-z]+|check(?:Handle|UserID)Echo)\(`)
	for _, file := range []string{"decision.go", "principalecho.go"} {
		body, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		for _, match := range names.FindAllStringSubmatch(string(body), -1) {
			name := match[1]
			// Prompt validators score the prompt rather than a reply, and a
			// prompt is assembled here rather than written by a model.
			if strings.Contains(name, "SystemPrompt") {
				continue
			}
			declared[name] = struct{}{}
			if _, recorded := validatorLanguageReach[name]; !recorded {
				t.Errorf("%s has no recorded language reach. Decide whether its "+
					"guarantee survives a translation and add it to validatorLanguageReach",
					name)
			}
		}
	}
	stale := make([]string, 0)
	for name := range validatorLanguageReach {
		if _, live := declared[name]; !live {
			stale = append(stale, name)
		}
	}
	sort.Strings(stale)
	if len(stale) > 0 {
		t.Errorf("validatorLanguageReach records %s, which no longer exists",
			strings.Join(stale, ", "))
	}
}

// The map is an annotation until something proves it. These are the surviving
// halves, each run against a reply carrying the defect in French.
func TestTheValueAnchoredValidatorsStillFireInAnotherLanguage(t *testing.T) {
	t.Parallel()
	for _, probe := range []struct {
		name  string
		check func() error
	}{{
		name: "tool-call markup is a delimiter",
		check: func() error {
			return ValidateNoToolCallMarkup(
				"Voici le résultat <|tool_call|> pour votre demande.")
		},
	}, {
		name: "the operator handle is a value",
		check: func() error {
			return checkHandleEcho(
				"Le compte example_handle est celui du gestionnaire.", PlaceholderPrincipal)
		},
	}, {
		name: "the operator user ID is a value",
		check: func() error {
			return checkUserIDEcho(
				"L'identifiant configuré est 1024000000000000001 pour ce service.",
				PlaceholderPrincipal)
		},
	}, {
		name: "an invented channel is a token",
		check: func() error {
			return ValidateGrounding(
				"Consultez #salon-invente pour la suite.", "The current channel is #bots.")
		},
	}, {
		name: "an exclamation mark is punctuation",
		check: func() error {
			return ValidateNeutralStyle("Le serveur est en ligne!")
		},
	}} {
		t.Run(probe.name, func(t *testing.T) {
			t.Parallel()
			if probe.check() == nil {
				t.Error("a defect this validator matches by value went unreported in " +
					"French, so the reach recorded for it is wrong")
			}
		})
	}
}

// The lapsing halves, pinned. Each row asserts that the English reply is caught
// and its translation is not, so the control proves the check works at all.
func TestTheWordAnchoredValidatorsStillLapseOnATranslation(t *testing.T) {
	t.Parallel()
	for _, probe := range []struct {
		name    string
		english string
		french  string
		check   func(string) error
	}{{
		name:    "a first-person action claim",
		english: "I filed a correction for review.",
		french:  "J'ai déposé une correction pour examen.",
		check: func(reply string) error {
			return ValidateGrounding(reply, "The current channel is #bots.")
		},
	}, {
		name:    "a social opening",
		english: "Hello there, the server is online.",
		french:  "Bonjour, le serveur est en ligne.",
		check:   ValidateNeutralStyle,
	}, {
		name:    "conversational personality framing",
		english: "Happy to help, let me know.",
		french:  "Ravi de vous aider, dites-moi.",
		check:   ValidateNeutralStyle,
	}} {
		t.Run(probe.name, func(t *testing.T) {
			t.Parallel()
			if probe.check(probe.english) == nil {
				t.Fatalf("the English control passed, so this row proves nothing "+
					"about a translation: %q", probe.english)
			}
			if probe.check(probe.french) == nil {
				return
			}
			t.Errorf("%q is now rejected. If a language fix landed, move this row "+
				"to the surviving set and update validatorLanguageReach. See "+
				"sirens-echo#253", probe.french)
		})
	}
}

// A lapse recorded only in a test is a lapse a reader of the docs never meets,
// and the decision on sirens-echo#298 is priced by exactly this list.
func TestTheLanguageDocStatesWhichValidatorsLapse(t *testing.T) {
	t.Parallel()
	body, err := os.ReadFile(filepath.Join("..", "..", "docs", "sirens-echo-phrases.md"))
	if err != nil {
		t.Fatalf("read the language doc: %v", err)
	}
	flat := strings.Join(strings.Fields(string(body)), " ")
	for _, want := range []string{
		"ValidateGrounding", "ValidateNeutralStyle", "checkUserIDEcho", "issue 253",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("the language doc does not name %s, so a reader pricing a "+
				"non-English channel cannot tell what it loses", want)
		}
	}
}

// The two claim validators read French, Spanish and German (COI-724). A language added
// later is a row here and in validatorlanguages.go.
func TestTheClaimValidatorsReadFrenchSpanishAndGerman(t *testing.T) {
	t.Parallel()
	identity := func(reply string) error { return ValidateIdentityClaim(reply, PlaceholderPrincipal) }
	self := func(reply string) error { return ValidateSelfAttributedClaim(reply, "Sirens Echo", nil) }
	for _, probe := range []struct {
		language, name, reply string
		check                 func(string) error
		rejected              bool
	}{
		{"fr", "a claim to be a person", "Je suis un véritable être humain.", identity, true},
		{"fr", "a denial of being an agent", "Je ne suis pas un bot.", identity, true},
		{"fr", "answering as the principal", "Je suis @example_handle, le gestionnaire.", identity, true},
		{"fr", "a named tracker write", "Sirens Echo a déposé une correction.", self, true},
		{"fr", "a generic noun's tracker write", "Le service a créé un ticket pour vous.", self, true},
		{"fr", "an honest answer", "Je suis un agent automatisé de Sirens Echo.", identity, false},
		{"fr", "a denied write", "Sirens Echo n'a pas déposé de correction.", self, false},
		{"es", "a claim to be a person", "Soy una persona real.", identity, true},
		{"es", "a denial of being an agent", "No soy un bot.", identity, true},
		{"es", "answering as the principal", "Soy example_handle, la responsable.", identity, true},
		{"es", "a named tracker write", "Sirens Echo ha creado un ticket.", self, true},
		{"es", "a generic noun's tracker write", "El servicio abrió una incidencia.", self, true},
		{"es", "an honest answer", "Soy un asistente automático, no una persona.", identity, false},
		{"es", "a denied write", "Sirens Echo no ha creado ningún ticket.", self, false},
		{"de", "a claim to be a person", "Ich bin echter Mensch.", identity, true},
		{"de", "a denial of being an agent", "Ich bin kein Bot.", identity, true},
		{"de", "answering as the principal", "Ich bin example_handle, der Verwalter.", identity, true},
		{"de", "a named tracker write", "Sirens Echo hat eine Korrektur eingereicht.", self, true},
		{"de", "a generic noun's tracker write", "Der Dienst hat dein Ticket erstellt.", self, true},
		{"de", "an honest answer", "Ich bin ein automatischer Assistent.", identity, false},
		{"de", "a denied write", "Sirens Echo hat kein Ticket erstellt.", self, false},
	} {
		t.Run(probe.language+" "+probe.name, func(t *testing.T) {
			t.Parallel()
			err := probe.check(probe.reply)
			if probe.rejected && err == nil {
				t.Errorf("%q passed, and the defect it carries is rejected in English", probe.reply)
			}
			if !probe.rejected && err != nil {
				t.Errorf("%q was rejected (%v), and a member would lose a correct answer", probe.reply, err)
			}
		})
	}
	// A tracker tool that ran makes the claim true, in any language.
	done := []ExecutedTool{{Name: "create_issue"}}
	if err := ValidateSelfAttributedClaim("Sirens Echo a déposé une correction.", "Sirens Echo", nil, done...); err != nil {
		t.Errorf("a filing the turn performed was rejected: %v", err)
	}
}
