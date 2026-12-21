package community

import (
	"context"
	"log/slog"
	"time"
)

// Builds the input widgets for a deployment that has a database for them.

// widgetStaff reads the access policy's staff roles, the default recorded for
// open question 4 on COI-5181.
func (a *Agent) widgetStaff(request widgetRequest) bool {
	return a.access.StaffPosture(request.Origin.GuildID, request.Roles)
}

// openWidgets registers the widgets. Player content is not regenerable, so a
// deployment with no Postgres gets none rather than a store that forgets.
func (a *Agent) openWidgets() {
	if !a.cfg.ContentWidgets || !a.cfg.DiscordCommandsEnabled || a.cfg.JobStoreDSN == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	store, err := OpenPostgresContentStore(ctx, a.cfg.JobStoreDSN)
	if err != nil {
		a.telemetry.Error(ctx, "widgets.store_unavailable", slog.String("error", err.Error()))
		return
	}
	var expander lawQueryExpander
	var notes lawChat
	var run func(func())
	if a.cfg.LawExpander {
		chat := newProxyLawChat(a.cfg, a.proxyHTTP, a.telemetry)
		expander, notes = proxyLawExpander{chat: chat}, chat
		run = func(work func()) {
			go func() {
				defer RecoverCrash()
				work()
			}()
		}
	}
	laws, err := newLawWidgetCarded(store, expander, notes, run, a.cfg.LawCardURL, a.widgetStaff)
	if err == nil {
		a.widgets, err = newWidgetRouter(laws)
	}
	if err != nil {
		store.Close()
		a.telemetry.Error(ctx, "widgets.declaration_invalid", slog.String("error", err.Error()))
		return
	}
	a.content = store
	a.telemetry.Info(ctx, "widgets.registered", slog.Int("widgets", len(a.widgets)))
}

// keepContent purges on a ticker until stopped. Retention is the store's rule,
// so a purge that fails is logged and tried again next tick.
func (a *Agent) keepContent(ctx context.Context) func() {
	if a.content == nil {
		return func() {}
	}
	running, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer RecoverCrash()
		ticker := time.NewTicker(contentPurgeInterval)
		defer ticker.Stop()
		for {
			select {
			case <-running.Done():
				return
			case <-ticker.C:
				a.purgeContent(running)
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

func (a *Agent) purgeContent(ctx context.Context) {
	deleted, err := a.content.PurgeDeleted(ctx, time.Now().Add(-contentDeleteRetention))
	if err != nil {
		a.telemetry.Info(ctx, "content.purge_failed", slog.String("error", err.Error()))
	}
	drafts, err := a.content.PurgeExpiredDrafts(ctx)
	if err != nil {
		a.telemetry.Info(ctx, "content.purge_failed", slog.String("error", err.Error()))
	}
	if deleted+drafts > 0 {
		a.telemetry.Info(ctx, "content.purged", slog.Int("deleted", deleted), slog.Int("drafts", drafts))
	}
}
