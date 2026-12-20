package community

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/bwmarrin/discordgo"
)

// The widget refresh loop. One message per widget, found again by its footer
// marker after a restart. See docs/sirens-echo-seed.md.

// widgetDiscord is the slice of *discordgo.Session a widget needs.
type widgetDiscord interface {
	User(userID string, options ...discordgo.RequestOption) (*discordgo.User, error)
	GuildChannels(guildID string, options ...discordgo.RequestOption) ([]*discordgo.Channel, error)
	ChannelMessage(channelID, messageID string, options ...discordgo.RequestOption) (*discordgo.Message, error)
	ChannelMessages(channelID string, limit int, beforeID, afterID, aroundID string, options ...discordgo.RequestOption) ([]*discordgo.Message, error)
	ChannelMessageSendComplex(channelID string, data *discordgo.MessageSend, options ...discordgo.RequestOption) (*discordgo.Message, error)
	ChannelMessageEditComplex(edit *discordgo.MessageEdit, options ...discordgo.RequestOption) (*discordgo.Message, error)
	ChannelMessageDelete(channelID, messageID string, options ...discordgo.RequestOption) error
	ChannelMessagePin(channelID, messageID string, options ...discordgo.RequestOption) error
}

type widgetOutcome string

const (
	widgetPosted    widgetOutcome = "posted"
	widgetEdited    widgetOutcome = "edited"
	widgetUnmoved   widgetOutcome = "unchanged"
	widgetNoChannel widgetOutcome = "no_channel"
	// widgetFeedBlocked is a widget aimed at a feed channel, which gets no write.
	widgetFeedBlocked widgetOutcome = "feed_blocked"
	widgetFailed      widgetOutcome = "failed"
)

// widgetKeeper owns one widget's message. It is used by one goroutine.
type widgetKeeper struct {
	widget  Widget
	discord widgetDiscord
	tools   ToolProvider
	http    *http.Client
	guilds  []string
	// feed says a channel is write-blocked. Nil blocks nothing.
	feed func(channelID string) bool

	selfID, channelID, messageID string

	// known holds every configured widget name, so a marker outside it is a retired
	// widget's. It is nil, and nothing is swept, when none are configured.
	known map[string]bool
	// scanned marks the deep search done. stale is what it found beside the held message.
	scanned bool
	stale   []*discordgo.Message
	// scan keeps a first scan's progress, so a timeout resumes the next refresh.
	scan widgetScan
	// swept counts messages deleted since runWidget last read it.
	swept int
	// pinned and pinWarned keep a pin to one try per start, and a refusal to one log line.
	pinned, pinWarned bool
}

// refresh brings the message up to date. Source and image are read first, so a
// failed read leaves the last good message standing.
func (k *widgetKeeper) refresh(ctx context.Context) (widgetOutcome, error) {
	payload, version, err := fetchWidget(ctx, k.widget, k.tools, k.http)
	if err != nil {
		return widgetFailed, err
	}
	embed, err := renderWidget(k.widget, payload, version)
	if err != nil {
		return widgetFailed, err
	}
	if err := k.resolveChannel(ctx); err != nil {
		return widgetFailed, err
	}
	if k.channelID == "" {
		return widgetNoChannel, nil
	}
	if k.feed != nil && k.feed(k.channelID) {
		return widgetFeedBlocked, nil
	}
	held, err := k.locate(ctx)
	if err != nil {
		return widgetFailed, k.forgetGone(err)
	}
	// The stamp is when the content last changed, so it is set only on a write.
	embed.Timestamp = time.Now().UTC().Format(time.RFC3339)
	embeds := []*discordgo.MessageEmbed{embed}
	components := widgetComponents(k.widget)
	silent := &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}}
	if held == nil {
		sent, err := k.discord.ChannelMessageSendComplex(k.channelID, &discordgo.MessageSend{
			Embeds: embeds, Components: components, AllowedMentions: silent,
			Flags: discordgo.MessageFlagsSuppressNotifications,
		}, discordgo.WithContext(ctx))
		if err != nil {
			return widgetFailed, k.forgetGone(err)
		}
		k.messageID = sent.ID
		k.pin(ctx, sent)
		k.sweep(ctx)
		return widgetPosted, nil
	}
	if widgetUnchanged(held.Embeds[0], embed) && widgetComponentsUnchanged(held.Components, components) {
		k.pin(ctx, held)
		k.sweep(ctx)
		return widgetUnmoved, nil
	}
	edit := &discordgo.MessageEdit{ID: held.ID, Channel: k.channelID, Embeds: &embeds, AllowedMentions: silent}
	if components != nil {
		edit.Components = &components
	}
	if _, err := k.discord.ChannelMessageEditComplex(edit, discordgo.WithContext(ctx)); err != nil {
		return widgetFailed, k.forgetGone(err)
	}
	k.pin(ctx, held)
	k.sweep(ctx)
	return widgetEdited, nil
}

