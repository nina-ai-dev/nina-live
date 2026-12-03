// gate-replay runs the dialogue gate over a log's dialogue stream and prints counts only:
// how its verdicts would have fallen on the turns and tool calls she had (a shadow week's
// review, or the time before the gate). The log is private: nothing of its words is printed.
//
//	gate-replay [-quoted] nina.db
//
// -quoted: the calls before the gate carry no evidence; with -quoted each is given its turn's
// whole words as its quote, so the counts show the turn, referent and once checks alone.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/nina-ai-dev/nina-live/dialoguegate"
	nlog "github.com/nina-ai-dev/nina-live/log"
)

func main() {
	quoted := flag.Bool("quoted", false, "give each call its turn's words as evidence")
	flag.Parse()
	if flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: gate-replay [-quoted] nina.db")
		os.Exit(2)
	}
	L, err := nlog.Open(flag.Arg(0))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer L.Close()
	count := map[string]int{}
	g := dialoguegate.New(true, func(kind, _ string, d any) {
		if kind == "verdict" {
			m := d.(map[string]any)
			count[fmt.Sprintf("%-9s %-28s %s", m["outcome"], m["reason"], m["tool"])]++
		}
	})
	g.Wait = 1
	g.Observations = map[string]bool{"home_persona MOMENT": true, "home_temperament MOMENT": true}
	var words string
	calls := 0
	ctx := context.Background()
	noop := func(context.Context, map[string]any) map[string]any { return map[string]any{"status": "done"} }
	err = L.Read(ctx, 0, func(e nlog.Event) error {
		var m map[string]any
		if json.Unmarshal(e.Data, &m) != nil {
			return nil
		}
		m["ev"] = e.Kind
		switch e.Kind {
		case "turn":
			g.Observe(m)
			words, _ = m["text"].(string)
		case "sleep":
			g.Observe(m)
		case "tool":
			name, _ := m["name"].(string)
			if !asks(name) {
				return nil
			}
			args, _ := m["args"].(map[string]any)
			a := map[string]any{}
			for k, v := range args {
				a[k] = v
			}
			if *quoted {
				a["evidence"] = words
			}
			calls++
			g.Wrap(name, noop)(ctx, a)
		}
		return nil
	}, "dialog")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	var keys []string
	for k := range count {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	fmt.Printf("asking calls: %d\n", calls)
	for _, k := range keys {
		fmt.Printf("%5d  %s\n", count[k], k)
	}
}

func asks(name string) bool {
	return name == "attended" || name == "delegate" || strings.HasPrefix(name, "home_")
}
