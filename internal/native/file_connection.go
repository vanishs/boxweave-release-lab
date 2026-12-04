package native

import (
	"context"
	"io"
	"net"
	"net/http"

	incus "github.com/lxc/incus/v7/client"
)

// The SDK's raw upgrade invokes the transport dialer with Background and
// may return an HTTP upgrade error without closing the opened connection.
// Bind only this private, already-confined SDK handle's dial to the request
// lifetime. Preserve its original destination and official SFTP endpoint.
func openBoundedGuestFileConn(ctx context.Context, c incus.InstanceServer, name, socket, project string) (net.Conn, func(), error) {
	info, err := c.GetConnectionInfo()
	if err != nil {
		return nil, nil, err
	}
	if info == nil || socket == "" || project == "" || info.SocketPath != socket || info.Project != project {
		return nil, nil, ErrNotOwned
	}
	h, err := c.GetHTTPClient()
	if err != nil {
		return nil, nil, err
	}
	// Use the SDK's verified configured Unix path, not a new endpoint.
	// Its default Unix dialer ignores context; the standard context-aware
	// dialer fixes only connection lifetime, not routing or authorization.
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", info.SocketPath)
	}
	return boundedGuestFileUpgrade(ctx, h, dial, func() (net.Conn, error) {
		return c.GetInstanceFileSFTPConn(name)
	})
}

// The original transport is restored before any further SDK use. The
// caller supplies the context-aware dial for the same SDK socket. The
// upgrade and subsequent I/O are cancellable as soon as that dial returns.
func boundedGuestFileUpgrade(ctx context.Context, h *http.Client, dial func(context.Context, string, string) (net.Conn, error), upgrade func() (net.Conn, error)) (net.Conn, func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if h == nil || dial == nil || upgrade == nil {
		return nil, nil, ErrNativeUnsupported
	}
	original, ok := h.Transport.(*http.Transport)
	if !ok || original.DialContext == nil || original.TLSClientConfig != nil {
		return nil, nil, ErrNativeUnsupported
	}
	temporary := original.Clone()
	var opened net.Conn
	var cleanup func()
	temporary.DialContext = func(_ context.Context, network, addr string) (net.Conn, error) {
		if opened != nil {
			return nil, ErrUnverified
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		conn, err := dial(ctx, network, addr)
		if err != nil {
			if conn != nil {
				_ = conn.Close()
			}
			return nil, err
		}
		if conn == nil {
			return nil, io.ErrUnexpectedEOF
		}
		opened = conn
		cleanup = watchGuestFileConnection(ctx, conn)
		if err := ctx.Err(); err != nil {
			cleanup()
			return nil, err
		}
		return conn, nil
	}
	h.Transport = temporary
	defer func() {
		h.Transport = original
		temporary.CloseIdleConnections()
	}()
	conn, err := upgrade()
	if err != nil || ctx.Err() != nil || opened == nil || conn != opened {
		if cleanup != nil {
			cleanup()
		}
		if conn != nil && conn != opened {
			_ = conn.Close()
		}
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		if err != nil {
			return nil, nil, err
		}
		return nil, nil, ErrUnverified
	}
	return conn, cleanup, nil
}