// pin pins the message once per start, so a person who unpins it is not fought.
// A refusal never fails the refresh. It is retried and logged once.
func (k *widgetKeeper) pin(ctx context.Context, message *discordgo.Message) {
	if !k.widget.Pin || k.pinned {
		return
	}
	if !message.Pinned {
		if err := k.discord.ChannelMessagePin(k.channelID, message.ID, discordgo.WithContext(ctx)); err != nil {
			if !k.pinWarned {
				k.pinWarned = true
				slog.Warn("widget pin refused", slog.String("widget", k.widget.Name), slog.String("error", err.Error()))
			}
			return
		}
	}
	k.pinned = true
}

// fetchWidget reads a widget's payload and image version, so any layer that
// renders one can call it without a widgetKeeper. Either read failing fails it.
func fetchWidget(ctx context.Context, widget Widget, tools ToolProvider, client *http.Client) (any, string, error) {
	payload, err := widgetPayload(ctx, widget, tools, client)
	if err != nil {
		return nil, "", err
	}
	version, err := widgetImageVersion(ctx, widget, client)
	if err != nil {
		return nil, "", err
	}
	return payload, version, nil
}

func widgetPayload(ctx context.Context, widget Widget, tools ToolProvider, client *http.Client) (any, error) {
	source := widget.Source
	switch {
	case source == nil:
		return nil, nil
	case source.URL != "":
		return widgetURLPayload(ctx, source.URL, client)
	case tools == nil:
		return nil, errors.New("widget has a source and no MCP roster is configured")
	}
	name, err := proxyToolName(source.Server, source.Tool)
	if err != nil {
		return nil, err
	}
	session, err := tools.Open(ctx)
	if err != nil {
		return nil, fmt.Errorf("open tools: %w", err)
	}
	defer func() { _ = session.Close() }()
	result, err := session.Call(ctx, name, source.Arguments)
	if err != nil {
		return nil, fmt.Errorf("call %s: %w", source.Tool, err)
	}
	if result.IsError {
		return nil, fmt.Errorf("%s returned an error result", source.Tool)
	}
	if result.Structured == nil {
		return nil, fmt.Errorf("%s returned no structured content to fill from", source.Tool)
	}
	return result.Structured, nil
}

// widgetURLPayload is a plain GET of one JSON document. Numbers stay exact as
// json.Number, which is what an MCP result's structuredContent carries too.
func widgetURLPayload(ctx context.Context, source string, client *http.Client) (any, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/json")
	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("read source: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("read source: status %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, int64(widgetSourceBytes)+1))
	if err != nil {
		return nil, fmt.Errorf("read source: %w", err)
	}
	if len(body) > widgetSourceBytes {
		return nil, fmt.Errorf("source is over %d bytes", widgetSourceBytes)
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var payload any
	if err := decoder.Decode(&payload); err != nil {
		return nil, fmt.Errorf("source is not JSON: %w", err)
	}
	if payload == nil {
		return nil, errors.New("source is JSON null, nothing to fill from")
	}
	return payload, nil
}

// widgetImageVersion hashes the image, since a game server rewrites its map
// file whether or not the picture changed.
func widgetImageVersion(ctx context.Context, widget Widget, client *http.Client) (string, error) {
	if widget.Image == "" {
		return "", nil
	}
	body, err := fetchPreviewImage(ctx, client, widget.Image)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(body)
	return hex.EncodeToString(digest[:8]), nil
}

// widgetScan is a first scan paused by a failed or timed-out read.
type widgetScan struct {
	held   *discordgo.Message
	stale  []*discordgo.Message
	before string
	pages  int
}

// resolveChannel leaves channelID empty when a name matches no text channel.
func (k *widgetKeeper) resolveChannel(ctx context.Context) error {
	if k.channelID != "" {
		return nil
	}
	if discordSnowflake.MatchString(k.widget.Channel) {
		k.channelID = k.widget.Channel
		return nil
	}
	var matches []string
	for _, guild := range k.guilds {
		channels, err := k.discord.GuildChannels(guild, discordgo.WithContext(ctx))
		if err != nil {
			return fmt.Errorf("list channels: %w", err)
		}
		for _, channel := range channels {
			text := channel.Type == discordgo.ChannelTypeGuildText || channel.Type == discordgo.ChannelTypeGuildNews
			if text && channel.Name == k.widget.Channel {
				matches = append(matches, channel.ID)
			}
		}
	}
	if len(matches) > 1 {
		return fmt.Errorf("%d channels are named %q, configure the id", len(matches), k.widget.Channel)
	}
	if len(matches) == 1 {
		k.channelID = matches[0]
	}
	return nil
}

