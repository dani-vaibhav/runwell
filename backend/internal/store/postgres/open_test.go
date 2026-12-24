package postgres

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestOpenWithRetrySucceedsAfterTransientFailure(t *testing.T) {
	attempts := 0
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	store, err := openWithRetry(ctx, "unused", 10*time.Millisecond, func(context.Context, string) (*Store, error) {
		attempts++
		if attempts < 3 {
			return nil, errors.New("database unavailable")
		}
		return &Store{}, nil
	})
	if err != nil {
		t.Fatalf("openWithRetry: %v", err)
	}
	if store == nil {
		t.Fatal("expected store")
	}
	if attempts != 3 {
		t.Fatalf("attempts = %d", attempts)
	}
}

func TestOpenWithRetryStopsWhenContextExpires(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()

	_, err := openWithRetry(ctx, "unused", 15*time.Millisecond, func(context.Context, string) (*Store, error) {
		return nil, errors.New("database unavailable")
	})
	if err == nil {
		t.Fatal("expected retry to stop")
	}
}
