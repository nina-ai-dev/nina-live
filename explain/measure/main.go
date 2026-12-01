// Command measure is the narration's Part A measurement (s-968cccb5, 2026-12-01): "why did you do that?" on
// fixed fixtures, the explainer of this checkout against an event log cut at the end of each case, with the
// rules as the running Nina gives them (her image's sidecars, rendered as metishome Service.Script does).
//
//	measure -cases cases.json -image <catalog>/domains/build/home.image.v-… -out dir [-model openai/gpt-oss-20b] [-n 1]
//
// Without -model it builds the prompts only (no call). With -model each prompt goes to OpenRouter, streamed:
// the time to the first token and to the last, the tokens the provider counted, and the answer.
// -aged N also measures the trace read on a copy of each case's log with N older rows put before it.
package main

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/nina-ai-dev/nina-live/explain"
	nlog "github.com/nina-ai-dev/nina-live/log"
)

type Case struct {
	Name     string  `json:"name"`
	DB       string  `json:"db"`       // the log, cut at the case's end
	Now      float64 `json:"now"`      // when the question is asked (world time)
	Question string  `json:"question"` // the person's words
	Expect   string  `json:"expect"`   // the cause a right answer names (checked by hand)
}

type Result struct {
	Case        string  `json:"case"`
	Run         int     `json:"run"`
	TraceMS     float64 `json:"trace_ms"`
	AgedTraceMS float64 `json:"aged_trace_ms,omitempty"`
	AgedRows    int     `json:"aged_rows,omitempty"`
	SystemChars int     `json:"system_chars"`
	PromptChars int     `json:"prompt_chars"`
	Rules       int     `json:"rules"` // rule entries in the prompt
	Model       string  `json:"model,omitempty"`
	FirstMS     float64 `json:"first_token_ms,omitempty"`
	LastMS      float64 `json:"last_token_ms,omitempty"`
	PromptTok   int     `json:"prompt_tokens,omitempty"`
	OutTok      int     `json:"completion_tokens,omitempty"`
	Answer      string  `json:"answer,omitempty"`
	Err         string  `json:"error,omitempty"`
}

func main() {
	cases := flag.String("cases", "", "the cases (json)")
	image := flag.String("image", "", "the home's image directory (members/<d>/sidecar.json)")
	root := flag.String("root", "", "the catalog (sources, when a domain has no sidecar)")
	persona := flag.String("persona", "", "Nina's persona file (as nina.yaml's persona:)")
	out := flag.String("out", "", "where the prompts and results go")
	model := flag.String("model", "", "OpenRouter model (none: prompts only)")
	keyFile := flag.String("key", os.ExpandEnv("$HOME/.config/nina/openrouter.env"), "OpenRouter key file")
	n := flag.Int("n", 1, "runs per case")
	aged := flag.Int("aged", 0, "older rows put before each case's log for the aged trace read (0: none)")
	flag.Parse()
	var cs []Case
	b, err := os.ReadFile(*cases)
	must(err)
	must(json.Unmarshal(b, &cs))
	os.MkdirAll(*out, 0o755)
	per := ""
	if *persona != "" {
		p, err := os.ReadFile(*persona)
		must(err)
		per = string(p)
	}
	key := ""
	if *model != "" {
		key = readKey(*keyFile)
	}
	var all []Result
	for _, c := range cs {
		for run := 1; run <= *n; run++ {
			r := one(c, run, *image, *root, per, *model, key, *out)
			if *aged > 0 && run == 1 {
				r.AgedRows = *aged
				r.AgedTraceMS = agedTrace(c, *aged, *out)
			}
			all = append(all, r)
			fmt.Printf("%-8s run %d  trace %6.1f ms  aged %7.1f ms  prompt %6d+%d chars  rules %3d  tok %5d/%4d  first %6.0f ms  last %6.0f ms  %s\n",
				c.Name, run, r.TraceMS, r.AgedTraceMS, r.PromptChars, r.SystemChars, r.Rules, r.PromptTok, r.OutTok, r.FirstMS, r.LastMS, r.Err)
		}
	}
	b, _ = json.MarshalIndent(all, "", " ")
	must(os.WriteFile(filepath.Join(*out, "results.json"), b, 0o644))
}

func one(c Case, run int, image, root, persona, model, key, out string) Result {
	L, err := nlog.Open(c.DB)
	must(err)
	defer L.Close()
	res := Result{Case: c.Name, Run: run, Model: model}
	var sys, prompt string
	x := &explain.Explainer{Log: L, Root: root, Persona: persona, Rules: sidecarRules(image),
		Now: func() float64 { return c.Now }}
	x.Ask = func(ctx context.Context, s, p string) (string, error) {
		sys, prompt = s, p
		if model == "" {
			return "(no model)", nil
		}
		ans, first, last, pt, ot, err := stream(ctx, key, model, s, p)
		res.FirstMS, res.LastMS, res.PromptTok, res.OutTok = first, last, pt, ot
		return ans, err
	}
	// the trace read alone, as Why does it first (its own timing, the same call)
	t0 := time.Now()
	if _, _, err := x.Trace(context.Background(), c.Now-15*60); err != nil {
		res.Err = err.Error()
	}
	res.TraceMS = ms(time.Since(t0))
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	ans, err := x.Why(ctx, c.Question)
	res.Answer = ans
	if err != nil {
		res.Err = err.Error()
	}
	res.SystemChars, res.PromptChars = len(sys), len(prompt)
	res.Rules = countRules(prompt)
	os.WriteFile(filepath.Join(out, fmt.Sprintf("%s.prompt.txt", c.Name)), []byte("# SYSTEM\n"+sys+"\n\n# USER\n"+prompt), 0o644)
	return res
}

