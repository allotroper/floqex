package attachments

import (
	"context"
	"crypto/rand"
	"log/slog"
	"time"

	"gorm.io/gorm"
)

// Only synchronous graphs need a renewable lease. An expired owner can be
// replaced, but its late heartbeat and deferred release cannot affect a new one.
func KeepAlive(ctx context.Context, db *gorm.DB, r Run) func() {
	if r.Kind != "workflow" || r.ID == "" {
		return func() {}
	}
	db = private(db)
	owner := rand.Text()
	epoch := db.NowFunc().UnixNano()
	now := db.NowFunc().UTC()
	claim := r.refs(db.WithContext(ctx)).Where("active=? AND (lease_owner='' OR lease_until<=?)", true, now).
		Updates(map[string]any{"lease_owner": owner, "lease_epoch": epoch, "lease_until": now.Add(leaseTTL)})
	if claim.Error != nil || claim.RowsAffected == 0 {
		slog.Warn("image lease acquisition failed")
		return func() {}
	}
	work, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(leaseTTL / 4)
		defer tick.Stop()
		for {
			select {
			case <-work.Done():
				return
			case <-tick.C:
				heartbeat, stop := context.WithTimeout(work, 10*time.Second)
				update := r.refs(db.WithContext(heartbeat)).Where("active=? AND lease_owner=? AND lease_epoch=?", true, owner, epoch).
					Update("lease_until", db.NowFunc().UTC().Add(leaseTTL))
				stop()
				if update.Error != nil {
					slog.Warn("image lease renewal failed")
				} else if update.RowsAffected == 0 {
					return
				}
			}
		}
	}()
	return func() {
		cancel()
		<-done
		finish, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer stop()
		if err := r.refs(db.WithContext(finish)).Where("lease_owner=? AND lease_epoch=?", owner, epoch).Update("active", false).Error; err != nil {
			slog.Warn("image lease release failed")
		}
	}
}

// Release can abandon a synchronous graph before the execution lease starts.
// Durable runs release via their authoritative terminal status during cleanup.
func Release(db *gorm.DB, r Run) error {
	if r.Kind != "workflow" {
		return ErrDenied
	}
	return r.refs(private(db)).Where("lease_owner='' AND lease_epoch=0").Update("active", false).Error
}
