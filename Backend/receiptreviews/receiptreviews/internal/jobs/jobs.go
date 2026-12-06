// Package jobs runs periodic maintenance. Every server runs the scheduler,
// but each job takes a MariaDB advisory lock first, so exactly one server
// performs a given run however many are deployed.
package jobs

import (
	"context"
	"log/slog"
	"time"

	"receiptreviews/internal/auth"
	"receiptreviews/internal/config"
	"receiptreviews/internal/db"
)

// Runner owns the background jobs.
type Runner struct {
	cfg     config.Jobs
	db      *db.DB
	refresh *auth.RefreshStore
}

// New creates a runner.
func New(cfg config.Jobs, d *db.DB, r *auth.RefreshStore) *Runner {
	return &Runner{cfg: cfg, db: d, refresh: r}
}

// Start launches the jobs; they stop when ctx is cancelled.
func (r *Runner) Start(ctx context.Context) {
	if !r.cfg.Enabled {
		return
	}
	go r.every(ctx, "rr_cleanup", r.cfg.RefreshCleanupInterval.Duration, r.cleanup)
	go r.every(ctx, "rr_rating_reconcile", r.cfg.RatingReconcileInterval.Duration, r.reconcileRatings)
}

// every runs fn on a ticker under the named advisory lock.
func (r *Runner) every(ctx context.Context, lock string, interval time.Duration, fn func(context.Context) error) {
	if interval <= 0 {
		return
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			start := time.Now()
			ran, err := r.db.WithAdvisoryLock(ctx, lock, fn)
			switch {
			case err != nil:
				slog.Error("job failed", "job", lock, "err", err)
			case ran:
				slog.Info("job done", "job", lock, "duration_ms", time.Since(start).Milliseconds())
			}
		}
	}
}

// cleanup removes expired refresh tokens and, if a retention period is set,
// old OCR attempts. Deletes run in small batches to keep locks short.
func (r *Runner) cleanup(ctx context.Context) error {
	n, err := r.refresh.DeleteExpired(ctx)
	if err != nil {
		return err
	}
	slog.Info("expired refresh tokens deleted", "count", n)
	if r.cfg.OCRAttemptRetentionDays <= 0 {
		return nil
	}
	cutoff := time.Now().UTC().AddDate(0, 0, -r.cfg.OCRAttemptRetentionDays)
	for {
		res, err := r.db.Primary.ExecContext(ctx,
			`DELETE FROM ocr_attempts WHERE created_at < ? LIMIT 5000`, cutoff)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n < 5000 {
			return nil
		}
	}
}

// reconcileRatings rebuilds business_rating_cache from the source tables,
// 1000 businesses per statement. The triggers keep the cache exact in normal
// operation; this repairs drift from changes that bypass triggers (manual
// SQL, ON DELETE CASCADE). INSERT ... SELECT briefly share-locks the rows it
// reads, so a review posted mid-batch waits a moment rather than being lost.
func (r *Runner) reconcileRatings(ctx context.Context) error {
	var maxID int64
	if err := r.db.Primary.QueryRowContext(ctx, `SELECT COALESCE(MAX(business_id), 0) FROM businesses`).Scan(&maxID); err != nil {
		return err
	}
	const batch = 1000
	for lo := int64(0); lo <= maxID; lo += batch {
		hi := lo + batch - 1
		if _, err := r.db.Primary.ExecContext(ctx, `
			INSERT INTO business_rating_cache (business_id, review_count, stars_sum)
			SELECT b.business_id, COALESCE(x.n, 0), COALESCE(x.s, 0)
			  FROM businesses b
			  LEFT JOIN (SELECT rv.business_id, COUNT(*) AS n, SUM(rv.stars) AS s
			               FROM reviews rv
			               JOIN receipts rc ON rc.receipt_id = rv.receipt_id AND rc.status = 'verified'
			              WHERE rv.business_id BETWEEN ? AND ?
			              GROUP BY rv.business_id) x ON x.business_id = b.business_id
			 WHERE b.business_id BETWEEN ? AND ?
			ON DUPLICATE KEY UPDATE review_count = VALUES(review_count), stars_sum = VALUES(stars_sum)`,
			lo, hi, lo, hi); err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	return nil
}
