// jobcontrol.go - cancel and pause for running jobs.
package app

import (
	"context"
	"errors"
	"regexp"
	"sync"
	"time"

	"godsend/models"
)

// ErrCanceled is what a download or upload returns after its job was canceled.
var ErrCanceled = errors.New("canceled")

// JobControl lets the queue stop or pause one running job. A nil *JobControl is
// valid and never canceled or paused, so code that runs without a job (tests,
// background work) needs no special case.
type JobControl struct {
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}

	mu          sync.Mutex
	canceled    bool
	downloading int
	paused      bool
	change      chan struct{} // closed and replaced when paused changes
	pausedAt    time.Time
	pausedFor   time.Duration
}

// BeginJob registers a job as running. The caller must Finish it.
func (a *App) BeginJob(game string) *JobControl {
	ctx, cancel := context.WithCancel(context.Background())
	c := &JobControl{ctx: ctx, cancel: cancel, done: make(chan struct{}), change: make(chan struct{})}
	a.jobControls.Store(game, c)
	return c
}

// FinishJob ends what BeginJob started.
func (a *App) FinishJob(game string, c *JobControl) {
	a.jobControls.CompareAndDelete(game, c)
	close(c.done)
	c.cancel()
}

// Job returns the control of a running job, or nil.
func (a *App) Job(game string) *JobControl {
	if v, ok := a.jobControls.Load(game); ok {
		return v.(*JobControl)
	}
	return nil
}

// Done is closed once the job has stopped.
func (c *JobControl) Done() <-chan struct{} { return c.done }

// Cancel stops the job at its next step. It does not wait for it.
func (c *JobControl) Cancel() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.canceled = true
	c.mu.Unlock()
	c.cancel()
}

func (c *JobControl) Canceled() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.canceled
}

func (c *JobControl) Paused() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.paused
}

// Pausable reports whether the job is in a download, the only step that can wait.
func (c *JobControl) Pausable() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.downloading > 0 && !c.canceled
}

// Downloading marks a download step; call the result when it ends.
func (c *JobControl) Downloading() func() {
	if c == nil {
		return func() {}
	}
	c.mu.Lock()
	c.downloading++
	c.mu.Unlock()
	return func() {
		c.mu.Lock()
		c.downloading--
		c.mu.Unlock()
	}
}

// PausedFor is how long the job has been paused in total, for speed figures.
func (c *JobControl) PausedFor() time.Duration {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.paused {
		return c.pausedFor + time.Since(c.pausedAt)
	}
	return c.pausedFor
}

func (c *JobControl) setPaused(paused bool) bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.paused == paused || c.canceled || (paused && c.downloading == 0) {
		return false
	}
	c.paused = paused
	if paused {
		c.pausedAt = time.Now()
	} else {
		c.pausedFor += time.Since(c.pausedAt)
	}
	close(c.change)
	c.change = make(chan struct{})
	return true
}

func (c *JobControl) state() (paused bool, change chan struct{}) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.paused, c.change
}

// Run calls step with a context that ends on cancel or pause. After a pause it
// waits for resume and calls step again, so step must carry on from what it
// already has. It returns ErrCanceled after a cancel, else step's own result.
func (c *JobControl) Run(ctx context.Context, step func(ctx context.Context) error) error {
	if c == nil {
		return step(ctx)
	}
	for {
		paused, change := c.state()
		if c.Canceled() {
			return ErrCanceled
		}
		if paused {
			select {
			case <-change:
				continue
			case <-c.ctx.Done():
				return ErrCanceled
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		stepCtx, stop := context.WithCancel(ctx)
		finished := make(chan struct{})
		interrupted := make(chan bool, 1)
		go func() {
			select {
			case <-change:
				interrupted <- true
				stop()
			case <-c.ctx.Done():
				interrupted <- true
				stop()
			case <-finished:
				interrupted <- false
			}
		}()
		err := step(stepCtx)
		close(finished)
		wasInterrupted := <-interrupted
		stop()
		if err == nil {
			return nil
		}
		if c.Canceled() {
			return ErrCanceled
		}
		if !wasInterrupted || ctx.Err() != nil {
			return err
		}
	}
}

var percentRe = regexp.MustCompile(`(\d+(?:\.\d+)?)%`)

// PauseJob pauses a running download. It reports whether it did.
func (a *App) PauseJob(game string) bool {
	c := a.Job(game)
	if !c.setPaused(true) {
		return false
	}
	msg := "Paused"
	if v, ok := a.JobQueue.Load(game); ok {
		if m := percentRe.FindStringSubmatch(v.(models.GameStatus).Message); m != nil {
			msg = "Paused at " + m[1] + "%"
		}
	}
	a.LogStatus(game, "Paused", msg)
	a.Logf("QUEUE: paused %q", game)
	return true
}

// ResumeJob lets a paused download carry on.
func (a *App) ResumeJob(game string) bool {
	c := a.Job(game)
	if !c.setPaused(false) {
		return false
	}
	a.LogStatus(game, "Processing", "Resuming download...")
	a.Logf("QUEUE: resumed %q", game)
	return true
}
