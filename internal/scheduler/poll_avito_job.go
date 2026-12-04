package scheduler

import (
	"context"
	"time"
)

type AvitoPoller interface {
	PollAndProcess(ctx context.Context) error
}

type PollAvitoJob struct {
	poller   AvitoPoller
	interval time.Duration
}

func NewPollAvitoJob(poller AvitoPoller, interval time.Duration) *PollAvitoJob {
	if interval <= 0 {
		interval = 15 * time.Second
	}
	return &PollAvitoJob{
		poller:   poller,
		interval: interval,
	}
}

func (j *PollAvitoJob) Name() string {
	return "Poll Avito Messages Job"
}

func (j *PollAvitoJob) NextRun(now time.Time) time.Time {
	return now.Add(j.interval)
}

func (j *PollAvitoJob) Run(ctx context.Context) error {
	return j.poller.PollAndProcess(ctx)
}
