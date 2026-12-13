package core

// A class her rules do not compile, judged as one they do (nina-narratives ontology3: the united vocabulary, about
// 5,000 classes; her image compiles a cut of 80). A plugin's adapter may name any class of the vocabulary (a
// luminaire, a ceiling fan, a bus stop): the ontology's table classes/above.tsv (derived there by
// ontology3/tools/cut.py, checked by ontology/providers.py) says for each the class of hers it is judged as: what a
// thing of the kind serves (a luminaire: lighting, so to set a luminaire is to set lighting), else the nearest class
// of hers above it (a bus stop: stop). Her rules are asked with that class; the plugin's own word stays in her log.
// The table is read once, and only when a class that is not hers is first met (a home whose plugins name her classes
// never reads it: Pocket's memory).

import (
	"os"
	"path/filepath"
	"strings"
)

// classOf: the class her rules know for this one: itself when it is hers (or nothing says otherwise), else what the
// vocabulary's table judges it as.
func (k *Core) classOf(class string) string {
	if class == "" {
		return class
	}
	if g := k.gate; g != nil {
		if _, under := g.L.T.Above[class]; under || g.L.T.Classes[class] {
			return class // hers
		}
	}
	k.judgedOnce.Do(func() { k.judged = readJudged(ontologyOf(k.Cfg)) })
	if j, ok := k.judged[class]; ok {
		return j
	}
	return class
}

// readJudged reads classes/above.tsv: one class a line, the nearest classes of hers above it, the classes of hers it
// serves (tab-separated, each a space-separated list). Judged as what it serves, else as what is above it, when that
// is one class; a line that names several is left out (nothing says which: providers.py refuses such an adapter).
func readJudged(ontology string) map[string]string {
	out := map[string]string{}
	if ontology == "" {
		return out
	}
	b, err := os.ReadFile(filepath.Join(ontology, "classes", "above.tsv"))
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Split(line, "\t")
		if len(f) < 2 || f[0] == "" {
			continue
		}
		for _, col := range []int{2, 1} { // what it serves first
			if col >= len(f) {
				continue
			}
			if row := strings.Fields(f[col]); len(row) > 0 {
				if len(row) == 1 {
					out[f[0]] = row[0]
				}
				break
			}
		}
	}
	return out
}
