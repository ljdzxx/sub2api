package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/redis/go-redis/v9"
)

const (
	distillationFPRPMKeyPrefix = "rpm:dfp:"
	distillationFPRPMKeyTTL    = 120 * time.Second
)

type distillationFingerprintRateCacheImpl struct {
	rdb *redis.Client
}

// NewDistillationFingerprintRateCache creates a Redis-backed per-(user, client_fingerprint) RPM counter.
func NewDistillationFingerprintRateCache(rdb *redis.Client) service.DistillationFingerprintRateCache {
	if rdb == nil {
		return nil
	}
	return &distillationFingerprintRateCacheImpl{rdb: rdb}
}

func (c *distillationFingerprintRateCacheImpl) IncrementFingerprintRPM(ctx context.Context, userID int64, fingerprint string) (int, error) {
	if c == nil || c.rdb == nil {
		return 0, fmt.Errorf("redis client unavailable")
	}
	t, err := c.rdb.Time(ctx).Result()
	if err != nil {
		return 0, fmt.Errorf("redis TIME: %w", err)
	}
	minute := t.Unix() / 60
	key := fmt.Sprintf("%s%d:%s:%d", distillationFPRPMKeyPrefix, userID, fingerprint, minute)

	pipe := c.rdb.TxPipeline()
	incr := pipe.Incr(ctx, key)
	pipe.Expire(ctx, key, distillationFPRPMKeyTTL)
	if _, err := pipe.Exec(ctx); err != nil {
		return 0, fmt.Errorf("distillation fingerprint rpm increment: %w", err)
	}
	return int(incr.Val()), nil
}
