package mockprovider

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Review R11: a charge request held in hang mode must not keep the server
// from shutting down; Serve returns nil promptly once ctx is cancelled.
func TestServeReleasesHungRequestOnShutdown(t *testing.T) {
	ln, err := new(net.ListenConfig).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	st := NewState(ModeHang, time.Now)
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- Serve(ctx, ln, NewRouter(st, nil), 5*time.Second) }()

	id := uuid.New()
	body := []byte(`{"payment_id":"` + id.String() + `","amount":10,"currency":"UAH"}`)
	reqDone := make(chan struct{})
	var status int // 0 = no response, as hang mode promises (review N8)
	go func() {
		defer close(reqDone)
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, "http://"+ln.Addr().String()+"/v1/charges", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			status = resp.StatusCode
			_ = resp.Body.Close()
		}
	}()
	deadline := time.Now().Add(2 * time.Second)
	for len(st.Record(id).Attempts) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the hung request never reached the handler")
		}
		time.Sleep(5 * time.Millisecond)
	}

	start := time.Now()
	cancel()
	select {
	case err := <-served:
		if err != nil {
			t.Fatalf("Serve = %v, want nil", err)
		}
		if d := time.Since(start); d > time.Second {
			t.Fatalf("shutdown took %v with a hung request open, want < 1s", d)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Serve did not return within 3s of cancel while a request hung")
	}
	<-reqDone
	if status != 0 {
		t.Fatalf("released hung request was answered %d; hang mode must never reply", status)
	}
}
