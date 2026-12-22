package harness

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	model "github.com/allotroper/floqex/api/app/models/harness"
)

type Worker struct {
	Service *Service
	Owner   string
	Lease   time.Duration
	Poll    time.Duration
	OnError func(code string)
}

// run continuously scans durable work even when the wake-up channel is unavailable.
func (w Worker) run(ctx context.Context, wake <-chan delivery) error {
	if w.Poll <= 0 || !w.valid() {
		return ErrInvalid
	}
	// Notifications must not reset or starve the independent recovery scan.
	poll := time.NewTicker(w.Poll)
	defer poll.Stop()
	drain := make(chan struct{}, 1)
	drain <- struct{}{}
	for {
		var d delivery
		select {
		case <-ctx.Done():
			return ctx.Err()
		case d = <-wake:
		case <-poll.C:
			if _, err := w.Service.expireApproval(ctx); err != nil && w.OnError != nil {
				w.OnError(errorCode(err))
			}
		case <-drain:
		}
		worked, err := w.process(ctx, d)
		if err != nil && w.OnError != nil && ctx.Err() == nil {
			w.OnError(errorCode(err))
		}
		if worked && err == nil {
			select {
			case drain <- struct{}{}:
			default:
			}
		}
	}
}

func (w Worker) valid() bool {
	return w.Service != nil && strings.TrimSpace(w.Owner) != "" && len(w.Owner) <= 128 && w.Lease >= time.Second
}

// Once processes at most one step. Shutdown or lease loss abandons the attempt;
// the next owner must honor the operation's recovery policy.
func (w Worker) Once(ctx context.Context) (bool, error) {
	if !w.valid() {
		return false, ErrInvalid
	}
	if expired, err := w.Service.expireApproval(ctx); expired || err != nil {
		return expired, err
	}
	return w.process(ctx, delivery{})
}

func (w Worker) process(ctx context.Context, d delivery) (bool, error) {
	l, err := w.Service.claim(ctx, w.Owner, w.Lease, d.notice)
	if d.claimed != nil {
		if errors.Is(err, errNoWork) {
			d.claimed <- nil
		} else {
			d.claimed <- err
		}
	}
	if errors.Is(err, errNoWork) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	work, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		interval := w.Lease / 3
		if l.run.Origin != "" {
			interval = min(interval, time.Second)
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-work.Done():
				done <- nil
				return
			case <-ticker.C:
				if err := w.Service.renew(work, l, w.Lease); err != nil {
					if work.Err() != nil {
						done <- nil
						return
					}
					cancel()
					done <- err
					return
				}
			}
		}
	}()
	status, output, execErr := w.execute(work, l)
	cancel()
	if err := <-done; err != nil {
		return true, err
	}
	if err := ctx.Err(); err != nil {
		return true, err
	}
	if status == "" {
		return true, execErr
	}
	if status == NeedsReconciliation {
		l.run.ErrorCode = "write_unconfirmed"
	} else if execErr != nil {
		l.run.ErrorCode = errorCode(execErr)
	}
	if err := w.Service.finish(ctx, l, status, output); err != nil {
		return true, err
	}
	return true, execErr
}

func (w Worker) execute(ctx context.Context, l *lease) (string, json.RawMessage, error) {
	step := l.step
	// Public tools have a durable dispatch marker. Reclaiming a lease before
	// the call was sent does not make the result of a write uncertain.
	if l.run.Origin != "" && step.Kind == mcpStep {
		return w.Service.executeMCP(ctx, l)
	}
	workflowCall := l.run.Origin != "" && step.Kind == workflowStep
	if workflowCall && l.operation.Receipt == workflowDispatched {
		return NeedsReconciliation, nil, nil
	}
	uncertain := step.Effect == ExternalWrite && step.LeaseEpoch > 1 && !workflowCall
	rejected := Failed
	if uncertain {
		rejected = NeedsReconciliation
	}
	db := w.Service.db.WithContext(ctx)
	member, err := authorizeMember(db, l.run)
	if err != nil {
		if errors.Is(err, ErrDenied) {
			return rejected, nil, err
		}
		return "", nil, err
	}
	if l.run.Origin != "" {
		if l.step.LeaseEpoch > 3 {
			var expired int64
			if err := db.Model(&model.Attempt{}).Where("step_id=? AND status=?", l.step.ID, "expired").Count(&expired).Error; err != nil {
				return "", nil, err
			}
			if expired >= 3 {
				return Failed, nil, errBudget
			}
		}
		if step.Kind == workflowStep {
			return w.Service.executeWorkflow(ctx, l)
		}
		if skillStep(step.Kind) {
			return w.Service.executeSkill(ctx, l)
		}
		return w.Service.executeAgent(ctx, l, member.UserID)
	}
	t, ok := w.Service.tools[step.Kind]
	if step.Effect == ReadOnly && step.LeaseEpoch > 3 {
		return Failed, nil, errors.New("harness: read attempts exhausted")
	}
	if !ok || t.Effect != step.Effect {
		return rejected, nil, ErrInvalid
	}
	call := Call{Scope: l.run.Scope, RunID: l.run.ID, OperationID: l.operation.ID, Input: json.RawMessage(step.Input), beforeCommit: l.checkCommit}
	if step.Position > 0 && !uncertain {
		prev, err := receipt(db, step.RunID, step.Position-1)
		if errors.Is(err, ErrCheckpoint) {
			return Failed, nil, err
		}
		if err != nil {
			return "", nil, err
		}
		call.Previous = prev
	}
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	var writeErr error
	if !uncertain {
		result, err := t.Execute(ctx, call)
		if err == nil {
			if len(result) <= 4<<20 && json.Valid(result) {
				return Succeeded, result, nil
			}
			err = errors.New("harness: invalid tool result")
		}
		if step.Effect != ExternalWrite || refused(err) {
			return Failed, nil, err
		}
		if errors.Is(err, ErrLeaseLost) || ctx.Err() != nil {
			return "", nil, err
		}
		writeErr = err
	}
	// A lost acknowledgement and a recovered lease have the same rule:
	// query the existing operation once, never dispatch another write.
	if t.Lookup == nil {
		return NeedsReconciliation, nil, writeErr
	}
	result, confirmed, err := t.Lookup(ctx, call)
	if err != nil || !confirmed || len(result) > 4<<20 || !json.Valid(result) {
		return NeedsReconciliation, nil, errors.Join(writeErr, err)
	}
	return Succeeded, result, nil
}
