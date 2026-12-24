package postgres

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/dani-vaibhav/runwell/internal/migrate"
	"github.com/dani-vaibhav/runwell/internal/store"
)

func TestPostgresAuthRoundTrip(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL is not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	db, err := Open(ctx, dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := migrate.Apply(ctx, db.Pool()); err != nil {
		db.Close()
		t.Fatalf("migrate: %v", err)
	}

	email := "pg-test-" + time.Now().Format("150405.000") + "@runwell.local"
	user, err := db.CreateUser(ctx, store.User{
		Email:        email,
		PasswordHash: "hash",
		GlobalRole:   store.RoleViewer,
	})
	if err != nil {
		db.Close()
		t.Fatalf("create user: %v", err)
	}
	defer func() {
		_, _ = db.Pool().Exec(context.Background(), `DELETE FROM users WHERE id = $1`, user.ID)
		db.Close()
	}()
	got, err := db.GetUserByID(ctx, user.ID)
	if err != nil {
		t.Fatalf("get user: %v", err)
	}
	if got.Email != email {
		t.Fatalf("email = %q", got.Email)
	}
}
