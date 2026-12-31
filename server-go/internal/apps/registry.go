package apps

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// App is one registered app package.
type App struct {
	Manifest
	Dir    string // the package directory the manifest was read from
	Source string // "bundled" | "user"
}

// Registry is the loaded packages plus the declarations that failed to load.
type Registry struct {
	Apps   []App
	Errors []string
}

// Find returns the app with the id.
func (r Registry) Find(id string) (App, bool) {
	for _, a := range r.Apps {
		if a.ID == id {
			return a, true
		}
	}
	return App{}, false
}

// LoadRegistry reads every <dir>/<id>/app.json under bundledDir and then
// userDir; a user package replaces a bundled one with the same id. A
// package that fails validation is listed in Errors (fixed error text) and
// left out of Apps. A missing directory is not an error.
func LoadRegistry(bundledDir, userDir string) Registry {
	var reg Registry
	byID := map[string]int{}
	add := func(dir, source string) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			if e.IsDir() {
				names = append(names, e.Name())
			}
		}
		sort.Strings(names)
		for _, name := range names {
			pkg := filepath.Join(dir, name)
			raw, err := os.ReadFile(filepath.Join(pkg, "app.json"))
			if err != nil {
				continue
			}
			m, err := ParseManifest(pkg, raw)
			if err != nil {
				reg.Errors = append(reg.Errors, err.Error())
				continue
			}
			a := App{Manifest: m, Dir: pkg, Source: source}
			if i, ok := byID[m.ID]; ok {
				if source == "user" || reg.Apps[i].Source == "user" {
					reg.Apps[i] = a
				}
				continue
			}
			byID[m.ID] = len(reg.Apps)
			reg.Apps = append(reg.Apps, a)
		}
	}
	add(bundledDir, "bundled")
	add(userDir, "user")
	// local apps first, then by id
	sort.SliceStable(reg.Apps, func(i, j int) bool {
		a, b := reg.Apps[i], reg.Apps[j]
		if (a.Group == "local") != (b.Group == "local") {
			return a.Group == "local"
		}
		return a.ID < b.ID
	})
	return reg
}

// BundledDirCandidates is where the bundled app packages are looked for,
// in order: the ALMA_BUNDLED_APPS_DIR override, the working directory (the
// repo root, or the contract build tree), and the executable's directory
// and its parents (Alma.app/Contents/Resources/bundled-apps, …).
func BundledDirCandidates() []string {
	var out []string
	if d := strings.TrimSpace(os.Getenv("ALMA_BUNDLED_APPS_DIR")); d != "" {
		out = append(out, d)
	}
	out = append(out, "bundled-apps", filepath.Join("..", "bundled-apps"), filepath.Join("..", "..", "bundled-apps"))
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		for i := 0; i < 5; i++ {
			out = append(out, filepath.Join(dir, "bundled-apps"))
			out = append(out, filepath.Join(dir, "Resources", "bundled-apps"))
			dir = filepath.Dir(dir)
		}
	}
	return out
}

// ResolveBundledDir returns the first existing candidate, "" for none.
func ResolveBundledDir() string {
	for _, c := range BundledDirCandidates() {
		if st, err := os.Stat(c); err == nil && st.IsDir() {
			return c
		}
	}
	return ""
}

// ConfigDir is ~/.config/alma (ALMA_USER_DATA_DIR overrides it), the way
// the rest of the server resolves user files.
func ConfigDir() string {
	if d := strings.TrimSpace(os.Getenv("ALMA_USER_DATA_DIR")); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "alma")
}

// UserAppsDir is where the user's own app packages live.
func UserAppsDir() string { return filepath.Join(ConfigDir(), "apps") }
