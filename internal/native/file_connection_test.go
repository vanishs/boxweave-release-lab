package native

import (
	"context"
	"errors"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestP1BoundedGuestFileUpgrade(t *testing.T) {
	for _, mode := range []string{"success", "cancel", "upgrade-error", "dial-error", "pre-cancel"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			a, b := net.Pipe()
			defer a.Close()
			defer b.Close()
			sentinel := errors.New("fixture failure")
			original := &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) {
				t.Fatal("original non-context-aware dial must not be used")
				return nil, sentinel
			}}
			h := &http.Client{Transport: original}
			dials := 0
			dial := func(got context.Context, _, _ string) (net.Conn, error) {
				dials++
				if got != ctx {
					t.Fatal("SDK background context escaped session")
				}
				if mode == "dial-error" {
					return a, sentinel
				}
				return a, nil
			}
			if mode == "pre-cancel" {
				cancel()
			}
			conn, cleanup, err := boundedGuestFileUpgrade(ctx, h, dial, func() (net.Conn, error) {
				c, e := h.Transport.(*http.Transport).DialContext(context.Background(), "tcp", "fixture")
				if e != nil {
					return nil, e
				}
				switch mode {
				case "cancel":
					_ = c.SetReadDeadline(time.Now().Add(time.Second))
					cancel()
					_, e = c.Read(make([]byte, 1))
					if e == nil {
						t.Fatal("cancelled upgrade returned data")
					}
					if n, ok := e.(net.Error); ok && n.Timeout() {
						t.Fatal("upgrade was not promptly closed")
					}
					return nil, e
				case "upgrade-error":
					return nil, sentinel
				default:
					return c, nil
				}
			})
			if h.Transport != original {
				t.Fatal("SDK transport not restored")
			}
			if mode == "success" {
				if err != nil || conn != a || cleanup == nil {
					t.Fatalf("unexpected upgrade result: %v %v", conn, err)
				}
				cleanup()
				cleanup()
			} else {
				want := sentinel
				if mode == "cancel" || mode == "pre-cancel" {
					want = context.Canceled
				}
				if conn != nil || cleanup != nil || !errors.Is(err, want) {
					t.Fatalf("unexpected failure: %v %v", conn, err)
				}
			}
			if mode == "pre-cancel" {
				if dials != 0 {
					t.Fatal("cancelled request dialled")
				}
				return
			}
			if dials != 1 {
				t.Fatalf("dials=%d", dials)
			}
			_ = b.SetReadDeadline(time.Now().Add(time.Second))
			if _, err := b.Read(make([]byte, 1)); err == nil {
				t.Fatal("connection leaked")
			} else if n, ok := err.(net.Error); ok && n.Timeout() {
				t.Fatal("connection remained open")
			}
		})
	}
}
