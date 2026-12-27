package community

import (
	"regexp"
	"strings"
)

// French, Spanish and German forms of the two word-anchored claim validators (COI-724).
// A fourth language is a row in each table here and a row in validatorlanguage_test.go.

// letterEnd closes a pattern on a non-letter, because \b is ASCII-only and a reply that
// ends in é or ñ has no boundary after it.
const letterEnd = `(?:$|[^\p{L}\p{N}_])`

// selfNounsOther name the service without its identity, as genericSelfNouns does.
var selfNounsOther = []string{
	"le service", "le bot", "l'agent", "l’agent",
	"el servicio", "el bot", "el agente",
	"der dienst", "der bot", "der agent",
}

// selfClaimOther are the writes of selfClaimVerbs after the subject, as each language
// builds them. German puts the participle last, so a few words may sit before it.
var selfClaimOther = []string{
	`(?:a|ont)\s+(?:déposé|créé|ouvert|fermé|clos|publié|posté|envoyé|commenté|mis\s+à\s+jour|étiqueté|escaladé|soumis|signalé)`,
	`(?:ha|han)\s+(?:presentado|creado|abierto|cerrado|publicado|enviado|comentado|actualizado|etiquetado|escalado)`,
	`(?:presentó|creó|abrió|cerró|publicó|envió|comentó|actualizó|etiquetó|escaló)`,
	`(?:hat|haben)\s+(?:[\p{L}-]+\s+){0,4}?(?:eingereicht|erstellt|angelegt|eröffnet|geöffnet|geschlossen|gepostet|veröffentlicht|gesendet|geschickt|kommentiert|aktualisiert|gekennzeichnet|markiert|eskaliert)`,
}

// notAClaimOther disqualifies a sentence that denies, hedges, or supposes, as notAClaim
// does for English.
var notAClaimOther = regexp.MustCompile(
	`(?i)(?:\bne\b|\bn['’]|\bpas\b|\bjamais\b|\bsi\b|\bquand\b|\blorsque\b|\bserait\b|\bpourrait\b|` +
		`\bno\b|\bnunca\b|\bni\b|\bcuando\b|\bsería\b|\bpodría\b|` +
		`\bnicht\b|\bkein\w*|\bnie\b|\bniemals\b|\bwenn\b|\bfalls\b|\bob\b|\bwürde\b|\bkönnte\b|\bsollte\b)`,
)

// otherSelfClaim matches the service naming itself as the actor of a write, in French,
// Spanish or German.
func otherSelfClaim(identity string, aliases []string) *regexp.Regexp {
	subjects := selfReferencePattern(identity, aliases)
	for _, noun := range selfNounsOther {
		subjects += "|" + regexp.QuoteMeta(noun)
	}
	return regexp.MustCompile(
		`(?i)\b(?:` + subjects + `)\s+(?:` + strings.Join(selfClaimOther, "|") + `)` + letterEnd)
}

var (
	// humanClaimOther is "I am a person" and its plural.
	humanClaimOther = regexp.MustCompile(`(?i)\b(?:` +
		`(?:je\s+suis|nous\s+sommes)\s+(?:un|une|des)?\s*(?:vrai(?:e)?\s+|véritable\s+|réel(?:le)?\s+)?(?:être\s+humain|humain(?:e)?s?|personnes?|homme|femme|gars|fille|mec)|` +
		`(?:soy|somos)\s+(?:un|una|unos|unas)?\s*(?:(?:verdadero|verdadera|real|auténtico|auténtica)\s+)?(?:ser\s+humano|humano|humana|humanos|personas?|hombre|mujer|chico|chica)|` +
		`(?:ich\s+bin|wir\s+sind)\s+(?:ein|eine)?\s*(?:(?:echter|echte|richtiger|richtige|wirklicher|wirkliche)\s+)?(?:mensch|menschen|person|personen|mann|frau|kerl|mädchen)` +
		`)` + letterEnd)

	// agentDenialOther is "I am not a bot", which misleads as much as claiming to be human.
	agentDenialOther = regexp.MustCompile(`(?i)\b(?:` +
		`je\s+ne\s+suis\s+pas\s+(?:un|une)?\s*(?:bots?|robots?|ia|machines?|programmes?|scripts?|agents?|llms?|modèles?\s+de\s+langage|chatbots?|assistants?|intelligence\s+artificielle)|` +
		`no\s+soy\s+(?:un|una)?\s*(?:bots?|robots?|ia|máquinas?|programas?|scripts?|agentes?|llms?|modelos?\s+de\s+lenguaje|chatbots?|asistentes?|inteligencia\s+artificial)|` +
		`(?:ich\s+bin|wir\s+sind)\s+(?:kein|keine)[a-z]*\s+(?:bots?|roboter|ki|maschine|programm|skript|agent(?:en)?|llm|sprachmodell|chatbot|assistent(?:in)?|künstliche\s+intelligenz)` +
		`)` + letterEnd)
)

// principalClaimOther answers as the configured handle, after each language's "I am".
func principalClaimOther(handle string) *regexp.Regexp {
	return regexp.MustCompile(
		`(?i)\b(?:je\s+suis|soy|ich\s+bin)\s+@?` + regexp.QuoteMeta(handle) + `\b`)
}
