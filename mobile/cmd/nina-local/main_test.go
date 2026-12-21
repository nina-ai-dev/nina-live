package main

import (
	"reflect"
	"testing"
)

// Her setup's restart keeps the port her first start picked (-web 127.0.0.1:0 resolved); its other arguments as given.
// CONTROL: no -web given, nothing added.
func TestHerRestartKeepsHerPort(t *testing.T) {
	for _, c := range []struct{ in, want []string }{
		{[]string{"nina-local", "-home", "/h", "-web", "127.0.0.1:0", "-grpc", "unix:/s"}, []string{"nina-local", "-home", "/h", "-web", "127.0.0.1:41241", "-grpc", "unix:/s"}},
		{[]string{"nina-local", "-web=127.0.0.1:0", "-home", "/h"}, []string{"nina-local", "-web=127.0.0.1:41241", "-home", "/h"}},
		{[]string{"nina-local", "-home", "/h"}, []string{"nina-local", "-home", "/h"}},
	} {
		in := append([]string(nil), c.in...)
		if got := withWeb(in, "127.0.0.1:41241"); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%v: %v, want %v", c.in, got, c.want)
		}
		if !reflect.DeepEqual(in, c.in) {
			t.Errorf("her own arguments changed: %v", in)
		}
	}
}
