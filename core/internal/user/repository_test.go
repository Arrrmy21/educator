package user_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"educator/core/internal/user"
	"educator/core/migrations"
	"educator/pkg/testdb"
)

func TestRepository(t *testing.T) {
	repo := user.NewRepository(testdb.Migrated(t, migrations.FS))
	ctx := context.Background()

	created, err := repo.Create(ctx, "alice@example.com", "hash-1", user.RoleStudent)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.ID == "" || created.CreatedAt.IsZero() {
		t.Errorf("Create did not return generated fields: %+v", created)
	}
	if time.Since(created.CreatedAt) > time.Minute {
		t.Errorf("CreatedAt = %v, want about now", created.CreatedAt)
	}
	want := user.User{ID: created.ID, Email: "alice@example.com", PasswordHash: "hash-1", Role: user.RoleStudent, CreatedAt: created.CreatedAt}
	if created != want {
		t.Errorf("Create = %+v, want %+v", created, want)
	}

	t.Run("duplicate email in any case", func(t *testing.T) {
		for _, email := range []string{"alice@example.com", "Alice@Example.COM"} {
			if _, err := repo.Create(ctx, email, "hash-2", user.RoleStudent); !errors.Is(err, user.ErrEmailTaken) {
				t.Errorf("Create(%q) err = %v, want ErrEmailTaken", email, err)
			}
		}
	})

	t.Run("get by email ignores case", func(t *testing.T) {
		got, err := repo.GetByEmail(ctx, "ALICE@example.com")
		if err != nil {
			t.Fatalf("GetByEmail: %v", err)
		}
		if !got.CreatedAt.Equal(created.CreatedAt) {
			t.Errorf("CreatedAt = %v, want %v", got.CreatedAt, created.CreatedAt)
		}
		got.CreatedAt = created.CreatedAt
		if got != created {
			t.Errorf("GetByEmail = %+v, want %+v", got, created)
		}
	})

	t.Run("get by email not found", func(t *testing.T) {
		if _, err := repo.GetByEmail(ctx, "nobody@example.com"); !errors.Is(err, user.ErrNotFound) {
			t.Errorf("err = %v, want ErrNotFound", err)
		}
	})

	t.Run("get by id", func(t *testing.T) {
		got, err := repo.GetByID(ctx, created.ID)
		if err != nil {
			t.Fatalf("GetByID: %v", err)
		}
		if got.ID != created.ID || got.Email != created.Email || got.Role != created.Role {
			t.Errorf("GetByID = %+v, want %+v", got, created)
		}
	})

	t.Run("get by id not found", func(t *testing.T) {
		for _, id := range []string{"00000000-0000-0000-0000-000000000000", "not-a-uuid"} {
			if _, err := repo.GetByID(ctx, id); !errors.Is(err, user.ErrNotFound) {
				t.Errorf("GetByID(%q) err = %v, want ErrNotFound", id, err)
			}
		}
	})

	t.Run("admin role stored", func(t *testing.T) {
		u, err := repo.Create(ctx, "root@example.com", "hash-3", user.RoleAdmin)
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		if u.Role != user.RoleAdmin {
			t.Errorf("Role = %q, want admin", u.Role)
		}
	})
}
