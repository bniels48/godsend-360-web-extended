package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"godsend/models"
)

func status(a *App, game string) models.GameStatus {
	v, _ := a.JobQueue.Load(game)
	s, _ := v.(models.GameStatus)
	return s
}

func TestJobControlPauseResumeCancel(t *testing.T) {
	a := NewApp()
	if a.PauseJob("none") || a.Job("none").Canceled() || a.Job("none").Pausable() {
		t.Fatal("a job that does not run cannot be paused")
	}
	c := a.BeginJob("g")
	if a.PauseJob("g") {
		t.Fatal("only a download can be paused")
	}
	leave := c.Downloading()
	a.LogStatus("g", "Processing", "Downloading: 41% (1/2 MB)")
	runs := make(chan int, 8)
	n := 0
	result := make(chan error, 1)
	go func() {
		result <- c.Run(context.Background(), func(ctx context.Context) error {
			n++
			runs <- n
			<-ctx.Done()
			return ctx.Err()
		})
	}()
	<-runs
	if !a.PauseJob("g") || a.PauseJob("g") {
		t.Fatal("pause should work exactly once")
	}
	a.LogStatus("g", "Processing", "Downloading: 42%") // a late progress line
	if s := status(a, "g"); s.State != "Paused" || s.Message != "Paused at 41%" {
		t.Fatalf("status = %+v", s)
	}
	select {
	case <-runs:
		t.Fatal("ran while paused")
	case <-time.After(50 * time.Millisecond):
	}
	if !a.ResumeJob("g") || a.ResumeJob("g") {
		t.Fatal("resume should work exactly once")
	}
	if got := <-runs; got != 2 {
		t.Fatalf("run %d after resume", got)
	}
	if c.PausedFor() < 40*time.Millisecond {
		t.Fatal("paused time not counted")
	}
	a.PauseJob("g")
	c.Cancel() // also ends a paused job
	if err := <-result; !errors.Is(err, ErrCanceled) {
		t.Fatalf("err = %v", err)
	}
	if a.ResumeJob("g") || c.Pausable() {
		t.Fatal("a canceled job stays canceled")
	}
	leave()
	a.FinishJob("g", c)
	<-c.Done()
	if a.Job("g") != nil {
		t.Fatal("still registered")
	}
}

// A step's own error, and pausing and resuming before the step notices.
func TestJobControlRunErrors(t *testing.T) {
	a := NewApp()
	c := a.BeginJob("g")
	defer c.Downloading()()
	own := errors.New("disk full")
	if err := c.Run(context.Background(), func(context.Context) error { return own }); err != own {
		t.Fatalf("err = %v", err)
	}
	n := 0
	err := c.Run(context.Background(), func(ctx context.Context) error {
		n++
		if n == 1 {
			a.PauseJob("g")
			a.ResumeJob("g")
			<-ctx.Done()
			return ctx.Err()
		}
		return nil
	})
	if err != nil || n != 2 {
		t.Fatalf("err = %v after %d runs", err, n)
	}
	var none *JobControl
	if err := none.Run(context.Background(), func(context.Context) error { return own }); err != own {
		t.Fatal("no job should just run the step")
	}
}
