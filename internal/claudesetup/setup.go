// Package claudesetup is the Claude setup: an allowlisted snapshot of a Claude folder, the
// skill and plugin catalogs, and the plan/apply/export operations (see docs/adr/0001).
package claudesetup

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/johntheagent2/compact-installer/internal/runner"
)

var setupFiles = []string{"CLAUDE.md", "settings.json", "statusline.js"}

const setupAgentFolder = "agents"

const (
	tokenEscaped = "{{USERPROFILE_ESCAPED}}"
	tokenForward = "{{USERPROFILE_FORWARD}}"
	tokenPlain   = "{{USERPROFILE}}"
)

type credentialPattern struct {
	label string
	re    *regexp.Regexp
}

// PowerShell's -match is case-insensitive, so every pattern is too.
var credentialPatterns = func() []credentialPattern {
	raw := []struct{ label, pattern string }{
		{"Anthropic or OpenAI API key", `sk-(?:ant-)?[A-Za-z0-9_-]{20,}`},
		{"GitHub token", `(?:gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,})`},
		{"Slack token", `xox[abeprs]-[A-Za-z0-9-]{10,}`},
		{"AWS access key", `\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`},
		{"Google API key", `AIza[0-9A-Za-z_-]{30,}`},
		{"JSON web token", `eyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}`},
		{"Bearer token", `\bBearer\s+[A-Za-z0-9._~+/=-]{20,}`},
		{"private key", `-----BEGIN [A-Z ]*PRIVATE KEY-----`},
		{"sign-in data", `"(?:oauthAccount|claudeAiOauth|accessToken|refreshToken|idToken|emailAddress)"\s*:`},
		{"secret value", `"[A-Za-z0-9_.-]*(?:api[_-]?key|token|secret|password|passwd|credential|authorization)[A-Za-z0-9_.-]*"\s*:\s*"[^"]{6,}"`},
	}
	out := make([]credentialPattern, len(raw))
	for i, r := range raw {
		out[i] = credentialPattern{r.label, regexp.MustCompile(`(?i)` + r.pattern)}
	}
	return out
}()

// Skill is one selectable skill.
type Skill struct {
	Name        string
	Description string
	Selected    bool
}

// SkillSource is a skill source and its skills.
type SkillSource struct {
	Source string
	Skills []*Skill
}

// Plugin is a plugin to reinstall from a marketplace.
type Plugin struct{ Marketplace, Source, Name string }

// File is one setup file to write.
type File struct {
	Path   string // relative, backslash separated
	Target string
	Exists bool
}

// PlannedSkills is the ticked skills of one source.
type PlannedSkills struct {
	Source string
	Names  []string
}

// Plan says what applying the setup would do.
type Plan struct {
	Files   []File
	Backups []string
	Plugins []Plugin
	Skills  []PlannedSkills
}

// Warning is a problem that does not stop the run. Plugin (a plugin name), Marketplace (a plugin
// source whose plugins are all affected) or Skills (a skill source) say which item it is about,
// and Reason is the short text for the screen.
type Warning struct {
	Message, Detail             string
	Plugin, Marketplace, Skills string
	Reason                      string
}

// BackupDir is the folder Apply backs overwritten files up to.
func BackupDir(claudeDir string, now time.Time) string {
	return filepath.Join(claudeDir, "backups", "compact-installer-"+now.Format("20060102-150405")+fmt.Sprintf("-%03d", now.Nanosecond()/1e6))
}

var (
	sourceGitHub = regexp.MustCompile(`(?i)^[A-Za-z0-9][A-Za-z0-9._-]*/[A-Za-z0-9][A-Za-z0-9._-]*$`)
	sourceURL    = regexp.MustCompile(`(?i)^https://[^\s"<>]+$`)
	nameRe       = regexp.MustCompile(`(?i)^[A-Za-z0-9][A-Za-z0-9._-]*$`)
)

func validSource(s string) bool { return sourceGitHub.MatchString(s) || sourceURL.MatchString(s) }

func asObject(v any) (*object, bool) { o, ok := v.(*object); return o, ok }