// locate returns this widget's message, or nil when the channel holds none. A
// history that cannot be read is an error, never a reason to post a second one.
func (k *widgetKeeper) locate(ctx context.Context) (*discordgo.Message, error) {
	if k.selfID == "" {
		self, err := k.discord.User("@me", discordgo.WithContext(ctx))
		if err != nil {
			return nil, fmt.Errorf("read own account: %w", err)
		}
		k.selfID = self.ID
	}
	var held *discordgo.Message
	if k.messageID != "" {
		message, err := k.discord.ChannelMessage(k.channelID, k.messageID, discordgo.WithContext(ctx))
		switch {
		case discordCode(err) == discordgo.ErrCodeUnknownMessage:
			k.messageID = ""
		case err != nil:
			return nil, fmt.Errorf("read widget message: %w", err)
		case k.owns(message) && k.scanned:
			return message, nil
		case k.owns(message):
			held = message
		default:
			k.messageID = ""
		}
	}
	pages := widgetHistoryPages
	if !k.scanned {
		pages = max(pages, widgetFirstScanPages)
	}
	stale, before, read := []*discordgo.Message(nil), "", 0
	if !k.scanned {
		held, stale, before, read = cmp.Or(held, k.scan.held), k.scan.stale, k.scan.before, k.scan.pages
	}
	for ; read < pages; read++ {
		readCtx, release := scanBudget(ctx, held != nil && !k.scanned)
		page, err := k.discord.ChannelMessages(k.channelID, threadPrefillPage, before, "", "", discordgo.WithContext(readCtx))
		release()
		if err != nil && !k.scanned && held != nil {
			// The widget has its message, so it refreshes now and the cleanup resumes later.
			k.scan = widgetScan{held: held, stale: stale, before: before, pages: read}
			k.messageID = held.ID
			return held, nil
		}
		if err != nil {
			k.scan = widgetScan{held: held, stale: stale, before: before, pages: read}
			return nil, fmt.Errorf("read channel history: %w", err)
		}
		for _, message := range page {
			switch {
			case k.owns(message) && held == nil:
				held = message
			case k.owns(message) || k.retired(message):
				stale = append(stale, message)
			}
			// Only the first scan reads on past the held message.
			if held != nil && k.scanned {
				k.messageID = held.ID
				return held, nil
			}
		}
		if len(page) < threadPrefillPage {
			break
		}
		before = page[len(page)-1].ID
	}
	k.scanned, k.scan = true, widgetScan{}
	k.stale = stale
	if held != nil {
		k.messageID = held.ID
	}
	return held, nil
}

// scanBudget stops a cleanup read widgetWriteReserve short of the deadline, so
// the write that follows it still has time. A scan with no message held keeps it all.
func scanBudget(ctx context.Context, holding bool) (context.Context, context.CancelFunc) {
	deadline, ok := ctx.Deadline()
	if !holding || !ok {
		return ctx, func() {}
	}
	return context.WithDeadline(ctx, deadline.Add(-widgetWriteReserve))
}

// sweep deletes older copies and retired widgets' messages the first scan found.
// It runs after a write lands, so a failed write never leaves the channel with none.
func (k *widgetKeeper) sweep(ctx context.Context) {
	remaining := k.stale[:0]
	for _, message := range k.stale {
		if message.ID == k.messageID {
			continue
		}
		err := k.discord.ChannelMessageDelete(k.channelID, message.ID, discordgo.WithContext(ctx))
		switch {
		case err == nil:
			k.swept++
		case discordCode(err) == discordgo.ErrCodeUnknownMessage:
		default:
			remaining = append(remaining, message)
		}
	}
	k.stale = remaining
}

// retired reports this bot's message for a widget no longer configured. It is
// false when none are configured, so a config that failed to load deletes nothing.
func (k *widgetKeeper) retired(message *discordgo.Message) bool {
	if len(k.known) == 0 || message == nil || message.Author == nil || message.Author.ID != k.selfID ||
		len(message.Embeds) != 1 || message.Embeds[0].Footer == nil {
		return false
	}
	name, found := strings.CutPrefix(message.Embeds[0].Footer.Text, widgetMarkerPrefix)
	return found && !k.known[name]
}

func (k *widgetKeeper) owns(message *discordgo.Message) bool {
	return message != nil && message.Author != nil && message.Author.ID == k.selfID &&
		len(message.Embeds) == 1 && message.Embeds[0].Footer != nil &&
		message.Embeds[0].Footer.Text == widgetMarker(k.widget.Name)
}

// forgetGone drops an id Discord no longer knows, so the next refresh resolves
// it again.
func (k *widgetKeeper) forgetGone(err error) error {
	switch discordCode(err) {
	case discordgo.ErrCodeUnknownChannel:
		k.channelID, k.messageID = "", ""
	case discordgo.ErrCodeUnknownMessage:
		k.messageID = ""
	}
	return err
}

