package desktop

import (
	"os"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// refreshPath adds to PATH what installers put in the registry since this
// process started, as a new terminal would see it.
func refreshPath() {
	var parts []string
	for _, k := range []struct {
		root registry.Key
		path string
	}{{registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`}, {registry.CURRENT_USER, `Environment`}} {
		key, err := registry.OpenKey(k.root, k.path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		if v, _, err := key.GetStringValue("Path"); err == nil {
			if expanded, err := registry.ExpandString(v); err == nil {
				v = expanded
			}
			parts = append(parts, strings.Split(v, ";")...)
		}
		key.Close()
	}
	mergePath(parts)
}

func mergePath(found []string) {
	current := strings.Split(os.Getenv("PATH"), string(os.PathListSeparator))
	seen := map[string]bool{}
	for _, p := range current {
		seen[strings.ToLower(strings.TrimRight(p, `\`))] = true
	}
	added := false
	for _, p := range found {
		key := strings.ToLower(strings.TrimRight(p, `\`))
		if p != "" && !seen[key] {
			current = append(current, p)
			seen[key] = true
			added = true
		}
	}
	if added {
		_ = os.Setenv("PATH", strings.Join(current, string(os.PathListSeparator)))
	}
}