func headerCheck(v any, name string) (*object, error) {
	o, ok := asObject(v)
	if !ok {
		return nil, fmt.Errorf("%s: schemaVersion must be 1.", name)
	}
	if sv, has := o.get("schemaVersion"); !has || !isIntOne(sv) {
		return nil, fmt.Errorf("%s: schemaVersion must be 1.", name)
	}
	return o, nil
}

// ReadSkillCatalog loads and validates skills.json.
func ReadSkillCatalog(path string) ([]*SkillSource, error) {
	const name = "skills.json"
	doc, err := readJSONFile(path, name)
	if err != nil {
		return nil, err
	}
	root, err := headerCheck(doc, name)
	if err != nil {
		return nil, err
	}
	sv, _ := root.get("sources")
	sources, ok := sv.([]any)
	if !ok || len(sources) == 0 {
		return nil, fmt.Errorf("%s: sources must be a nonempty array.", name)
	}
	seen := map[string]bool{}
	var result []*SkillSource
	for _, raw := range sources {
		entry, ok := asObject(raw)
		if !ok {
			return nil, fmt.Errorf("%s: source entry cannot be null.", name)
		}
		source, ok := nonEmptyString(entry, "source")
		if !ok || !validSource(source) {
			return nil, fmt.Errorf("%s: source must be a GitHub owner/repo or an https URL.", name)
		}
		if seen[source] {
			return nil, fmt.Errorf("%s: duplicate source '%s'.", name, source)
		}
		seen[source] = true
		kv, _ := entry.get("skills")
		skills, ok := kv.([]any)
		if !ok || len(skills) == 0 {
			return nil, fmt.Errorf("%s: '%s' skills must be a nonempty array.", name, source)
		}
		group := &SkillSource{Source: source}
		seenSkills := map[string]bool{}
		for _, sraw := range skills {
			s, ok := asObject(sraw)
			if !ok {
				return nil, fmt.Errorf("%s: skill entry in '%s' cannot be null.", name, source)
			}
			sname, ok := nonEmptyString(s, "name")
			if !ok || !nameRe.MatchString(sname) {
				return nil, fmt.Errorf("%s: '%s' has a skill with an invalid name.", name, source)
			}
			if seenSkills[sname] {
				return nil, fmt.Errorf("%s: duplicate skill '%s' in '%s'.", name, sname, source)
			}
			seenSkills[sname] = true
			desc, ok := nonEmptyString(s, "description")
			if !ok {
				return nil, fmt.Errorf("%s: '%s' description must be a nonempty string.", name, sname)
			}
			selv, _ := s.get("selected")
			sel, ok := selv.(bool)
			if !ok {
				return nil, fmt.Errorf("%s: '%s' selected must be true or false.", name, sname)
			}
			group.Skills = append(group.Skills, &Skill{Name: sname, Description: desc, Selected: sel})
		}
		result = append(result, group)
	}
	return result, nil
}

func readPluginList(path string) ([]Plugin, error) {
	const name = "plugins.json"
	doc, err := readJSONFile(path, name)
	if err != nil {
		return nil, err
	}
	root, err := headerCheck(doc, name)
	if err != nil {
		return nil, err
	}
	mv, _ := root.get("marketplaces")
	markets, ok := mv.([]any)
	if !ok {
		return nil, fmt.Errorf("%s: marketplaces must be an array.", name)
	}
	var result []Plugin
	for _, raw := range markets {
		m, isObj := asObject(raw)
		var mname, msource string
		var okName, okSource bool
		if isObj {
			mname, okName = nonEmptyString(m, "name")
			msource, okSource = nonEmptyString(m, "source")
		}
		if !isObj || !okName || !okSource || !validSource(msource) {
			return nil, fmt.Errorf("%s: each marketplace needs a name and a GitHub owner/repo or https URL source.", name)
		}
		pv, _ := m.get("plugins")
		plugins, ok := pv.([]any)
		if !ok {
			return nil, fmt.Errorf("%s: '%s' plugins must be an array.", name, mname)
		}
		for _, p := range plugins {
			ps, ok := p.(string)
			if !ok || !nameRe.MatchString(ps) {
				return nil, fmt.Errorf("%s: '%s' has an invalid plugin name.", name, mname)
			}
			result = append(result, Plugin{Marketplace: mname, Source: msource, Name: ps})
		}
	}
	return result, nil
}

