package log

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// ToolArgsWords is a call's arguments as words for a model to read, never their JSON (revisor's narration-heldout.md:
// `Nina proposed music {"device":"music","intent":"something else"}` was told back as "Nina asked for something else
// music"): `intent "something else"` first, then each other argument by its name, in order; a device that only repeats
// the domain is left out, and so is an empty one. "" when nothing is left.
func ToolArgsWords(domain string, a map[string]any) string {
	keys := slices.Sorted(maps.Keys(a))
	if i := slices.Index(keys, "intent"); i > 0 {
		keys = append([]string{"intent"}, slices.Delete(keys, i, i+1)...)
	}
	var out []string
	for _, k := range keys {
		var v string
		switch x := a[k].(type) {
		case nil:
			continue
		case string:
			if x == "" || k == "device" && strings.EqualFold(x, domain) {
				continue
			}
			v = `"` + x + `"`
		case float64:
			v = strconv.FormatFloat(x, 'f', -1, 64)
		case bool:
			v = strconv.FormatBool(x)
		default:
			b, _ := json.Marshal(x)
			v = string(b)
		}
		out = append(out, strings.ReplaceAll(k, "_", " ")+" "+v)
	}
	return strings.Join(out, ", ")
}

// ToolProposal decodes the card call, including an attended card resolved by the host.
func ToolProposal(event map[string]any) (string, map[string]any) {
	name, _ := event["name"].(string)
	args, _ := event["args"].(map[string]any)
	if strings.HasPrefix(name, "home_") {
		return name, proposalArgs(args)
	}
	if name != "attended" {
		return "", nil
	}
	trace := verifiedToolTrace(event)
	target, _ := trace["target"].(string)
	if !strings.HasPrefix(target, "home_") {
		return name, proposalArgs(args)
	}
	slots, _ := args["slots"].(map[string]any)
	mapped := make(map[string]any, len(slots)+1)
	maps.Copy(mapped, slots)
	mapped["intent"] = args["intent"]
	delete(mapped, "evidence")
	delete(mapped, "also")
	return target, mapped
}

// Evidence fields are dialogue-gate input. The device parameters describe the proposal.
func proposalArgs(args map[string]any) map[string]any {
	params := maps.Clone(args)
	delete(params, "evidence")
	delete(params, "also")
	return params
}

func verifiedToolTrace(event map[string]any) map[string]any {
	trace, _ := event["trace"].(map[string]any)
	if call, _ := trace["call"].(string); call == "" {
		return nil
	}
	return trace
}

func ToolSourceWords(event map[string]any) string {
	words, _ := verifiedToolTrace(event)["words"].(string)
	return words
}

// ToolTraceText describes provenance stored by the transport alongside a tool proposal.
// Historical entries without a call identifier have no verified source link.
func ToolTraceText(event map[string]any, local bool) string {
	trace := verifiedToolTrace(event)
	var text strings.Builder
	if words := ToolSourceWords(event); words != "" {
		if local {
			fmt.Fprintf(&text, " The person's words were %q.", words)
		} else {
			text.WriteString(" Original turn recorded.")
		}
	}
	verdicts, _ := trace["verdicts"].([]any)
	for _, entry := range verdicts {
		verdict, _ := entry.(map[string]any)
		outcome, _ := verdict["outcome"].(string)
		switch outcome {
		case "committed", "clarify", "rejected", "duplicate":
		default:
			continue
		}
		mode := "shadow"
		if enforced, _ := verdict["enforced"].(bool); enforced {
			mode = "enforced"
		}
		fmt.Fprintf(&text, " Gate verdict %q (%s)", outcome, mode)
		if reason, _ := verdict["reason"].(string); local && reason != "" {
			fmt.Fprintf(&text, " for %q", reason)
		}
		text.WriteByte('.')
	}
	return text.String()
}
