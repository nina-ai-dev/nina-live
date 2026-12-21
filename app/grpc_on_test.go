//go:build grpc

package app

import "testing"

// A build with gRPC given -grpc at her start: her panel's addresses resolve as ever.
func TestResolvePanelTakesGrpcWithTheTag(t *testing.T) {
	c := &Config{Panel: PanelAt{Web: "127.0.0.1:0", Grpc: "unix:/run/x.sock"}}
	if err := c.ResolvePanel(); err != nil || c.Panel.Grpc != "unix:/run/x.sock" {
		t.Fatalf("-grpc with the tag: %v %+v", err, c.Panel)
	}
}
