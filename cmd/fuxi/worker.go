package main

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Nich728/fuxi/internal/dictionary"
	"github.com/Nich728/fuxi/internal/identity"
	"github.com/Nich728/fuxi/internal/jobs"
	"github.com/Nich728/fuxi/internal/learner"
	"github.com/Nich728/fuxi/internal/platform/clock"
	"github.com/Nich728/fuxi/internal/platform/config"
	"github.com/Nich728/fuxi/internal/platform/db"
	"github.com/Nich728/fuxi/internal/reminders"
	"github.com/Nich728/fuxi/internal/scheduling"
	"github.com/Nich728/fuxi/internal/study"
)

// runWorker runs the background job queue (SYSTEM_DESIGN §11) until shutdown.
func runWorker(ctx context.Context, cfg config.Config, log *slog.Logger) error {
	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	log.Info("worker started")
	w, rem, lrn := newWorker(pool, clock.System{}, log, cfg.Push, nil)
	go rem.RunScheduler(ctx, log.With("module", "reminders"))
	go lrn.RunScheduler(ctx, log.With("module", "learner"))
	err = w.Run(ctx)
	log.Info("worker stopped")
	return err
}

// newWorker registers every job handler. It also returns the reminders and
// learner services, whose schedulers run beside the worker (SYSTEM_DESIGN
// §11.1, §9.7); sender replaces Web Push in tests.
func newWorker(pool *pgxpool.Pool, clk clock.Clock, log *slog.Logger, push config.Push, sender reminders.Sender) (*jobs.Worker, *reminders.Service, *learner.Service) {
	ids := identity.NewService(pool, clk, "")
	dictSvc := dictionary.NewService(pool)
	studySvc := study.NewService(pool, clk, studyDictionary{dictSvc}, ids, scheduling.NewStore(pool))
	learnerSvc := learner.NewService(pool, clk, learnerCards{studySvc}, dictSvc)
	studySvc.UseKnownWords(learnerSvc)
	learnerSvc.UseWords(learnerWords{dictSvc})
	rem := newReminders(pool, clk, ids, studySvc, push, sender)
	return jobs.NewWorker(pool, clk, log.With("module", "jobs"), map[string]jobs.Handler{
		study.JobImportCSV:   studySvc.ImportCSVJob,
		study.JobHSKDeck:     studySvc.HSKDeckJob,
		reminders.JobSend:    rem.SendJob,
		learner.JobRecompute: learnerSvc.RecomputeJob,
	}), rem, learnerSvc
}
