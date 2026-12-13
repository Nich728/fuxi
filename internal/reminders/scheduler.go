package reminders

import (
	"context"
	"log/slog"
	"time"
)

// RunScheduler calls Tick every minute until ctx is cancelled (SYSTEM_DESIGN
// §11.1). Several workers may run it: the jobs' dedupe keys make the second
// enqueue a no-op.
func (s *Service) RunScheduler(ctx context.Context, log *slog.Logger) {
	if !s.Enabled() {
		log.Info("reminders off: set FUXI_VAPID_PUBLIC_KEY and FUXI_VAPID_PRIVATE_KEY to turn them on")
		return
	}
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		if n, err := s.Tick(ctx); err != nil && ctx.Err() == nil {
			log.Error("reminder tick", "err", err)
		} else if n > 0 {
			log.Info("reminders due", "devices", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
