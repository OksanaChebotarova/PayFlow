package postgres

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestErrorMapping(t *testing.T) {
	unique := fmt.Errorf("insert: %w", &pgconn.PgError{Code: "23505", ConstraintName: "payments_pkey"})
	check := &pgconn.PgError{Code: "23514", ConstraintName: "amount_positive"}

	tests := []struct {
		name string
		got  bool
		want bool
	}{
		{"unique any constraint", IsUniqueViolation(unique, ""), true},
		{"unique named constraint", IsUniqueViolation(unique, "payments_pkey"), true},
		{"unique other constraint", IsUniqueViolation(unique, "other"), false},
		{"unique on check error", IsUniqueViolation(check, ""), false},
		{"check named constraint", IsCheckViolation(check, "amount_positive"), true},
		{"plain error", IsUniqueViolation(errors.New("boom"), ""), false},
		{"nil error", IsCheckViolation(nil, ""), false},
		{"data exception", IsDataException(&pgconn.PgError{Code: "22021"}), true},
		{"data exception wrapped", IsDataException(fmt.Errorf("x: %w", &pgconn.PgError{Code: "22001"})), true},
		{"data exception on check error", IsDataException(check), false},
		{"data exception on plain error", IsDataException(errors.New("boom")), false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Fatalf("got %v, want %v", tc.got, tc.want)
			}
		})
	}
}
