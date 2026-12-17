package harness

import (
	"context"
	"errors"
	"time"

	model "github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/services/harness/wakeup"
	"gorm.io/gorm"
)

func (s *Service) nextNotice(ctx context.Context) (wakeup.Notice, bool, error) {
	var o model.Outbox
	err := s.db.WithContext(ctx).Where("sent_at IS NULL").Order("created_at,id").Take(&o).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return wakeup.Notice{}, false, nil
	}
	if err != nil {
		return wakeup.Notice{}, false, err
	}
	return wakeup.Notice{ID: o.ID, RunID: o.RunID, StepID: o.StepID}, true, nil
}

func (s *Service) markSent(ctx context.Context, n wakeup.Notice) error {
	return s.db.WithContext(ctx).Model(&model.Outbox{}).
		Where("id = ? AND step_id = ? AND run_id = ? AND sent_at IS NULL", n.ID, n.StepID, n.RunID).
		Update("sent_at", time.Now().UTC()).Error
}

type delivery struct {
	notice  wakeup.Notice
	claimed chan error
}

// Serve consumes notifications in parallel with the independent DB poller.
// One execution slot per worker. A consumer only ACKs a notification after
// the scheduler commits the claim or verifies that the step is no longer due.
func (w Worker) Serve(ctx context.Context, withQueue bool) error {
	if !w.valid() || w.Poll <= 0 {
		return ErrInvalid
	}
	if !withQueue {
		return w.run(ctx, nil)
	}
	ctx, cancel := context.WithCancel(ctx)
	queue := make(chan delivery)
	consume := func(ctx context.Context, n wakeup.Notice) error {
		d := delivery{notice: n, claimed: make(chan error, 1)}
		select {
		case queue <- d:
		case <-ctx.Done():
			return ctx.Err()
		}
		select {
		case err := <-d.claimed:
			return err
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		_ = wakeup.Run(ctx, w.Service.nextNotice, w.Service.markSent, consume)
	}()
	defer func() { cancel(); <-stopped }()
	return w.run(ctx, queue)
}
