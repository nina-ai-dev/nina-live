//go:build !grpc

package app

import (
	"strings"
	"testing"
)

// A build without gRPC given -grpc at her start refuses to start, and says why (her Qt app shows her last words).
// CONTROL: the same build with no -grpc starts.
func TestResolvePanelRefusesGrpcWithoutTheTag(t *testing.T) {
	err := (&Config{Panel: PanelAt{Web: "127.0.0.1:0", Grpc: "unix:/run/x.sock"}}).ResolvePanel()
	if err == nil || !strings.Contains(err.Error(), "-tags grpc") {
		t.Fatalf("-grpc without the tag: %v", err)
	}
	if err := (&Config{Panel: PanelAt{Web: "127.0.0.1:0"}}).ResolvePanel(); err != nil {
		t.Fatalf("CONTROL: no -grpc: %v", err)
	}
}
