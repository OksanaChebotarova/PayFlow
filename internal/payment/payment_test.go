package payment

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

const (
	amountMsg   = "amount must be a whole number of minor units from 1 to 99999999999"
	currencyMsg = "currency must be one of UAH, USD, EUR"
	orderIDMsg  = "order id is required and may be at most 64 characters"
)

func TestValidate(t *testing.T) {
	valid := Input{Amount: 1000, Currency: "UAH", OrderID: "order-1"}
	with := func(f func(*Input)) Input { in := valid; f(&in); return in }

	tests := []struct {
		name string
		in   Input
		want []Violation // nil = valid
	}{
		{"valid", valid, nil},
		{"amount min", with(func(in *Input) { in.Amount = 1 }), nil},
		{"amount max", with(func(in *Input) { in.Amount = 99_999_999_999 }), nil},
		{"amount zero", with(func(in *Input) { in.Amount = 0 }), []Violation{{"amount", amountMsg}}},
		{"amount negative", with(func(in *Input) { in.Amount = -1 }), []Violation{{"amount", amountMsg}}},
		{"amount above max", with(func(in *Input) { in.Amount = 100_000_000_000 }), []Violation{{"amount", amountMsg}}},
		{"currency USD", with(func(in *Input) { in.Currency = "USD" }), nil},
		{"currency EUR", with(func(in *Input) { in.Currency = "EUR" }), nil},
		{"currency lower case", with(func(in *Input) { in.Currency = "uah" }), []Violation{{"currency", currencyMsg}}},
		{"currency empty", with(func(in *Input) { in.Currency = "" }), []Violation{{"currency", currencyMsg}}},
		{"currency unsupported", with(func(in *Input) { in.Currency = "GBP" }), []Violation{{"currency", currencyMsg}}},
		{"order id empty", with(func(in *Input) { in.OrderID = "" }), []Violation{{"order_id", orderIDMsg}}},
		{"order id spaces", with(func(in *Input) { in.OrderID = "   " }), []Violation{{"order_id", orderIDMsg}}},
		{"order id space and tab", with(func(in *Input) { in.OrderID = " \t" }), []Violation{{"order_id", orderIDMsg}}},
		{"order id non-breaking space only", with(func(in *Input) { in.OrderID = "  " }), []Violation{{"order_id", orderIDMsg}}},
		{"order id 64 Cyrillic runes", with(func(in *Input) { in.OrderID = strings.Repeat("я", 64) }), nil},
		{"order id 65 Cyrillic runes", with(func(in *Input) { in.OrderID = strings.Repeat("я", 65) }), []Violation{{"order_id", orderIDMsg}}},
		{"order id padded", with(func(in *Input) { in.OrderID = "  a  " }), nil},
		{"order id with NUL", with(func(in *Input) { in.OrderID = "a\x00b" }), []Violation{{"order_id", orderIDMsg}}},
		{"all three invalid in field order", Input{Amount: 0, Currency: "uah", OrderID: ""}, []Violation{
			{"amount", amountMsg}, {"currency", currencyMsg}, {"order_id", orderIDMsg},
		}},
		{"two invalid", Input{Amount: -3, Currency: "UAH", OrderID: strings.Repeat("x", 65)}, []Violation{
			{"amount", amountMsg}, {"order_id", orderIDMsg},
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.in.Validate()
			if tc.want == nil {
				if err != nil {
					t.Fatalf("Validate() = %v, want nil", err)
				}
				return
			}
			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("Validate() = %v, want errors.Is ErrInvalid", err)
			}
			var verr *ValidationError
			if !errors.As(err, &verr) {
				t.Fatalf("Validate() = %T, want *ValidationError", err)
			}
			if !reflect.DeepEqual(verr.Violations, tc.want) {
				t.Fatalf("violations = %#v, want %#v", verr.Violations, tc.want)
			}
		})
	}
}

func TestValidationErrorWrapped(t *testing.T) {
	err := Input{}.Validate()
	wrapped := errors.Join(errors.New("create payment"), err)
	if !errors.Is(wrapped, ErrInvalid) {
		t.Fatal("wrapped validation error lost ErrInvalid")
	}
	if errors.Is(err, ErrNotFound) {
		t.Fatal("validation error must not match ErrNotFound")
	}
}

func TestStatus(t *testing.T) {
	tests := []struct {
		s       Status
		final   bool
		wantStr string
	}{
		{StatusProcessing, false, "processing"},
		{StatusSucceeded, true, "succeeded"},
		{StatusDeclined, true, "declined"},
		{StatusFailed, true, "failed"},
		{StatusUnknown, false, "unknown"},
	}
	for _, tc := range tests {
		if string(tc.s) != tc.wantStr {
			t.Errorf("status %q, want %q", tc.s, tc.wantStr)
		}
		if tc.s.IsFinal() != tc.final {
			t.Errorf("%s.IsFinal() = %v, want %v", tc.s, tc.s.IsFinal(), tc.final)
		}
		if !tc.s.Valid() {
			t.Errorf("%s.Valid() = false", tc.s)
		}
	}
	if Status("pending").Valid() {
		t.Error(`Status("pending").Valid() = true`)
	}
}

func TestSentinelsDistinct(t *testing.T) {
	all := []error{ErrInvalid, ErrNotFound, ErrAlreadyFinal, ErrTryAgain}
	for i, a := range all {
		for j, b := range all {
			if i != j && errors.Is(a, b) {
				t.Errorf("%v matches %v", a, b)
			}
		}
	}
}
