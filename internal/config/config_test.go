package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestDefaults(t *testing.T) {
	cfg, err := Load(filepath.Join(t.TempDir(), "missing.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Repo != "JetBrains/kotlin" || cfg.Owner() != "JetBrains" || cfg.Name() != "kotlin" {
		t.Errorf("repo = %q", cfg.Repo)
	}
	if cfg.GateBot != "KotlinBuild" || cfg.OwnersBot != "kotlin-safemerge" {
		t.Errorf("bots = %q, %q", cfg.GateBot, cfg.OwnersBot)
	}
	if time.Duration(cfg.Refresh) != 3*time.Minute || time.Duration(cfg.RequestedTimeout) != 10*time.Minute || cfg.Icons != "unicode" {
		t.Errorf("durations = %v, %v", cfg.Refresh, cfg.RequestedTimeout)
	}
}

func TestParsePartial(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yml")
	if err := os.WriteFile(path, []byte("teams: [kotlin-analysis-api]\nrequestedTimeout: 15m\nicons: ascii\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cfg.Teams, []string{"kotlin-analysis-api"}) || time.Duration(cfg.RequestedTimeout) != 15*time.Minute || cfg.Icons != "ascii" {
		t.Errorf("cfg = %+v", cfg)
	}
	if cfg.Repo != "JetBrains/kotlin" || time.Duration(cfg.Refresh) != 3*time.Minute {
		t.Errorf("unset keys lost their defaults: %+v", cfg)
	}
}

func TestParseErrors(t *testing.T) {
	for _, data := range []string{"refresh: soon\n", "refresh: 0s\n", "startupMaxAge: -1m\n", "repo: kotlin\n", "bots: {\n", "icons: emoji\n", "issueProjects: [KT-1]\n", "issueURL: https://example.org/\n", "prURL: https://example.org/{repo}\n", "prURL: example.org/pull/{number}\n", "prURL: 'https:///pull/{number}'\n", "prURL: 'https://:443/pull/{number}'\n", "prURL: 'ftp://example.org/{number}'\n", "prURL: 'https://exa mple.org/{number}'\n", "hyperlinks: sometimes\n", "releaseBranches: '('\n", "releaseRunPrefixes: [rrr/]\n"} {
		if _, err := Parse([]byte(data)); err == nil {
			t.Errorf("Parse(%q) succeeded", data)
		}
	}
}

// A config that doesn't load says why and then which file it is, on one line, yaml's errors
// included.
func TestLoadErrors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yml")
	for data, want := range map[string]string{
		"prURL: 'https://a.org/{number}'\nprURL: 'https://b.org/{number}'\n": `line 2: mapping key "prURL" already defined at line 1`,
		"teams: {a: b}\nicons: [x]\n":                                        "line 1: cannot unmarshal !!map into []string; line 2: cannot unmarshal !!seq into string",
		"refresh: soon\n":                                                    `line 1: time: invalid duration "soon"`,
		"bots: {\n":                                                          "yaml: line 1: did not find expected node content",
		"icons: emoji\n":                                                     `icons must be unicode or ascii, got "emoji"`,
		"keys: {copy: c, open: c}\n":                                         `keys: "c" is bound to both open and copy`,
		"notify: {events: [nope]}\n":                                         `notify: unknown event "nope"`,
		// A decoder's own context stays, and a value's line break doesn't end the line.
		"keys: {copy: [{a: b}], refresh: [r]}\n": "line 1: keys: copy: line 1: cannot unmarshal !!map into string",
		"notify: {bell: \"on\\nno\"}\n":          "line 1: cannot unmarshal !!str `on\\nno` into bool",
		"notify: {bell: !!bool \"on\\nno\"}\n":   "yaml: cannot decode !!str `on\\nno` as a !!bool",
		"releaseBranches: \"x\\n(\"\n":           "releaseBranches: error parsing regexp: missing closing ): `x\\n(`",
	} {
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := Load(path)
		if want := "config: " + want + " (in " + path + ")"; err == nil || err.Error() != want {
			t.Errorf("%q: %v, want %q", data, err, want)
		}
		_, err = Parse([]byte(data))
		if want := "config: " + want; err == nil || err.Error() != want {
			t.Errorf("Parse(%q): %v, want %q", data, err, want)
		}
	}
	// Nor does one in the file's name.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a\nb.yml"), []byte("icons: emoji\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Load(filepath.Join(dir, "a\nb.yml"))
	if want := `config: icons must be unicode or ascii, got "emoji" (in ` + dir + `/a\nb.yml)`; err == nil || err.Error() != want {
		t.Errorf("a line break in the name: %v, want %q", err, want)
	}
}

// The defaults are the bot's: its release-branch regex, and the prefixes TeamCity's release
// project triggers its quality gates on.
func TestReleaseBranches(t *testing.T) {
	cfg := Default()
	for branch, want := range map[string]bool{
		"2.5.0": true, "2.4.20": true, "2.5.0-Beta1": true, "2.5.0-RC": true, "2.5.0-rc2": true,
		"master": false, "1.9": false, "kt-261": false, "rrr/2.5.0/x": false, "2.5.0-M1": false,
	} {
		if got := cfg.IsReleaseBranch(branch); got != want {
			t.Errorf("IsReleaseBranch(%q) = %v, want %v", branch, got, want)
		}
	}
	for branch, want := range map[string]bool{
		"rrr/2.5.0/alice_user/fix": true, "rrrn/2.5.0/perf/fix": true,
		"rrr/2.5.20/fix": false, "rr/fix": false, "alice_user/fix": false, "rrr/2.5.0": false,
	} {
		if got := cfg.ReleaseRunBranch(branch, "2.5.0"); got != want {
			t.Errorf("ReleaseRunBranch(%q, 2.5.0) = %v, want %v", branch, got, want)
		}
	}
	if got := cfg.ReleaseRunPrefixesOf("2.5.0"); !slices.Equal(got, []string{"rrr/2.5.0/", "rrrn/2.5.0/"}) {
		t.Errorf("ReleaseRunPrefixesOf = %q", got)
	}
	if (Config{}).IsReleaseBranch("2.5.0") {
		t.Error("an empty pattern matches")
	}
}

func TestIsBot(t *testing.T) {
	cfg := Default()
	for login, want := range map[string]bool{
		"KotlinBuild":           true,
		"kotlin-safemerge":      true,
		"kotlin-safemerge[bot]": true,
		"kodee-bot":             true,
		"dependabot[bot]":       true,
		"dimonchik0036":         false,
	} {
		if got := cfg.IsBot(login); got != want {
			t.Errorf("IsBot(%q) = %v", login, got)
		}
	}
	if !SameLogin("kotlin-safemerge[bot]", "Kotlin-SafeMerge") {
		t.Error("SameLogin ignores case and the [bot] suffix")
	}
}

func TestIssues(t *testing.T) {
	cfg := Default()
	re := cfg.IssuePattern()
	for text, want := range map[string]string{
		"KT-123: Fix":          "KT-123",
		"rr/x/kt-990007-value": "kt-990007",
		"KTIJ-35000 in IDE":    "KTIJ-35000",
		"KTI-2 infra":          "KTI-2",
		"MKT-1 isn't one":      "",
		"KT-12x isn't either":  "",
	} {
		if got := re.FindString(text); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
	if got := cfg.IssueLink("KT-123"); got != "https://youtrack.jetbrains.com/issue/KT-123" {
		t.Errorf("IssueLink = %q", got)
	}
	if got := cfg.PRLink(42); got != "https://github.com/JetBrains/kotlin/pull/42" {
		t.Errorf("PRLink = %q", got)
	}
	custom, err := Parse([]byte("issueProjects: [abc]\nissueURL: https://example.org/browse/{id}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(custom.IssueProjects, []string{"ABC"}) || custom.IssuePattern().FindString("abc-7 kt-1") != "abc-7" {
		t.Errorf("custom projects = %q", custom.IssueProjects)
	}
	web, err := Parse([]byte("repo: o/r\nprURL: https://review.example.org/#/{repo}/pull/{number}\n"))
	if err != nil || web.PRLink(7) != "https://review.example.org/#/o/r/pull/7" {
		t.Errorf("custom prURL: %v, %q", err, web.PRLink(7))
	}
	none, err := Parse([]byte("issueProjects: []\n"))
	if err != nil || none.IssuePattern().MatchString("KT-1 x") || none.TrailerPattern().MatchString("^KT-1 Fixed\n") || none.IssuePattern().MatchString("") {
		t.Errorf("empty issueProjects: %v, matches", err)
	}
}

func TestKeys(t *testing.T) {
	cfg, err := Parse([]byte("keys: {copy: c, refresh: [r, F5], build: B}\n"))
	if err != nil {
		t.Fatal(err)
	}
	for action, want := range map[string][]string{"copy": {"c"}, "refresh": {"r", "F5"}, "build": {"B"}, "quit": {"q"}, "help": {"?"}} {
		if got := cfg.Keys[action]; !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", action, got, want)
		}
	}
	defaults := Default()
	if err := defaults.Keys.validate(); err != nil {
		t.Errorf("the defaults: %v", err)
	}
	for data, want := range map[string]string{
		"keys: {paste: p}\n":         `unknown action "paste"`,
		"keys: {copy: b}\n":          `"b" is bound to both build and copy`,
		"keys: {refresh: [r, r]}\n":  `refresh lists "r" twice`,
		"keys: {refresh: []}\n":      "refresh has no key",
		"keys: {quit: ctrl+c}\n":     "ctrl+c always quits",
		"keys: {copy: {a: b}}\n":     "copy must be a key or a list of keys",
		"keys: [copy]\n":             "keys must map actions to keys",
		"keys: {copy: \"\"}\n":       `"" is not a key name`,
		"keys: {copy: c, open: c}\n": `"c" is bound to both open and copy`,
		// A config older than the review and super approvers' keys must rebind one.
		"keys: {refresh: U}\n": `"U" is bound to both`,
	} {
		if _, err := Parse([]byte(data)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", data, err, want)
		}
	}
}

func TestNotify(t *testing.T) {
	cfg, err := Parse([]byte("notify: {bell: true, events: [runFailed, merged], command: [notify-send, '{title}', '{body}']}\n"))
	if err != nil {
		t.Fatal(err)
	}
	n := cfg.Notify
	if !n.Bell || !slices.Equal(n.Events, []string{"runFailed", "merged"}) || n.Terminal != "auto" || n.Timeout != Duration(10*time.Second) ||
		!slices.Equal(n.Command, []string{"notify-send", "{title}", "{body}"}) || !n.Swiftbar {
		t.Errorf("notify = %+v", n)
	}
	// swiftbar off leaves the other keys at their defaults.
	off, err := Parse([]byte("notify: {swiftbar: false}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if off.Notify.Swiftbar || off.Notify.Terminal != "auto" || len(off.Notify.Events) != len(NotifyEvents) {
		t.Errorf("swiftbar: false = %+v", off.Notify)
	}
	if _, err := Parse([]byte("notify: {swiftbar: sometimes}\n")); err == nil {
		t.Error("swiftbar: sometimes parsed")
	}
	defaults := Default()
	if len(defaults.Notify.Events) != len(NotifyEvents) || defaults.Notify.validate() != nil || !defaults.Notify.Swiftbar {
		t.Errorf("defaults %+v", defaults.Notify)
	}
	for data, want := range map[string]string{
		"notify: {events: [ping]}\n":           `unknown event "ping"`,
		"notify: {events: [merged, merged]}\n": `"merged" listed twice`,
		"notify: {terminal: osc8}\n":           "terminal must be one of auto, osc9, osc777, osc99, none",
		"notify: {timeout: 0s}\n":              "timeout must be positive",
		"notify: {command: ['', x]}\n":         "command must start with a program",
	} {
		if _, err := Parse([]byte(data)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", data, err, want)
		}
	}
}

// With only HOME set, as under SwiftBar, the config is ~/.config/gh-kotlin-prs/config.yml.
func TestDefaultPath(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "/Users/alice_user")
	if got := DefaultPath(); got != "/Users/alice_user/.config/gh-kotlin-prs/config.yml" {
		t.Errorf("DefaultPath() = %q", got)
	}
	t.Setenv("XDG_CONFIG_HOME", "/tmp/xdg")
	if got := DefaultPath(); got != "/tmp/xdg/gh-kotlin-prs/config.yml" {
		t.Errorf("DefaultPath() = %q", got)
	}
}
