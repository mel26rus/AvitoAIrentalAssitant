package scheduler

import (
	"context"
	"log/slog"
	"time"
)

type scheduledJob struct {
	job     Job
	nextRun time.Time
}

type Scheduler struct {
	jobs []*scheduledJob
}

func New() *Scheduler {
	return &Scheduler{
		jobs: make([]*scheduledJob, 0),
	}
}

func (s *Scheduler) Add(job Job) {
	s.jobs = append(s.jobs, &scheduledJob{
		job:     job,
		nextRun: job.NextRun(time.Now()),
	})
}

func (s *Scheduler) Run(ctx context.Context) {
	if len(s.jobs) == 0 {
		slog.Warn("Scheduler started with no jobs")
		<-ctx.Done()
		return
	}

	slog.Info("Scheduler started", "jobs", len(s.jobs))
	for {
		var next *scheduledJob
		for _, job := range s.jobs {
			if next == nil || job.nextRun.Before(next.nextRun) {
				next = job
			}
		}

		wait := time.Until(next.nextRun)
		if wait < 0 {
			wait = 0
		}
		timer := time.NewTimer(wait)

		select {
		case <-ctx.Done():
			timer.Stop()
			slog.Info("Scheduler stopped")
			return
		case <-timer.C:
			slog.Debug("Running job", "name", next.job.Name())
			next.nextRun = next.job.NextRun(time.Now())

			go func(j Job) {
				if err := j.Run(ctx); err != nil {
					slog.Error("Job failed", "name", j.Name(), "error", err)
				}
			}(next.job)
		}
	}
}
