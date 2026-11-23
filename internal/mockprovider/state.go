package mockprovider

import (
	"sync"
	"time"

	"github.com/google/uuid"
)

// Mode is the mock's behaviour for the next charge request (ADR-0007).
type Mode string

// Behaviour modes.
const (
	// ModeNotify accepts (charging the first time only) and has the success
	// notification sent within 1 s.
	ModeNotify Mode = "notify"
	// ModeSilent accepts like notify but never sends a notification.
	ModeSilent Mode = "silent"
	// ModeUnavailable answers 503 without a body and charges nothing.
	ModeUnavailable Mode = "unavailable"
	// ModeDrop closes the connection without a reply and charges nothing.
	ModeDrop Mode = "drop"
	// ModeHang charges (first time only) but never replies; the acceptance
	// is remembered and returned to the next accepting request.
	ModeHang Mode = "hang"
)

// ParseMode returns the Mode named s, or false for an unknown name.
func ParseMode(s string) (Mode, bool) {
	switch m := Mode(s); m {
	case ModeNotify, ModeSilent, ModeUnavailable, ModeDrop, ModeHang:
		return m, true
	default:
		return "", false
	}
}

// Attempt is one charge request as the mock saw it.
type Attempt struct {
	ArrivedAt time.Time
	Mode      Mode
}

// Record is everything the mock knows about one payment id.
type Record struct {
	PaymentID          uuid.UUID
	ChargeCount        int
	ProviderReference  string // "" until charged
	Attempts           []Attempt
	NotificationSentAt time.Time // zero until sent
	notificationClaim  bool
}

// State is the mock's in-memory state: the current mode and a record per
// payment id. It is lost when the process restarts (ADR-0001). Safe for
// concurrent use.
type State struct {
	mu      sync.Mutex
	mode    Mode
	now     func() time.Time
	records map[uuid.UUID]*Record
}

// NewState returns an empty state starting in mode; now is the mock clock.
func NewState(mode Mode, now func() time.Time) *State {
	return &State{mode: mode, now: now, records: make(map[uuid.UUID]*Record)}
}

// Mode returns the current mode.
func (s *State) Mode() Mode {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mode
}

// SetMode switches the mode for the next charge request.
func (s *State) SetMode(m Mode) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mode = m
}

// recordAttempt records a delivery attempt for id under the current mode
// and returns that mode.
func (s *State) recordAttempt(id uuid.UUID) Mode {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.recordLocked(id)
	r.Attempts = append(r.Attempts, Attempt{ArrivedAt: s.now(), Mode: s.mode})
	return s.mode
}

// charge takes the money for id the first time only and returns the
// provider reference every answer for id carries.
func (s *State) charge(id uuid.UUID) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.recordLocked(id)
	if r.ChargeCount == 0 {
		r.ChargeCount = 1
		r.ProviderReference = "prov-" + uuid.NewString()
	}
	return r.ProviderReference
}

// ClaimNotification reports whether the caller is the first to send the
// success notification for id; every later call returns false.
func (s *State) ClaimNotification(id uuid.UUID) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.recordLocked(id)
	if r.notificationClaim {
		return false
	}
	r.notificationClaim = true
	return true
}

// RecordNotificationSent stores when the success notification for id was sent.
func (s *State) RecordNotificationSent(id uuid.UUID, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recordLocked(id).NotificationSentAt = at
}

// Now returns the mock clock's current time.
func (s *State) Now() time.Time { return s.now() }

// Record returns a copy of what the mock saw for id (a zero record for an
// id it never saw).
func (s *State) Record(id uuid.UUID) Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.records[id]
	if !ok {
		return Record{PaymentID: id}
	}
	cp := *r
	cp.Attempts = append([]Attempt(nil), r.Attempts...)
	return cp
}

func (s *State) recordLocked(id uuid.UUID) *Record {
	r, ok := s.records[id]
	if !ok {
		r = &Record{PaymentID: id}
		s.records[id] = r
	}
	return r
}
