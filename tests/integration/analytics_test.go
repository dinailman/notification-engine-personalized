package integration

import (
	"context"
	"testing"
	"time"

	"github.com/dinailman/notification-engine-personalized/internal/models"
)

// TestAnalyticsCountsASentNotification needs a sent row on purpose: with none, the daily
// breakdown scans nothing, which is how a date column that could not be read into
// DayMetric.Date went unnoticed.
func TestAnalyticsCountsASentNotification(t *testing.T) {
	r := repo(t)
	ctx := context.Background()

	user := newUser(t, r, "UTC")
	newEventRule(t, r, user.ID, "task_completed")
	_, created, err := r.CreateEvent(ctx, models.Event{UserID: user.ID, EventType: "task_completed", OccurredAt: time.Now().UTC()})
	if err != nil || len(created) != 1 {
		t.Fatalf("create event: created=%d err=%v, want one notification", len(created), err)
	}
	if err := r.MarkSent(ctx, created[0].ID, 1, "test"); err != nil {
		t.Fatalf("mark sent: %v", err)
	}

	now := time.Now().UTC()
	got, err := r.Analytics(ctx, now.Add(-time.Hour), now.Add(time.Hour), user.ID, "")
	if err != nil {
		t.Fatalf("analytics: %v", err)
	}
	if got.TotalSent != 1 || len(got.ByDay) != 1 || len(got.ByUser) != 1 || len(got.ByChannel) != 1 {
		t.Fatalf("analytics = %+v, want one sent notification in every breakdown", got)
	}
	if _, err := time.Parse("2006-01-02", got.ByDay[0].Date); err != nil {
		t.Fatalf("by_day date %q is not YYYY-MM-DD", got.ByDay[0].Date)
	}
}
