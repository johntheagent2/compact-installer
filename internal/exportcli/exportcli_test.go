package exportcli_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/johntheagent2/compact-installer/internal/exportcli"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func tree(t *testing.T, root string) string {
	t.Helper()
	var files []string
	_ = filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			rel, _ := filepath.Rel(root, p)
			files = append(files, rel)
		}
		return nil
	})
	sort.Strings(files)
	return strings.Join(files, ",")
}

type fixture struct{ profile, claude, lock, setup string }

func (f fixture) run(t *testing.T, extra ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	args := append([]string{"-SourceClaudeDir", f.claude, "-SkillLockPath", f.lock, "-SetupDir", f.setup, "-SourceProfile", f.profile}, extra...)
	code := exportcli.Run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func newFixture(t *testing.T) fixture {
	root := t.TempDir()
	f := fixture{
		profile: filepath.Join(root, `Users`, `olduser`),
		setup:   filepath.Join(root, "setup"),
	}
	f.claude = filepath.Join(f.profile, ".claude")
	f.lock = filepath.Join(f.profile, ".agents", ".skill-lock.json")
	escaped := strings.ReplaceAll(f.profile, `\`, `\\`)
	forward := strings.ReplaceAll(f.profile, `\`, `/`)
	settings := map[string]any{}
	_ = json.Unmarshal([]byte(`{"model":"opus"}`), &settings)
	settingsJSON := `{"model":"opus",
	 "hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"run ` + escaped + `\\.claude\\hooks\\x.ps1"}]}]},
	 "statusLine":{"type":"command","command":"node \"` + forward + `/.claude/statusline.js\""},
	 "enabledPlugins":{"alpha@market-one":true,"beta@market-one":true,"gamma@market-two":true,"off@market-one":false}}`
	write(t, filepath.Join(f.claude, "settings.json"), settingsJSON)
	write(t, filepath.Join(f.claude, "CLAUDE.md"), "Notes live in "+f.profile+"\\notes.\n")
	write(t, filepath.Join(f.claude, "statusline.js"), "const p = '"+escaped+"\\\\.claude';\n")
	write(t, filepath.Join(f.claude, "agents", "worker.md"), "---\nname: worker\n---\n")
	write(t, filepath.Join(f.claude, "agents", "readme.txt"), "not an agent definition")
	write(t, filepath.Join(f.claude, ".credentials.json"), `{"claudeAiOauth":{"accessToken":"do-not-copy"}}`)
	write(t, filepath.Join(f.claude, "history.jsonl"), "private history")
	write(t, filepath.Join(f.claude, "projects", "p", "memory.md"), "private memory")
	write(t, filepath.Join(f.claude, "hooks", "x.ps1"), "hook script")
	write(t, filepath.Join(f.claude, "skills", "synced", "guid-1", "SKILL.md"), "---\nname: synced-one\ndescription: Synced skill\n---\n")
	write(t, filepath.Join(f.claude, "skills", "tdd", "SKILL.md"), "---\nname: tdd\ndescription: Test-driven development.\n---\nbody\n")
	write(t, filepath.Join(f.profile, ".agents", "skills", "other", "SKILL.md"), "---\nname: other\ndescription: >\n  Folded text\n  continues here.\n---\n")
	write(t, filepath.Join(f.claude, "plugins", "known_marketplaces.json"), `{
	 "market-one":{"source":{"source":"github","repo":"acme/market-one"},"installLocation":"`+escaped+`\\.claude\\plugins\\x"},
	 "market-two":{"source":{"source":"git","url":"https://example.com/m2.git"}}}`)
	write(t, f.lock, `{"version":3,"skills":{
	 "tdd":{"source":"acme/skills","sourceType":"github"},
	 "other":{"source":"acme/more","sourceType":"github"},
	 "guid-1":{"source":"acme/skills","sourceType":"github"},
	 "second":{"source":"acme/skills","sourceType":"github"}}}`)
	return f
}

func readJSON(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return m
}

func TestExportCopiesOnlyTheAllowlistAndNothingPrivate(t *testing.T) {
	f := newFixture(t)
	if code, out, errOut := f.run(t); code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, errOut)
	}
	if got, want := tree(t, f.setup), `CLAUDE.md,agents\worker.md,plugins.json,settings.json,skills.json,statusline.js`; got != want {
		t.Fatalf("files = %s, want %s", got, want)
	}
}

func TestExportRemovesHooksAndReplacesProfileInEveryForm(t *testing.T) {
	f := newFixture(t)
	f.run(t)
	settings := readJSON(t, filepath.Join(f.setup, "settings.json"))
	if _, has := settings["hooks"]; has {
		t.Fatal("hooks block was exported")
	}
	if settings["model"] != "opus" {
		t.Fatalf("model = %v", settings["model"])
	}
	cmd := settings["statusLine"].(map[string]any)["command"]
	if cmd != `node "{{USERPROFILE_FORWARD}}/.claude/statusline.js"` {
		t.Fatalf("statusLine command = %v", cmd)
	}
	md, _ := os.ReadFile(filepath.Join(f.setup, "CLAUDE.md"))
	if !strings.Contains(string(md), `{{USERPROFILE}}\notes.`) {
		t.Fatalf("CLAUDE.md = %q", md)
	}
	js, _ := os.ReadFile(filepath.Join(f.setup, "statusline.js"))
	if !strings.Contains(string(js), `{{USERPROFILE_ESCAPED}}\\.claude`) {
		t.Fatalf("statusline.js = %q", js)
	}
	forms := []string{f.profile, strings.ReplaceAll(f.profile, `\`, `\\`), strings.ReplaceAll(f.profile, `\`, `/`)}
	_ = filepath.Walk(f.setup, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			data, _ := os.ReadFile(p)
			for _, form := range forms {
				if strings.Contains(string(data), form) {
					t.Errorf("%s still contains %s", p, form)
				}
			}
		}
		return nil
	})
}

func TestExportWritesPluginListForEnabledPluginsOnly(t *testing.T) {
	f := newFixture(t)
	f.run(t)
	plugins := readJSON(t, filepath.Join(f.setup, "plugins.json"))["marketplaces"].([]any)
	if len(plugins) != 2 {
		t.Fatalf("marketplaces = %v", plugins)
	}
	m1, m2 := plugins[0].(map[string]any), plugins[1].(map[string]any)
	if m1["source"] != "acme/market-one" || strings.Join(strs(m1["plugins"]), ",") != "alpha,beta" {
		t.Fatalf("m1 = %v", m1)
	}
	if m2["source"] != "https://example.com/m2.git" || strings.Join(strs(m2["plugins"]), ",") != "gamma" {
		t.Fatalf("m2 = %v", m2)
	}
}

func strs(v any) []string {
	var out []string
	for _, e := range v.([]any) {
		out = append(out, e.(string))
	}
	return out
}

func TestExportBuildsSkillCatalogFromLockFileWithoutSyncedSkills(t *testing.T) {
	f := newFixture(t)
	f.run(t)
	sources := readJSON(t, filepath.Join(f.setup, "skills.json"))["sources"].([]any)
	if len(sources) != 2 {
		t.Fatalf("sources = %v", sources)
	}
	first, second := sources[0].(map[string]any), sources[1].(map[string]any)
	if first["source"] != "acme/skills" || second["source"] != "acme/more" {
		t.Fatalf("order = %v, %v", first["source"], second["source"])
	}
	skills := first["skills"].([]any)
	if len(skills) != 2 {
		t.Fatalf("skills = %v", skills)
	}
	tdd, sec := skills[0].(map[string]any), skills[1].(map[string]any)
	if tdd["name"] != "tdd" || tdd["description"] != "Test-driven development." {
		t.Fatalf("tdd = %v", tdd)
	}
	if sec["name"] != "second" || !strings.Contains(sec["description"].(string), "acme/skills") {
		t.Fatalf("second = %v", sec)
	}
	if d := second["skills"].([]any)[0].(map[string]any)["description"]; d != "Folded text continues here." {
		t.Fatalf("folded description = %v", d)
	}
	text, _ := os.ReadFile(filepath.Join(f.setup, "skills.json"))
	if strings.Contains(string(text), "guid-1") || strings.Contains(string(text), `"selected": false`) {
		t.Fatalf("skills.json = %s", text)
	}
}

func TestExportRefusesCredentialsAndWritesNothing(t *testing.T) {
	f := newFixture(t)
	write(t, filepath.Join(f.claude, "settings.json"), `{"env":{"SOME_VALUE":"sk-ant-`+strings.Repeat("a", 30)+`"}}`)
	code, _, errOut := f.run(t)
	if code != 1 || !strings.Contains(errOut, "credential") {
		t.Fatalf("code=%d err=%q", code, errOut)
	}
	if _, err := os.Stat(f.setup); !os.IsNotExist(err) {
		t.Fatal("setup folder was created")
	}
}

func TestExportRefusesRevealingKeyWithoutEchoingTheSecret(t *testing.T) {
	f := newFixture(t)
	write(t, filepath.Join(f.claude, "settings.json"), `{"env":{"MY_SERVICE_TOKEN":"plainvalue12345"}}`)
	code, out, errOut := f.run(t)
	if code != 1 || !strings.Contains(errOut, "credential") || strings.Contains(out+errOut, "plainvalue12345") {
		t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
	}
	if _, err := os.Stat(f.setup); !os.IsNotExist(err) {
		t.Fatal("setup folder was created")
	}
}

func TestExportReplacesStaleFiles(t *testing.T) {
	f := newFixture(t)
	write(t, filepath.Join(f.setup, "agents", "old.md"), "old")
	write(t, filepath.Join(f.setup, "statusline.js"), "old")
	f.run(t)
	if got := tree(t, f.setup); strings.Contains(got, "old.md") {
		t.Fatalf("stale agent kept: %s", got)
	}
}

func TestExportReportsMissingClaudeFolder(t *testing.T) {
	f := newFixture(t)
	f.claude = filepath.Join(f.profile, "nope")
	code, _, errOut := f.run(t)
	if code != 1 || !strings.Contains(errOut, "Claude folder not found") {
		t.Fatalf("code=%d err=%q", code, errOut)
	}
}

func TestExportDefaultsToClaudeSetupBesideNearestGoMod(t *testing.T) {
	f := newFixture(t)
	repo := t.TempDir()
	write(t, filepath.Join(repo, "go.mod"), "module example.com/x\n")
	deep := filepath.Join(repo, "cmd", "tool")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(deep)
	var out, errOut bytes.Buffer
	code := exportcli.Run([]string{"-SourceClaudeDir", f.claude, "-SkillLockPath", f.lock, "-SourceProfile", f.profile}, &out, &errOut)
	if code != 0 {
		t.Fatalf("code=%d err=%q", code, errOut.String())
	}
	if got := tree(t, filepath.Join(repo, "claude-setup")); !strings.Contains(got, "settings.json") {
		t.Fatalf("nothing exported beside go.mod: %q", got)
	}
	if _, err := os.Stat(filepath.Join(deep, "claude-setup")); err == nil {
		t.Fatal("exported into the working directory instead of the go.mod folder")
	}
}

func TestExportWithoutGoModAsksForSetupDir(t *testing.T) {
	f := newFixture(t)
	t.Chdir(t.TempDir())
	var out, errOut bytes.Buffer
	code := exportcli.Run([]string{"-SourceClaudeDir", f.claude, "-SkillLockPath", f.lock, "-SourceProfile", f.profile}, &out, &errOut)
	if code != 1 || !strings.Contains(errOut.String(), "-SetupDir") {
		t.Fatalf("code=%d err=%q", code, errOut.String())
	}
}
