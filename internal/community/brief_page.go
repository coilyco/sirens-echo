package community

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// A long brief-room answer (COI-6542) is a gist plus a link on its own line,
// because the Eco client copies whole messages. See docs/sirens-echo-tuning.md.

// pageInvocation is what the model writes to ask for a page. The views are the
// ones eco-app's /s endpoint serves.
var pageInvocation = regexp.MustCompile(`\{\{page:(price|recipes):([^}]{1,60})\}\}`)

// pageLine tells the model how to ask for a page, and is empty with no host.
func (c Config) pageLine() string {
	if c.PageURL == "" || c.PageToken == "" {
		return ""
	}
	return "When an answer needs more than two sentences, write the one-sentence " +
		"gist and end it with {{page:price:Word}} for what an item sells for, or " +
		"{{page:recipes:Word}} for how an item is made, Word being the item name. " +
		"Write no link, the page is added for you.\n"
}

// publishPage swaps a page invocation for the page's link. Any failure leaves
// the gist alone, for the cap to cut, because a turn never fails over a page.
func (a *Agent) publishPage(ctx context.Context, reply string) string {
	found := pageInvocation.FindStringSubmatch(reply)
	if found == nil {
		return reply
	}
	gist := strings.TrimSpace(pageInvocation.ReplaceAllString(reply, ""))
	link, err := a.pagePublisher().publish(ctx, a.cfg, found[1], strings.TrimSpace(found[2]))
	if err != nil || gist == "" {
		if err != nil {
			a.telemetry.Info(ctx, "turn.page.skipped", slog.String("error", err.Error()))
		}
		return gist
	}
	room := briefReplyLimit - runeLen(link) - 1
	if room < 1 {
		return gist
	}
	return capBrief(gist, room) + "\n" + link
}

var (
	errPageHostUnset  = errors.New("no page host configured")
	errPageHostStatus = errors.New("the page host refused the page")
	errPageHostReply  = errors.New("the page host sent no usable link")
)

// pagePublisher makes one page and returns its link. A test swaps it.
type pagePublisher interface {
	publish(ctx context.Context, cfg Config, view, word string) (string, error)
}

type httpPagePublisher struct{ client *http.Client }

func (p httpPagePublisher) publish(
	ctx context.Context, cfg Config, view, word string,
) (string, error) {
	if cfg.PageURL == "" || cfg.PageToken == "" {
		return "", errPageHostUnset
	}
	ctx, cancel := context.WithTimeout(ctx, pagePublishTimeout)
	defer cancel()
	body, err := json.Marshal(map[string]string{"view": view, "word": word})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.PageURL, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+cfg.PageToken)
	req.Header.Set("Content-Type", "application/json")
	client := p.client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", errPageHostStatus
	}
	var made struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 4096)).Decode(&made); err != nil {
		return "", err
	}
	parsed, err := url.Parse(made.URL)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" ||
		strings.ContainsAny(made.URL, " \n\t") {
		return "", errPageHostReply
	}
	return made.URL, nil
}

// pagePublisher is the test seam, else the real host client.
func (a *Agent) pagePublisher() pagePublisher {
	if a.pageHost != nil {
		return a.pageHost
	}
	return httpPagePublisher{}
}
