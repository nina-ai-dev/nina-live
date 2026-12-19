// nina-plugin: Nina's plugins from marketplaces, as Claude Code's /plugin (market/ says how they are kept).
//
//	nina-plugin marketplace add <owner/repo | git URL | path>   add a marketplace (the official one is known)
//	nina-plugin marketplace list | update [name] | remove <name>
//	nina-plugin list [-a]                    the plugins installed (-a: and every one the marketplaces list)
//	nina-plugin install <name>[@<marketplace>]
//	nina-plugin uninstall <name>
//	nina-plugin update [name]                fetch the marketplaces again and reinstall at their listed commits
//	nina-plugin ontology DIR                 the ontology digest of each built image under DIR (a listing's versions name it)
//
// An installed plugin is loaded at her next start (beside the deployment's own, nina.yaml plugins:).
package main

import (
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/nina-ai-dev/nina-live/market"
)

func main() {
	root := flag.String("root", "", "the plugins' state (default ~/.local/share/nina/plugins)")
	catalog := flag.String("catalog", "", "her catalog (nina.yaml home.root): its image's ontology picks a plugin's listed version, as her own store does")
	ontology := flag.String("ontology", "", "her ontology's digest (nina-plugin ontology DIR), in place of -catalog")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: nina-plugin [-root DIR] [-catalog DIR | -ontology DIGEST] marketplace add|list|update|remove … | list [-a] | install NAME[@MARKET] | uninstall NAME | update [NAME] | ontology DIR")
	}
	flag.Parse()
	s := market.Default()
	if *root != "" {
		s.Root = *root
	}
	s.Ontology = *ontology
	if *catalog != "" && s.Ontology == "" { // without one, a plugin whose listing has versions has none for her
		dirs := market.ImageDirs(*catalog)
		if len(dirs) == 0 {
			fmt.Fprintf(os.Stderr, "nina-plugin: -catalog %s: no built image (domains/build/*.image.v-*)\n", *catalog)
			os.Exit(1)
		}
		keys, err := market.OntologyKeys(dirs[0])
		if err != nil || len(keys) == 0 {
			fmt.Fprintf(os.Stderr, "nina-plugin: -catalog %s: its image records no ontology (%v)\n", *catalog, err)
			os.Exit(1)
		}
		s.Ontology = market.OntologyDigest(keys)
	}
	if err := run(s, flag.Args()); err != nil {
		fmt.Fprintln(os.Stderr, "nina-plugin:", err)
		os.Exit(1)
	}
}

// official: the official marketplace is known from the first use on (as Claude Code's own).
func official(s *market.Store) error {
	known, err := s.Marketplaces()
	if err != nil || len(known) > 0 {
		return err
	}
	m, err := s.AddMarketplace(market.Official)
	if err == nil {
		fmt.Printf("marketplace %s added (%s, the official one: %d plugins)\n", m.Name, market.Official, len(m.Plugins))
	}
	return err
}

