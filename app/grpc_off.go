//go:build !grpc

package app

// grpcBuilt: this build serves her panel over HTTP alone (built without -tags grpc)
const grpcBuilt = false