// countRules: the rule entries in a prompt (the image's "- move …" lines, or the sources' "- name: …").
func countRules(p string) int {
	n := 0
	for _, l := range strings.Split(p, "\n") {
		if strings.HasPrefix(l, "- move ") || (strings.HasPrefix(l, "- ") && strings.Contains(l, ": \"") && strings.Contains(l, " — ")) {
			n++
		}
	}
	return n
}

// agedTrace: the trace read on a copy of the case's log with n older world rows before it (a log that has
// run for days: what Read(0) walks today).
func agedTrace(c Case, n int, out string) float64 {
	dst := filepath.Join(out, c.Name+".aged.db")
	os.Remove(dst)
	src, err := sql.Open("sqlite", c.DB)
	must(err)
	_, err = src.Exec(`VACUUM INTO ?`, dst)
	must(err)
	src.Close()
	db, err := sql.Open("sqlite", dst)
	must(err)
	var minAt float64
	must(db.QueryRow(`SELECT MIN(at) FROM events`).Scan(&minAt))
	// the case's rows move up by n (through negatives: the key stays unique), the older rows take 1..n
	_, err = db.Exec(`UPDATE events SET seq = -seq`)
	must(err)
	_, err = db.Exec(`UPDATE events SET seq = -seq + ?`, n)
	must(err)
	tx, err := db.Begin()
	must(err)
	st, err := tx.Prepare(`INSERT INTO events (seq, at, stream, kind, key, cause, data, v) VALUES (?, ?, ?, ?, '', '', ?, 1)`)
	must(err)
	// older rows, below the case's first seq: the mix of a running home (mostly world settles and states;
	// some reasoning, ticks and dialog), one per 0.2 s of world time before the case
	streams := []string{"world", "world", "world", "world", "reasoning", "tick", "dialog", "view"}
	for i := 0; i < n; i++ {
		s := streams[i%len(streams)]
		_, err := st.Exec(int64(i)+1, minAt-float64(n-i)*0.2, s, "old",
			`{"line":"lights noticed: an older line of the log, long before the question.","text":"older"}`)
		must(err)
	}
	must(tx.Commit())
	db.Close()
	L, err := nlog.Open(dst)
	must(err)
	defer L.Close()
	x := &explain.Explainer{Log: L, Now: func() float64 { return c.Now }}
	best := 0.0
	for i := 0; i < 3; i++ { // the best of three: the read, not the page cache's first fill
		t0 := time.Now()
		x.Trace(context.Background(), c.Now-15*60)
		if d := ms(time.Since(t0)); i == 0 || d < best {
			best = d
		}
	}
	return best
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

func readKey(path string) string {
	b, err := os.ReadFile(path)
	must(err)
	for _, l := range strings.Split(string(b), "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(l), "="); ok && strings.Contains(k, "OPENROUTER") {
			return strings.Trim(v, `"' `)
		}
	}
	return strings.TrimSpace(string(b))
}

// stream: one chat completion on OpenRouter, streamed: the answer, the time to its first token and to its
// last, and the tokens the provider counted.
func stream(ctx context.Context, key, model, sys, prompt string) (string, float64, float64, int, int, error) {
	body, _ := json.Marshal(map[string]any{"model": model, "stream": true, "stream_options": map[string]any{"include_usage": true},
		"messages": []map[string]string{{"role": "system", "content": sys}, {"role": "user", "content": prompt}}})
	req, _ := http.NewRequestWithContext(ctx, "POST", "https://openrouter.ai/api/v1/chat/completions", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	t0 := time.Now()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", 0, 0, 0, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(resp.Body)
		return "", 0, 0, 0, 0, fmt.Errorf("%s: %.300s", resp.Status, b)
	}
	var out strings.Builder
	var first, last float64
	var pt, ot int
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		l := sc.Text()
		if !strings.HasPrefix(l, "data: ") || l == "data: [DONE]" {
			continue
		}
		var ch struct {
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
			Usage *struct {
				Prompt     int `json:"prompt_tokens"`
				Completion int `json:"completion_tokens"`
			} `json:"usage"`
		}
		if json.Unmarshal([]byte(l[6:]), &ch) != nil {
			continue
		}
		for _, c := range ch.Choices {
			if c.Delta.Content != "" {
				if first == 0 {
					first = ms(time.Since(t0))
				}
				last = ms(time.Since(t0))
				out.WriteString(c.Delta.Content)
			}
		}
		if ch.Usage != nil {
			pt, ot = ch.Usage.Prompt, ch.Usage.Completion
		}
	}
	return out.String(), first, last, pt, ot, sc.Err()
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "measure:", err)
		os.Exit(1)
	}
}