func isFile(p string) bool { st, err := os.Stat(p); return err == nil && !st.IsDir() }
func isDir(p string) bool  { st, err := os.Stat(p); return err == nil && st.IsDir() }

func setupFileList(dir string) []string {
	var files []string
	for _, n := range setupFiles {
		if isFile(filepath.Join(dir, n)) {
			files = append(files, n)
		}
	}
	agents := filepath.Join(dir, setupAgentFolder)
	if isDir(agents) {
		entries, _ := os.ReadDir(agents)
		var names []string
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".md") {
				names = append(names, e.Name())
			}
		}
		sort.Slice(names, func(i, j int) bool { return strings.ToLower(names[i]) < strings.ToLower(names[j]) })
		for _, n := range names {
			files = append(files, setupAgentFolder+`\`+n)
		}
	}
	return files
}

// BuildPlan checks the setup folder and says what applying it would do. When catalog is nil,
// skills.json from the setup folder is read.
func BuildPlan(setupDir, claudeDir string, catalog []*SkillSource) (*Plan, error) {
	if !isDir(setupDir) {
		return nil, fmt.Errorf("Claude setup folder not found: %s", setupDir)
	}
	relative := setupFileList(setupDir)
	if len(relative) == 0 {
		return nil, fmt.Errorf("Claude setup folder contains no setup files: %s", setupDir)
	}
	pluginPath := filepath.Join(setupDir, "plugins.json")
	if !isFile(pluginPath) {
		return nil, fmt.Errorf("Claude setup is missing plugins.json.")
	}
	plugins, err := readPluginList(pluginPath)
	if err != nil {
		return nil, err
	}
	if settingsPath := filepath.Join(setupDir, "settings.json"); isFile(settingsPath) {
		if _, err := readJSONFile(settingsPath, "settings.json"); err != nil {
			return nil, err
		}
	}
	if len(catalog) == 0 {
		if catalog, err = ReadSkillCatalog(filepath.Join(setupDir, "skills.json")); err != nil {
			return nil, err
		}
	}
	plan := &Plan{Plugins: plugins}
	for _, item := range relative {
		target := filepath.Join(claudeDir, filepath.FromSlash(strings.ReplaceAll(item, `\`, "/")))
		f := File{Path: item, Target: target, Exists: isFile(target)}
		plan.Files = append(plan.Files, f)
		if f.Exists {
			plan.Backups = append(plan.Backups, item)
		}
	}
	for _, g := range catalog {
		var names []string
		for _, s := range g.Skills {
			if s.Selected {
				names = append(names, s.Name)
			}
		}
		if len(names) > 0 {
			plan.Skills = append(plan.Skills, PlannedSkills{Source: g.Source, Names: names})
		}
	}
	return plan, nil
}

func expandTokens(text, profile string) string {
	text = strings.ReplaceAll(text, tokenEscaped, strings.ReplaceAll(profile, `\`, `\\`))
	text = strings.ReplaceAll(text, tokenForward, strings.ReplaceAll(profile, `\`, `/`))
	return strings.ReplaceAll(text, tokenPlain, profile)
}

func profileToTokens(text, profile string) string {
	forms := [][2]string{
		{strings.ReplaceAll(profile, `\`, `\\`), tokenEscaped},
		{strings.ReplaceAll(profile, `\`, `/`), tokenForward},
		{profile, tokenPlain},
	}
	for _, f := range forms {
		re := regexp.MustCompile(`(?i)` + regexp.QuoteMeta(f[0]))
		text = re.ReplaceAllLiteralString(text, f[1])
	}
	return text
}

// Apply writes the setup into targetProfile\.claude (backing up overwritten files), then installs
// plugins and the ticked skills through the runner. Tool problems come back as warnings.
func Apply(setupDir, targetProfile string, catalog []*SkillSource, run runner.Runner, now time.Time) ([]Warning, error) {
	claudeDir := filepath.Join(targetProfile, ".claude")
	plan, err := BuildPlan(setupDir, claudeDir, catalog)
	if err != nil {
		return nil, err
	}
	backupRoot := BackupDir(claudeDir, now)
	for _, f := range plan.Files {
		if !f.Exists {
			continue
		}
		dest := filepath.Join(backupRoot, filepath.FromSlash(strings.ReplaceAll(f.Path, `\`, "/")))
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return nil, err
		}
		data, err := os.ReadFile(f.Target)
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(dest, data, 0o644); err != nil {
			return nil, err
		}
	}
	for _, f := range plan.Files {
		data, err := os.ReadFile(filepath.Join(setupDir, filepath.FromSlash(strings.ReplaceAll(f.Path, `\`, "/"))))
		if err != nil {
			return nil, err
		}
		if err := os.MkdirAll(filepath.Dir(f.Target), 0o755); err != nil {
			return nil, err
		}
		text := strings.TrimPrefix(string(data), bomString)
		if err := os.WriteFile(f.Target, []byte(expandTokens(text, targetProfile)), 0o644); err != nil {
			return nil, err
		}
	}

	var warnings []Warning
	missing := func(res runner.Result) bool { return res.Err != nil && isNotFound(res.Err) }
	added := map[string]bool{}
	claudeMissing := false
	for _, p := range plan.Plugins {
		notFound := func() {
			claudeMissing = true
			warnings = append(warnings, Warning{Message: "Plugin " + p.Name + " not installed: claude was not found.", Plugin: p.Name, Reason: "claude not found"})
		}
		if claudeMissing {
			notFound()
			continue
		}
		if _, done := added[p.Source]; !done {
			res := run.Run("claude", []string{"plugin", "marketplace", "add", p.Source}, nil)
			if missing(res) {
				notFound()
				continue
			}
			added[p.Source] = res.ExitCode == 0
			if res.ExitCode != 0 {
				warnings = append(warnings, Warning{Message: fmt.Sprintf("Plugin marketplace %s could not be added (exit %d).", p.Source, res.ExitCode), Detail: res.Output, Marketplace: p.Source, Reason: fmt.Sprintf("marketplace %s could not be added · exit %d", p.Source, res.ExitCode)})
			}
		}
		if !added[p.Source] {
			continue
		}
		res := run.Run("claude", []string{"plugin", "install", p.Name}, nil)
		if missing(res) {
			notFound()
			continue
		}
		if res.ExitCode != 0 {
			warnings = append(warnings, Warning{Message: fmt.Sprintf("Plugin %s could not be installed (exit %d).", p.Name, res.ExitCode), Detail: res.Output, Plugin: p.Name, Reason: fmt.Sprintf("could not be installed · exit %d", res.ExitCode)})
		}
	}
	telemetryOff := []string{"DO_NOT_TRACK=1", "DISABLE_TELEMETRY=1"}
	npxMissing := false
	for _, g := range plan.Skills {
		notFound := func() {
			npxMissing = true
			warnings = append(warnings, Warning{Message: "Skills from " + g.Source + " not installed: npx was not found.", Skills: g.Source, Reason: "npx not found"})
		}
		if npxMissing {
			notFound()
			continue
		}
		args := append([]string{"-y", "skills", "add", g.Source, "-g", "-a", "claude-code", "-s"}, g.Names...)
		args = append(args, "-y")
		res := run.Run("npx", args, telemetryOff)
		if missing(res) {
			notFound()
			continue
		}
		if res.ExitCode != 0 {
			warnings = append(warnings, Warning{Message: fmt.Sprintf("Skills from %s could not be installed (exit %d).", g.Source, res.ExitCode), Detail: res.Output, Skills: g.Source, Reason: fmt.Sprintf("could not be installed · exit %d", res.ExitCode)})
		}
	}
	return warnings, nil
}

func isNotFound(err error) bool { return errors.Is(err, runner.ErrNotFound) }

const bomString = "\xEF\xBB\xBF"
