package auth

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pashagolub/pgxmock/v3"
)

func TestServiceAccountStore_Upsert(t *testing.T) {
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}
	defer mock.Close()
	store := &ServiceAccountStore{pool: mock}

	id := uuid.New()
	mock.ExpectExec("INSERT INTO service_accounts").
		WithArgs(id, "ci-bot", "CI Bot").
		WillReturnResult(pgxmock.NewResult("INSERT", 1))

	if err := store.Upsert(context.Background(), id, "ci-bot", "CI Bot"); err != nil {
		t.Fatalf("Upsert: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unfulfilled expectations: %s", err)
	}
}

func TestServiceAccountStore_GetByClientID(t *testing.T) {
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}
	defer mock.Close()
	store := &ServiceAccountStore{pool: mock}

	id := uuid.New()
	mock.ExpectQuery("SELECT id, client_id, display_name").
		WithArgs("ci-bot").
		WillReturnRows(pgxmock.NewRows([]string{"id", "client_id", "display_name", "created_at", "last_seen_at"}).
			AddRow(id, "ci-bot", "CI Bot", time.Now(), time.Now()))

	sa, err := store.GetByClientID(context.Background(), "ci-bot")
	if err != nil {
		t.Fatalf("GetByClientID: %v", err)
	}
	if sa.ID != id || sa.ClientID != "ci-bot" || sa.DisplayName != "CI Bot" {
		t.Errorf("unexpected record: %+v", sa)
	}

	// error path
	mock.ExpectQuery("SELECT id, client_id, display_name").WithArgs("nope").WillReturnError(assertErr)
	if _, err := store.GetByClientID(context.Background(), "nope"); err == nil {
		t.Error("expected error for missing client_id")
	}
}

// assertErr is a sentinel error for table-free error-path assertions.
var assertErr = &staticErr{"boom"}

type staticErr struct{ s string }

func (e *staticErr) Error() string { return e.s }
