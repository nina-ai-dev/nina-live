package world

import (
	"context"
	"path/filepath"
	"testing"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"

	nlog "github.com/nina-ai-dev/nina-live/log"
)

// A log written before her world took its domain from the product (nina-split 2c) opens as the same configuration:
// the genesis of the same map, members and parameters hashes as it did (52d72b3b057e89eb: af6f446's world, for
// cfg("golden")), so a start after the update writes no new genesis and keeps its snapshot.
func TestTheGenesisHashIsTheOneWrittenBeforeTheDomainWasTheProducts(t *testing.T) {
	open := func(c Config) string {
		l, err := nlog.Open(filepath.Join(t.TempDir(), "n.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		w, _, err := Open(context.Background(), l, c)
		if err != nil {
			t.Fatal(err)
		}
		return w.genesis
	}
	if g := open(cfg("golden")); g != "52d72b3b057e89eb" {
		t.Fatalf("the genesis: %s, before %s", g, "52d72b3b057e89eb")
	}
	// CONTROL: other parameters are another configuration
	c := cfg("golden")
	p := semhome.DefaultParams
	p.Grace *= 2
	c.Params = p
	if g := open(c); g == "52d72b3b057e89eb" {
		t.Fatal("the parameters are not in the genesis")
	}
}
