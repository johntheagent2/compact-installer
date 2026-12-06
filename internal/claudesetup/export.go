package claudesetup

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

func findCredential(text string) string {
	for _, p := range credentialPatterns {
		if p.re.MatchString(text) {
			return p.label
		}
	}
	return ""
}

var (
	descLine  = regexp.MustCompile(`^description:\s*(.*)$`)
	blockMark = regexp.MustCompile(`^[>|][+-]?$`)
	indented  = regexp.MustCompile(`^\s+\S`)
)

func skillDescription(candidates []string, fallback string) string {
	for _, path := range candidates {
		if !isFile(path) {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		lines := strings.Split(strings.ReplaceAll(strings.TrimPrefix(string(data), "\uFEFF"), "\r\n", "\n"), "\n")
		if len(lines) > 40 {
			lines = lines[:40]
		}
		if len(lines) < 2 || strings.TrimSpace(lines[0]) != "---" {
			continue
		}
		for i := 1; i < len(lines) && strings.TrimSpace(lines[i]) != "---"; i++ {
			m := descLine.FindStringSubmatch(lines[i])
			if m == nil {
				continue
			}
			value := strings.TrimSpace(m[1])
			if blockMark.MatchString(value) {
				var parts []string
				for j := i + 1; j < len(lines) && indented.MatchString(lines[j]); j++ {
					parts = append(parts, strings.TrimSpace(lines[j]))
				}
				value = strings.Join(parts, " ")
			}
			if len(value) >= 2 && ((value[0] == '"' && value[len(value)-1] == '"') || (value[0] == '\'' && value[len(value)-1] == '\'')) {
				value = value[1 : len(value)-1]
			}
			if value != "" {
				if r := []rune(value); len(r) > 240 {
					value = string(r[:237]) + "..."
				}
				return value
			}
		}
	}
	return fallback
}

// ExportOptions are the inputs of Export.
type ExportOptions struct {
	SourceClaudeDir string
	SkillLockPath   string
	SetupDir        string
	SourceProfile   string
}

// Export refreshes SetupDir from a Claude folder and skill lock file. It writes nothing if any
// output looks like a credential. It returns the relative names written.
func Export(o ExportOptions) ([]string, error) {
	if !isDir(o.SourceClaudeDir) {
		return nil, fmt.Errorf("Claude folder not found: %s", o.SourceClaudeDir)
	}
	sourceRoot := strings.TrimRight(o.SourceProfile, `\/`)
	var names []string
	output := map[string]string{}
	add := func(name, text string) { names = append(names, name); output[name] = text }
	var settings *object
	for _, rel := range setupFileList(o.SourceClaudeDir) {
		data, err := os.ReadFile(filepath.Join(o.SourceClaudeDir, filepath.FromSlash(strings.ReplaceAll(rel, `\`, "/"))))
		if err != nil {
			return nil, err
		}
		text := strings.TrimPrefix(string(data), "\uFEFF")
		if rel == "settings.json" {
			v, err := parseJSON([]byte(text))
			obj, isObj := v.(*object)
			if err != nil || !isObj {
				if err == nil {
					err = fmt.Errorf("settings.json must be a JSON object")
				}
				return nil, fmt.Errorf("Cannot read settings.json: %v", err)
			}
			settings = obj
			settings.remove("hooks")
			text = encodeJSON(settings)
		}
		add(rel, profileToTokens(text, sourceRoot))
	}

	marketplaces := []any{}
	if settings != nil {
		if ev, ok := settings.get("enabledPlugins"); ok {
			enabled, _ := ev.(*object)
			var known *object
			knownPath := filepath.Join(o.SourceClaudeDir, "plugins", "known_marketplaces.json")
			if isFile(knownPath) {
				kv, err := readJSONFile(knownPath, "known_marketplaces.json")
				if err != nil {
					return nil, err
				}
				known, _ = kv.(*object)
			}
			groupOrder := []string{}
			groups := map[string][]any{}
			if enabled != nil {
				pluginRe := regexp.MustCompile(`^([^@]+)@([^@]+)$`)
				for _, k := range enabled.keys {
					if b, _ := enabled.vals[k].(bool); !b {
						continue
					}
					m := pluginRe.FindStringSubmatch(k)
					if m == nil {
						return nil, fmt.Errorf("Cannot export plugin '%s': expected name@marketplace.", k)
					}
					if _, seen := groups[m[2]]; !seen {
						groupOrder = append(groupOrder, m[2])
					}
					groups[m[2]] = append(groups[m[2]], m[1])
				}
			}
			for _, market := range groupOrder {
				source := ""
				if known != nil {
					if mv, ok := known.get(market); ok {
						if mo, ok := mv.(*object); ok {
							if sv, ok := mo.get("source"); ok {
								if so, ok := sv.(*object); ok {
									if repo, ok := so.get("repo"); ok {
										source, _ = repo.(string)
									} else if url, ok := so.get("url"); ok {
										source, _ = url.(string)
									}
								}
							}
						}
					}
				}
				if source == "" {
					return nil, fmt.Errorf("Cannot export plugins: marketplace '%s' is not in known_marketplaces.json.", market)
				}
				m := newObject()
				m.set("name", market)
				m.set("source", source)
				m.set("plugins", groups[market])
				marketplaces = append(marketplaces, m)
			}
		}
	}
	pj := newObject()
	pj.set("schemaVersion", 1)
	pj.set("marketplaces", marketplaces)
	add("plugins.json", encodeJSON(pj))

	lockV, err := readJSONFile(o.SkillLockPath, "the skills lock file")
	if err != nil {
		return nil, err
	}
	var sourceOrder []string
	bySource := map[string][]any{}
	syncedDir := filepath.Join(o.SourceClaudeDir, "skills", "synced")
	lockDir := filepath.Dir(o.SkillLockPath)
	if lock, ok := lockV.(*object); ok {
		if sv, ok := lock.get("skills"); ok {
			if skills, ok := sv.(*object); ok {
				for _, name := range skills.keys {
					if _, err := os.Stat(filepath.Join(syncedDir, name)); err == nil {
						continue
					}
					entry, _ := skills.vals[name].(*object)
					source := ""
					if entry != nil {
						if s, ok := entry.get("source"); ok {
							source, _ = s.(string)
						}
					}
					if _, seen := bySource[source]; !seen {
						sourceOrder = append(sourceOrder, source)
					}
					desc := skillDescription([]string{
						filepath.Join(o.SourceClaudeDir, "skills", name, "SKILL.md"),
						filepath.Join(lockDir, "skills", name, "SKILL.md"),
					}, "Skill from "+source)
					s := newObject()
					s.set("name", name)
					s.set("description", desc)
					s.set("selected", true)
					bySource[source] = append(bySource[source], s)
				}
			}
		}
	}
	sources := []any{}
	for _, source := range sourceOrder {
		g := newObject()
		g.set("source", source)
		g.set("skills", bySource[source])
		sources = append(sources, g)
	}
	sj := newObject()
	sj.set("schemaVersion", 1)
	sj.set("sources", sources)
	add("skills.json", profileToTokens(encodeJSON(sj), sourceRoot))

	for _, name := range names {
		if finding := findCredential(output[name]); finding != "" {
			return nil, fmt.Errorf("Export refused: %s contains something that looks like a credential (%s). Nothing was written.", name, finding)
		}
	}

	if err := os.MkdirAll(o.SetupDir, 0o755); err != nil {
		return nil, err
	}
	_ = os.RemoveAll(filepath.Join(o.SetupDir, setupAgentFolder))
	for _, n := range append(append([]string{}, setupFiles...), "plugins.json", "skills.json") {
		_ = os.RemoveAll(filepath.Join(o.SetupDir, n))
	}
	for _, name := range names {
		p := filepath.Join(o.SetupDir, filepath.FromSlash(strings.ReplaceAll(name, `\`, "/")))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(p, []byte(output[name]), 0o644); err != nil {
			return nil, err
		}
	}
	return names, nil
}
