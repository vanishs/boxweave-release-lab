package native

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	incus "github.com/lxc/incus/v7/client"
)

// This is a synthetic Unix listener in a temporary directory, not Incus
// or a test of any real Project/permission/storage policy.
func TestP1SDKGuestFileUpgrade(t *testing.T) {
	for _, mode := range []string{"success", "cancel", "refused"} {
		t.Run(mode, func(t *testing.T) {
			socket := filepath.Join(t.TempDir(), "fixture.sock")
			listener, err := net.Listen("unix", socket)
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			serverResult := make(chan error, 1)
			go func() {
				conn, err := listener.Accept()
				if err != nil {
					serverResult <- err
					return
				}
				defer conn.Close()
				_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
				req, err := http.ReadRequest(bufio.NewReader(conn))
				if err != nil {
					serverResult <- err
					return
				}
				defer req.Body.Close()
				if req.Method != "GET" || req.URL.Path != "/1.0/instances/fixture/sftp" ||
					req.URL.Query().Get("project") != "fixture-project" || req.Header.Get("Upgrade") != "sftp" {
					serverResult <- fmt.Errorf("unexpected SDK request: %s %s", req.Method, req.URL)
					return
				}
				switch mode {
				case "success":
					_, err = fmt.Fprint(conn, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: sftp\r\n\r\n")
				case "refused":
					_, err = fmt.Fprint(conn, "HTTP/1.1 403 Forbidden\r\nContent-Length: 0\r\n\r\n")
				case "cancel":
					cancel()
				}
				if err == nil {
					_, err = conn.Read(make([]byte, 1))
					if err == nil {
						err = errors.New("unexpected data")
					} else if n, ok := err.(net.Error); !ok || !n.Timeout() {
						err = nil // peer closed, not a timeout
					}
				}
				serverResult <- err
			}()
			base, err := incus.ConnectIncusUnixWithContext(ctx, socket, &incus.ConnectionArgs{SkipGetServer: true})
			if err != nil {
				t.Fatal(err)
			}
			c := base.UseProject("fixture-project")
			for _, target := range [][2]string{{socket, "wrong-project"}, {socket + ".other", "fixture-project"}} {
				conn, cleanup, err := openBoundedGuestFileConn(ctx, c, "fixture", target[0], target[1])
				if conn != nil || cleanup != nil || !errors.Is(err, ErrNotOwned) {
					t.Fatalf("mismatched SDK scope was not rejected: %v", err)
				}
			}
			conn, cleanup, err := openBoundedGuestFileConn(ctx, c, "fixture", socket, "fixture-project")
			if mode == "success" {
				if err != nil || conn == nil || cleanup == nil {
					t.Fatalf("SDK upgrade failed: %v", err)
				}
				cleanup()
			} else if conn != nil || cleanup != nil || err == nil || (mode == "cancel" && !errors.Is(err, context.Canceled)) {
				t.Fatalf("unexpected SDK upgrade disposition: %v", err)
			}
			select {
			case err := <-serverResult:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("synthetic server did not observe connection close")
			}
		})
	}
}