func run(s *market.Store, a []string) error {
	if len(a) == 0 {
		flag.Usage()
		return fmt.Errorf("no command")
	}
	switch a[0] {
	case "ontology": // the digest a listing's versions name (market fit.go): of each image under DIR, its plugin's or a catalog's
		if len(a) != 2 {
			return fmt.Errorf("ontology DIR (a plugin, a catalog, or an image folder)")
		}
		dirs := market.ImageDirs(a[1])
		if len(dirs) == 0 {
			return fmt.Errorf("%s: no built image (domains/build/*.image.v-*)", a[1])
		}
		for _, d := range dirs {
			keys, err := market.OntologyKeys(d)
			if err != nil {
				return err
			}
			if len(keys) == 0 {
				return fmt.Errorf("%s records no ontology", d)
			}
			fmt.Printf("%s  %d units  %s\n", market.OntologyDigest(keys), len(keys), d)
		}
		return nil
	case "marketplace":
		if len(a) < 2 {
			return fmt.Errorf("marketplace add|list|update|remove")
		}
		switch a[1] {
		case "add":
			if len(a) != 3 {
				return fmt.Errorf("marketplace add <owner/repo | git URL | path>")
			}
			m, err := s.AddMarketplace(a[2])
			if err != nil {
				return err
			}
			fmt.Printf("marketplace %s added (%s, by %s): %d plugins\n", m.Name, a[2], m.Owner.Name, len(m.Plugins))
			if a[2] != market.Official {
				fmt.Println("its plugins are its owner's: their cards run on her screens, so install only what you trust")
			}
			return nil
		case "list":
			if err := official(s); err != nil {
				return err
			}
			known, err := s.Marketplaces()
			if err != nil {
				return err
			}
			for _, n := range sorted(known) {
				from := known[n].From
				if known[n].Ref != "" {
					from += "#" + known[n].Ref
				}
				fmt.Printf("%-24s %s\n", n, from)
			}
			return nil
		case "update":
			known, err := s.Marketplaces()
			if err != nil {
				return err
			}
			names := a[2:]
			if len(names) == 0 {
				names = sorted(known)
			}
			for _, n := range names {
				m, err := s.UpdateMarketplace(n)
				if err != nil {
					return err
				}
				fmt.Printf("%s: %d plugins\n", n, len(m.Plugins))
			}
			return nil
		case "remove":
			if len(a) != 3 {
				return fmt.Errorf("marketplace remove <name>")
			}
			return s.RemoveMarketplace(a[2])
		}
		return fmt.Errorf("marketplace %s: add|list|update|remove", a[1])
	case "list":
		in, err := s.Installed()
		if err != nil {
			return err
		}
		for _, n := range sorted(in) {
			i := in[n]
			ref := ""
			if i.Ref != "" {
				ref = "  " + i.Ref
			}
			fmt.Printf("%-22s %-8s %s@%s  %s%s\n", n, i.Version, n, i.Marketplace, short(i.Commit), ref)
		}
		if len(a) > 1 && a[1] == "-a" {
			if err := official(s); err != nil {
				return err
			}
			ids, all, err := s.Available()
			if err != nil {
				return err
			}
			fmt.Println("available:")
			for _, id := range ids {
				e := all[id]
				mark := " "
				if i, ok := in[e.Name]; ok && strings.HasSuffix(id, "@"+i.Marketplace) {
					mark = "*"
				}
				fmt.Printf("%s %-36s %-9s %s\n", mark, id, e.Kind, e.Description)
			}
		}
		return nil
	case "install":
		if len(a) != 2 {
			return fmt.Errorf("install <name>[@<marketplace>]")
		}
		if err := official(s); err != nil {
			return err
		}
		i, err := s.Install(a[1])
		if err != nil {
			return err
		}
		fmt.Printf("installed %s@%s %s (%s) in %s: restart Nina to load it\n", i.Name, i.Marketplace, i.Version, short(i.Commit), i.Path)
		return nil
	case "uninstall":
		if len(a) != 2 {
			return fmt.Errorf("uninstall <name>")
		}
		if err := s.Uninstall(a[1]); err != nil {
			return err
		}
		fmt.Printf("uninstalled %s: restart Nina to let it go\n", a[1])
		return nil
	case "update":
		in, err := s.Installed()
		if err != nil {
			return err
		}
		names := a[1:]
		if len(names) == 0 {
			names = sorted(in)
		}
		done := map[string]bool{}
		for _, n := range names {
			i, ok := in[n]
			if !ok {
				return fmt.Errorf("%s is not installed", n)
			}
			if !done[i.Marketplace] {
				if _, err := s.UpdateMarketplace(i.Marketplace); err != nil {
					return err
				}
				done[i.Marketplace] = true
			}
			j, err := s.Install(n + "@" + i.Marketplace)
			if err != nil {
				return err
			}
			fmt.Printf("%s: %s (%s)\n", n, j.Version, short(j.Commit))
		}
		return nil
	}
	flag.Usage()
	return fmt.Errorf("no command %q", a[0])
}

func sorted[V any](m map[string]V) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func short(c string) string {
	if len(c) > 7 {
		return c[:7]
	}
	return c
}