func discordCode(err error) int {
	var rest *discordgo.RESTError
	if errors.As(err, &rest) && rest.Message != nil {
		return rest.Message.Code
	}
	return 0
}

// keepWidgets refreshes every configured widget and returns a stop.
func (a *Agent) keepWidgets(ctx context.Context) func() {
	if (len(a.cfg.Widgets) == 0 && len(a.cfg.RetireMessages) == 0) || a.session == nil {
		return func() {}
	}
	var guilds []string
	if a.access != nil {
		for _, guild := range a.access.Guilds {
			if discordSnowflake.MatchString(guild.ID) {
				guilds = append(guilds, guild.ID)
			}
		}
	}
	known := make(map[string]bool, len(a.cfg.Widgets))
	for _, widget := range a.cfg.Widgets {
		known[widget.Name] = true
	}
	running, cancel := context.WithCancel(ctx)
	var group sync.WaitGroup
	for _, retired := range a.cfg.RetireMessages {
		group.Add(1)
		go func() {
			defer group.Done()
			defer RecoverCrash()
			a.retireMessage(running, a.session, retired)
		}()
	}
	for _, widget := range a.cfg.Widgets {
		keeper := &widgetKeeper{
			widget: widget, discord: a.session, guilds: guilds, known: known,
			feed: a.access.WriteBlocked,
			http: &http.Client{Timeout: widgetTimeout},
		}
		if a.tools != nil {
			keeper.tools = a.tools
		}
		group.Add(1)
		go func() {
			defer group.Done()
			defer RecoverCrash()
			a.runWidget(running, keeper)
		}()
	}
	return func() {
		cancel()
		group.Wait()
	}
}

// retiredDiscord is the session half a one-time removal needs.
type retiredDiscord interface {
	User(userID string, options ...discordgo.RequestOption) (*discordgo.User, error)
	ChannelMessage(channelID, messageID string, options ...discordgo.RequestOption) (*discordgo.Message, error)
	ChannelMessageDelete(channelID, messageID string, options ...discordgo.RequestOption) error
}

// retireMessage deletes one of this bot's own past messages, once per process
// start. A message already gone, or by another author, is left and logged.
func (a *Agent) retireMessage(ctx context.Context, discord retiredDiscord, retired RetiredMessage) {
	timeout, cancel := context.WithTimeout(ctx, widgetTimeout)
	defer cancel()
	outcome := "deleted"
	self, err := discord.User("@me", discordgo.WithContext(timeout))
	var message *discordgo.Message
	if err == nil {
		message, err = discord.ChannelMessage(retired.Channel, retired.Message, discordgo.WithContext(timeout))
	}
	switch {
	case err != nil && discordCode(err) == discordgo.ErrCodeUnknownMessage:
		outcome, err = "already_gone", nil
	case err != nil:
		outcome = "failed"
	case message.Author == nil || message.Author.ID != self.ID:
		outcome = "not_mine"
	default:
		if err = discord.ChannelMessageDelete(retired.Channel, retired.Message, discordgo.WithContext(timeout)); err != nil {
			outcome = "failed"
		}
	}
	attrs := []slog.Attr{slog.String("outcome", outcome), slog.String("message", retired.Message)}
	if err != nil {
		attrs = append(attrs, slog.String("error", err.Error()))
	}
	a.telemetry.Info(ctx, "widget.retired", attrs...)
}

// runWidget logs every write, and any other outcome only when it changes.
func (a *Agent) runWidget(ctx context.Context, keeper *widgetKeeper) {
	// Discord's code for refusing further edits to a message over an hour old.
	const oldEditCap = 30046
	last := ""
	for {
		refreshing, cancel := context.WithTimeout(ctx, widgetTimeout)
		outcome, err := keeper.refresh(refreshing)
		cancel()
		if ctx.Err() != nil {
			return
		}
		wait := keeper.widget.Interval()
		state := string(outcome)
		attrs := []slog.Attr{
			slog.String("widget", keeper.widget.Name), slog.String("outcome", state),
		}
		if err != nil {
			state += err.Error()
			attrs = append(attrs, slog.String("error", err.Error()))
			if discordCode(err) == oldEditCap {
				wait = max(wait, widgetEditCooldown)
			}
		}
		if keeper.swept > 0 {
			a.telemetry.Info(ctx, "widget.swept",
				slog.String("widget", keeper.widget.Name), slog.Int("deleted", keeper.swept))
			keeper.swept = 0
		}
		switch {
		case outcome == widgetPosted || outcome == widgetEdited:
			a.telemetry.Info(ctx, "widget.refreshed", attrs...)
		case state == last:
		case outcome == widgetUnmoved:
			a.telemetry.Info(ctx, "widget.refreshed", attrs...)
		default:
			a.telemetry.Warn(ctx, "widget.not_refreshed", attrs...)
		}
		last = state
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}
