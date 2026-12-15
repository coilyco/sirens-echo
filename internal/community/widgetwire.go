package community

import (
	"context"
	"log/slog"
	"time"
)

// Builds the input widgets for a deployment that has a database for them.

// widgetStaff reads the access policy's staff roles, the default recorded for
// open question 4 in docs/sirens-echo-content-widgets.md.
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
	laws, err := newLawWidget(store, nil, a.widgetStaff)
	if err == nil {
		a.widgets, err = newWidgetRouter(laws)
	}
	if err != nil {
		store.Close()
		a.telemetry.Error(ctx, "widgets.declaration_invalid", slog.String("error", err.Error()))
		return
	}
	a.telemetry.Info(ctx, "widgets.registered", slog.Int("widgets", len(a.widgets)))
}
