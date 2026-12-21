package community

import (
	"fmt"
	"strings"

	"github.com/bwmarrin/discordgo"
)

// A law's card picture is drawn by eco-app and fetched by Discord from a URL,
// so Echo stores no card. See docs/sirens-echo-law-board.md.

const lawCardKeyToken = "{key}"

// parseLawCardURL checks the deployment's template. Empty turns the pictures off.
func parseLawCardURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if strings.Count(raw, lawCardKeyToken) != 1 {
		return "", fmt.Errorf("SIRENS_ECHO_LAW_CARD_URL needs exactly one %s", lawCardKeyToken)
	}
	if !isHTTPURL(strings.Replace(raw, lawCardKeyToken, "key", 1)) {
		return "", fmt.Errorf("SIRENS_ECHO_LAW_CARD_URL must be an http or https URL")
	}
	return raw, nil
}

// lawCardImageURL is a catalog law's card. A law a member added has no key.
func lawCardImageURL(template string, entry ContentEntry) string {
	if template == "" || entry.Type != lawType || !customIDPart.MatchString(entry.ExternalKey) {
		return ""
	}
	return strings.Replace(template, lawCardKeyToken, entry.ExternalKey, 1)
}

// lawDescriber is describeLaw with the card as the embed's picture.
func lawDescriber(template string) func(ContentEntry) *discordgo.MessageEmbed {
	return func(entry ContentEntry) *discordgo.MessageEmbed {
		embed := describeLaw(entry)
		if url := lawCardImageURL(template, entry); url != "" {
			embed.Image = &discordgo.MessageEmbedImage{URL: url}
		}
		return embed
	}
}
