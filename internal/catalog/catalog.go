// Package catalog loads and validates apps.json.
package catalog

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// App is one catalog entry plus its per-run state.
type App struct {
	Name, ID, Description  string
	Selected               bool
	SupportsCustomLocation bool
	Version, Architecture  string
	Notes, Requires        string
	AddedFor               string // name of the app that needed this one, set per run
	Location               string // custom destination, empty for the app default location
}

var (
	idRe       = regexp.MustCompile(`(?i)^[A-Za-z0-9][A-Za-z0-9.+_-]*\.[A-Za-z0-9.+_-]+$`)
	badName    = regexp.MustCompile("[<>:\"/\\\\|?*\\x00-\\x1F]")
	endsBad    = regexp.MustCompile(`[ .]$`)
	reserved   = regexp.MustCompile(`(?i)^(?:CON|PRN|AUX|NUL|COM[1-9]|LPT[1-9])(?:\.|$)`)
	versionRe  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]*$`)
	controlRe  = regexp.MustCompile(`[\x00-\x1F]`)
	archValues = []string{"x64", "x86", "neutral"}
)

// Load reads and validates apps.json at path.
func Load(path string) ([]*App, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("Cannot read apps.json: %v", err)
	}
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var doc map[string]any
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("Cannot read apps.json: %v", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("Cannot read apps.json: unexpected data after the JSON value")
	}
	if n, ok := doc["schemaVersion"].(json.Number); !ok {
		return nil, fmt.Errorf("apps.json: schemaVersion must be 1.")
	} else if i, err := strconv.ParseInt(n.String(), 10, 64); err != nil || i != 1 {
		return nil, fmt.Errorf("apps.json: schemaVersion must be 1.")
	}
	list, ok := doc["apps"].([]any)
	if !ok || len(list) == 0 {
		return nil, fmt.Errorf("apps.json: apps must be a nonempty array.")
	}
	ids, names := map[string]bool{}, map[string]bool{}
	var apps []*App
	for _, raw := range list {
		m, ok := raw.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("apps.json: app entry cannot be null.")
		}
		str := func(field string) (string, bool) {
			s, ok := m[field].(string)
			return s, ok && strings.TrimSpace(s) != ""
		}
		var req [3]string
		for i, field := range []string{"name", "id", "description"} {
			s, ok := str(field)
			if !ok {
				return nil, fmt.Errorf("apps.json: app field '%s' must be a nonempty string.", field)
			}
			req[i] = s
		}
		label, id := req[0], req[1]
		if badName.MatchString(label) || endsBad.MatchString(label) || reserved.MatchString(label) || len([]rune(label)) > 100 {
			return nil, fmt.Errorf("apps.json: '%s' is not a valid app folder name.", label)
		}
		if !idRe.MatchString(id) {
			return nil, fmt.Errorf("apps.json: '%s' has an invalid id.", label)
		}
		if ids[id] || names[label] {
			return nil, fmt.Errorf("apps.json: duplicate id or name for '%s'.", label)
		}
		ids[id], names[label] = true, true
		app := &App{Name: label, ID: id, Description: req[2]}
		for _, field := range []string{"selectedByDefault", "supportsCustomLocation"} {
			b, ok := m[field].(bool)
			if !ok {
				return nil, fmt.Errorf("apps.json: '%s.%s' must be true or false.", label, field)
			}
			if field == "selectedByDefault" {
				app.Selected = b
			} else {
				app.SupportsCustomLocation = b
			}
		}
		opt := map[string]*string{"version": &app.Version, "architecture": &app.Architecture, "notes": &app.Notes, "requires": &app.Requires}
		for _, field := range []string{"version", "architecture", "notes", "requires"} {
			v, present := m[field]
			if !present || v == nil {
				continue
			}
			s, isStr := v.(string)
			if !isStr || strings.TrimSpace(s) == "" || controlRe.MatchString(s) {
				return nil, fmt.Errorf("apps.json: '%s.%s' must be a nonempty string or null.", label, field)
			}
			*opt[field] = s
		}
		if app.Version != "" && !versionRe.MatchString(app.Version) {
			return nil, fmt.Errorf("apps.json: '%s.version' is invalid.", label)
		}
		if app.Architecture != "" {
			okArch := false
			for _, a := range archValues {
				okArch = okArch || strings.EqualFold(a, app.Architecture)
			}
			if !okArch {
				return nil, fmt.Errorf("apps.json: '%s.architecture' must be x64, x86, or neutral on this x64 installer.", label)
			}
		}
		if app.Requires != "" && !idRe.MatchString(app.Requires) {
			return nil, fmt.Errorf("apps.json: '%s.requires' must be the id of another app.", label)
		}
		apps = append(apps, app)
	}
	for _, app := range apps {
		if app.Requires == "" {
			continue
		}
		found := false
		for _, o := range apps {
			found = found || (o.ID == app.Requires && o.ID != app.ID)
		}
		if !found {
			return nil, fmt.Errorf("apps.json: '%s.requires' must be the id of another app.", app.Name)
		}
	}
	return apps, nil
}
