package wasmplug

// Sign-ins Nina holds (ABI.md: token): a plugin that calls an OAuth service (Google's APIs, Google's MCP servers) asks
// her for an access token by the sign-in's name; the refresh token, the OAuth client's secret and a phone's own
// sign-in (Google Play services) stay in Nina (app: her sign-in stores), and the module never sees them, nor can it
// read their files. A module asks only for the sign-ins its plugin.yaml names (module: signin: [google]: the person
// installs it knowing), and for those data_get refuses the file (NAME-token.json): a module released before this
// facility names none and reads its own file as it did (google-services ≤ 0.7.0), until the process path's retirement
// (docs/design/plugin-unification.md). Nina refreshes the access token when it nears its end; `NAME renew` asks for a
// new one at once (the service refused the last one); `NAME project` the project its calls count on (Google's
// x-goog-user-project: the person's own, her setup's tasks project; nothing when none is known).

import (
	"context"
	"slices"
	"strings"

	"github.com/tetratelabs/wazero/api"
)

// tokenOpts: what may follow a sign-in's name
var tokenOpts = map[string]bool{"": true, "renew": true, "project": true, "models": true}

// token(name, out) → n: an access token of the sign-in name ("google"), or why not ("not signed in to Google", "…
// needs you to sign in again"): her words, never a secret.
func (p *Plugin) fToken(ctx context.Context, m api.Module, st []uint64) {
	outP, outCap := st[2], st[3]
	spec := strings.TrimSpace(string(view(m, st[0], st[1])))
	name, opt, _ := strings.Cut(spec, " ")
	if name == "" || !tokenOpts[opt] {
		i32res(st, refuse(m, outP, outCap, "token: NAME, NAME renew, NAME project or NAME models"))
		return
	}
	if p.c.Token == nil {
		i32res(st, refuse(m, outP, outCap, "token: Nina holds no sign-in for plugins here"))
		return
	}
	if !slices.Contains(p.c.SignIns, name) {
		i32res(st, refuse(m, outP, outCap, "token: its plugin.yaml names no sign-in "+name+" (module: signin: ["+name+"])"))
		return
	}
	if opt == "models" { // its models in order, comma-separated: no secret, 0 bytes when none is known
		ms := ""
		if p.c.Models != nil {
			ms = p.c.Models(name)
		}
		i32res(st, give(m, outP, outCap, []byte(ms)))
		return
	}
	if opt == "project" { // the project its calls count on: no secret, 0 bytes when none is known
		project := ""
		if p.c.Project != nil {
			project = p.c.Project(name)
		}
		i32res(st, give(m, outP, outCap, []byte(project)))
		return
	}
	tok, err := p.c.Token(ctx, name, opt == "renew")
	if err != nil {
		i32res(st, refuse(m, outP, outCap, "token: "+err.Error()))
		return
	}
	i32res(st, give(m, outP, outCap, []byte(tok)))
}
