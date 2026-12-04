//go:build ignore

// Read-only installed wire probe against explicitly prepared owned test files.
// Uses normal authenticated local MCP; never installs or mutates a controller.
package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/vanishs/boxweave/scripts/filelinkprobe"
)

type bearer struct{ token string }

func (b bearer) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return http.DefaultTransport.RoundTrip(r)
}

func main() {
	uuid := flag.String("box-id", "", "exact owned fixture Box UUID")
	root := flag.String("root", "", "fixture directory containing probe.txt and sub/second.txt")
	tokenPath := flag.String("token-file", "", "private CLI token output file")
	endpoint := flag.String("endpoint", "http://127.0.0.1:18650/mcp", "local installed MCP endpoint")
	flag.Parse()
	if len(*uuid) != 36 || *root == "" || *tokenPath == "" || *endpoint != "http://127.0.0.1:18650/mcp" {
		panic("exact owned fixture, private token file and loopback endpoint required")
	}
	raw, e := os.ReadFile(*tokenPath)
	if e != nil {
		panic(e)
	}
	var token string
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "token=") {
			token = strings.TrimSpace(strings.TrimPrefix(line, "token="))
		}
	}
	if token == "" {
		panic("token file missing token field")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	connect := func(version string) *mcp.ClientSession {
		c := mcp.NewClient(&mcp.Implementation{Name: "file-resource-optin-wire", Version: "1"}, nil)
		s, e := c.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: *endpoint, HTTPClient: &http.Client{Transport: bearer{token}}, DisableStandaloneSSE: true, MaxRetries: -1}, &mcp.ClientSessionOptions{ProtocolVersion: version})
		if e != nil {
			panic(e)
		}
		return s
	}
	modern := connect("2025-11-25")
	defer modern.Close()
	old := connect("2025-03-26")
	defer old.Close()
	if e = filelinkprobe.Check(ctx, modern, old, *uuid, *root); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
