// Package config loads ~/.config/gh-kotlin-prs/config.yml. Every key is
// optional; the defaults describe JetBrains/kotlin.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

type Config struct {
	Repo      string   `yaml:"repo"`
	Bots      []string `yaml:"bots"`
	GateBot   string   `yaml:"gateBot"`
	OwnersBot string   `yaml:"ownersBot"`
	// CherryPickBot opens the cherry-pick PRs of /cherry-pick; empty: none are looked for.
	CherryPickBot string `yaml:"cherryPickBot"`
	// ReleaseBranches matches the base branches the bot treats as release branches: no
	// coordinator there, the quality gates run on pushes to ReleaseRunPrefixes.
	ReleaseBranches string `yaml:"releaseBranches"`
	// ReleaseRunPrefixes are the branch prefixes whose pushes run a release branch's quality
	// gates; {base} is the release branch.
	ReleaseRunPrefixes []string `yaml:"releaseRunPrefixes"`
	// ReleaseTeam is the code-owner team of the release engineers, who merge a release
	// branch's PRs; empty: nobody is.
	ReleaseTeam string `yaml:"releaseTeam"`
	// Teams restricts the "Team requests" section to these team slugs. Empty means all teams.
	Teams []string `yaml:"teams"`
	// Refresh is how often the TUI refreshes in the background.
	Refresh Duration `yaml:"refresh"`
	// StartupMaxAge: the TUI starts from cached data at most this old, else it waits for GitHub.
	StartupMaxAge    Duration `yaml:"startupMaxAge"`
	RequestedTimeout Duration `yaml:"requestedTimeout"`
	// AcceptedTimeout: a dry-run or safe-merge the bot accepted (🚀) with no gate comment
	// after this long is "no response".
	AcceptedTimeout Duration `yaml:"acceptedTimeout"`
	// Icons is the symbol set: "unicode" or "ascii".
	Icons string `yaml:"icons"`
	// IssueProjects are the issue tracker projects whose IDs (KT-123) are recognized.
	IssueProjects []string `yaml:"issueProjects"`
	// IssueURL links an issue; {id} is replaced with the issue ID.
	IssueURL string `yaml:"issueURL"`
	// PRURL is where a PR's page opens; {repo} is Repo, {number} the PR number.
	PRURL string `yaml:"prURL"`
	// Hyperlinks is "auto" (when stdout is a terminal), "always" or "never".
	Hyperlinks string `yaml:"hyperlinks"`
	// Keys are the TUI's key bindings by action (Actions).
	Keys Keys `yaml:"keys"`
	// Notify configures the TUI's notifications; unset keys keep their defaults.
	Notify Notify `yaml:"notify"`
	// UpdateCheck looks for a newer release of the tool (internal/update): the plugin's menu
	// and the TUI's status bar show it, and the update event tells of it.
	UpdateCheck bool `yaml:"updateCheck"`
}

// Duration is a time.Duration written as "3m" in YAML.
type Duration time.Duration

func (d *Duration) UnmarshalYAML(node *yaml.Node) error {
	parsed, err := time.ParseDuration(node.Value)
	if err != nil {
		return fmt.Errorf("line %d: %w", node.Line, err)
	}
	*d = Duration(parsed)
	return nil
}

func Default() Config {
	return Config{
		Repo:               "JetBrains/kotlin",
		Bots:               []string{"KotlinBuild", "kotlin-safemerge", "kodee-bot"},
		GateBot:            "KotlinBuild",
		OwnersBot:          "kotlin-safemerge",
		CherryPickBot:      "KotlinBuild",
		ReleaseBranches:    `(?i)^\d+\.\d+\.\d+(?:-(?:RC|Beta)\d*)?$`,
		ReleaseRunPrefixes: []string{"rrr/{base}/", "rrrn/{base}/"},
		ReleaseTeam:        "kotlin-release",
		Refresh:            Duration(3 * time.Minute),
		StartupMaxAge:      Duration(30 * time.Minute),
		RequestedTimeout:   Duration(10 * time.Minute),
		AcceptedTimeout:    Duration(time.Hour),
		Icons:              "unicode",
		IssueProjects:      []string{"KT", "KTIJ", "KTI"},
		IssueURL:           "https://youtrack.jetbrains.com/issue/{id}",
		PRURL:              "https://github.com/{repo}/pull/{number}",
		Hyperlinks:         "auto",
		Keys:               DefaultKeys(),
		Notify:             DefaultNotify(),
		UpdateCheck:        true,
	}
}

// yamlError is yaml's own decoding error without its heading: yaml lists them under one,
// a line each. An error that wraps one keeps its text: its decoder flattens the one it
// wraps (Keys).
func yamlError(err error) error {
	typeErr, ok := err.(*yaml.TypeError)
	if !ok {
		return err
	}
	return errors.New(strings.Join(typeErr.Errors, "; "))
}

// lineBreaks escapes line breaks.
var lineBreaks = strings.NewReplacer("\r", `\r`, "\n", `\n`)

// configError is why the config doesn't load, from the file at path ("" for none), on one
// line: yaml and regexp quote values as they are, line breaks included, and the menu-bar
// plugin shows an error up to its first line break.
func configError(err error, path string) error {
	msg := "config: " + err.Error()
	if path != "" {
		msg += " (in " + path + ")"
	}
	return errors.New(lineBreaks.Replace(msg))
}

// DefaultPath is $XDG_CONFIG_HOME/gh-kotlin-prs/config.yml, falling back to ~/.config.
func DefaultPath() string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "gh-kotlin-prs", "config.yml")
}

// Load reads the file at path over the defaults. A missing file is not an error.
func Load(path string) (Config, error) {
	cfg := Default()
	if path == "" {
		return cfg, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	cfg, err = parse(data)
	if err != nil {
		return cfg, configError(err, path)
	}
	return cfg, nil
}

// Parse decodes YAML over the defaults.
func Parse(data []byte) (Config, error) {
	cfg, err := parse(data)
	if err != nil {
		return cfg, configError(err, "")
	}
	return cfg, nil
}

// parse is Parse with errors that don't say they're the config's.
func parse(data []byte) (Config, error) {
	cfg := Default()
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return cfg, yamlError(err)
	}
	if _, _, ok := strings.Cut(cfg.Repo, "/"); !ok {
		return cfg, fmt.Errorf("repo must be owner/name, got %q", cfg.Repo)
	}
	if _, err := regexp.Compile(cfg.ReleaseBranches); err != nil {
		return cfg, fmt.Errorf("releaseBranches: %w", err)
	}
	for _, p := range cfg.ReleaseRunPrefixes {
		if !strings.Contains(p, "{base}") {
			return cfg, fmt.Errorf("releaseRunPrefixes must contain {base}, got %q", p)
		}
	}
	if cfg.Refresh <= 0 {
		return cfg, fmt.Errorf("refresh must be positive, got %s", time.Duration(cfg.Refresh))
	}
	if cfg.StartupMaxAge < 0 {
		return cfg, fmt.Errorf("startupMaxAge must not be negative, got %s", time.Duration(cfg.StartupMaxAge))
	}
	if cfg.Icons != "unicode" && cfg.Icons != "ascii" {
		return cfg, fmt.Errorf("icons must be unicode or ascii, got %q", cfg.Icons)
	}
	for i, p := range cfg.IssueProjects {
		if !projectName.MatchString(p) {
			return cfg, fmt.Errorf("issueProjects: %q is not a project key like KT", p)
		}
		cfg.IssueProjects[i] = strings.ToUpper(p)
	}
	if !ValidHyperlinks(cfg.Hyperlinks) {
		return cfg, fmt.Errorf("hyperlinks must be auto, always or never, got %q", cfg.Hyperlinks)
	}
	if !strings.Contains(cfg.IssueURL, "{id}") {
		return cfg, fmt.Errorf("issueURL must contain {id}, got %q", cfg.IssueURL)
	}
	if !strings.Contains(cfg.PRURL, "{number}") {
		return cfg, fmt.Errorf("prURL must contain {number}, got %q", cfg.PRURL)
	}
	if u, err := url.Parse(cfg.PRLink(1)); err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "" {
		return cfg, fmt.Errorf("prURL must be an http or https URL, got %q", cfg.PRURL)
	}
	if err := cfg.Keys.validate(); err != nil {
		return cfg, err
	}
	if err := cfg.Notify.validate(); err != nil {
		return cfg, err
	}
	return cfg, nil
}

var projectName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*$`)

// matchNothing is the pattern of an empty issueProjects: a class no character is in.
var matchNothing = regexp.MustCompile(`[^\s\S]`)

// ValidHyperlinks reports whether v is a hyperlinks mode.
func ValidHyperlinks(v string) bool { return v == "auto" || v == "always" || v == "never" }

// IssuePattern matches issue IDs of the configured projects, case-insensitively:
// group 1 is the project, group 2 the number.
func (c Config) IssuePattern() *regexp.Regexp {
	if len(c.IssueProjects) == 0 {
		return matchNothing
	}
	return regexp.MustCompile(`(?i)\b(` + c.projects() + `)-(\d+)\b`)
}

// TrailerPattern matches issue trailers in commit messages, one per line: `^KT-123`,
// optionally followed by a resolution (`^KT-123 Fixed`). Group 1 is the ID, group 2
// the resolution.
func (c Config) TrailerPattern() *regexp.Regexp {
	if len(c.IssueProjects) == 0 {
		return matchNothing
	}
	return regexp.MustCompile(`(?im)^\^((?:` + c.projects() + `)-\d+)(?:[ \t]+([A-Za-z]+))?[ \t]*\r?$`)
}

// projects is the alternation of the project keys, longest first so KTIJ-1 isn't read as KTI.
func (c Config) projects() string {
	projects := slices.Clone(c.IssueProjects)
	slices.SortFunc(projects, func(a, b string) int { return len(b) - len(a) })
	for i, p := range projects {
		projects[i] = regexp.QuoteMeta(p)
	}
	return strings.Join(projects, "|")
}

// IssueLink is the URL of an issue.
func (c Config) IssueLink(id string) string {
	return strings.ReplaceAll(c.IssueURL, "{id}", id)
}

// PRLink is where PR number's page opens (PRURL).
func (c Config) PRLink(number int) string {
	return strings.NewReplacer("{repo}", c.Repo, "{number}", strconv.Itoa(number)).Replace(c.PRURL)
}

// IsReleaseBranch reports whether branch is a release branch (ReleaseBranches); none with
// an empty or invalid pattern.
func (c Config) IsReleaseBranch(branch string) bool {
	if c.ReleaseBranches == "" {
		return false
	}
	re, err := regexp.Compile(c.ReleaseBranches)
	return err == nil && re.MatchString(branch)
}

// ReleaseRunBranch reports whether pushes to branch run the quality gates of the release
// branch base (ReleaseRunPrefixes).
func (c Config) ReleaseRunBranch(branch, base string) bool {
	return slices.ContainsFunc(c.ReleaseRunPrefixes, func(p string) bool {
		return strings.HasPrefix(branch, strings.ReplaceAll(p, "{base}", base))
	})
}

// ReleaseRunPrefixesOf are ReleaseRunPrefixes for the release branch base.
func (c Config) ReleaseRunPrefixesOf(base string) []string {
	out := make([]string, len(c.ReleaseRunPrefixes))
	for i, p := range c.ReleaseRunPrefixes {
		out[i] = strings.ReplaceAll(p, "{base}", base)
	}
	return out
}

func (c Config) Owner() string {
	owner, _, _ := strings.Cut(c.Repo, "/")
	return owner
}

func (c Config) Name() string {
	_, name, _ := strings.Cut(c.Repo, "/")
	return name
}

// IsBot reports whether login belongs to a bot: one of Bots, or any `*[bot]` app account.
// GitHub spells app logins with and without the `[bot]` suffix depending on the field.
func (c Config) IsBot(login string) bool {
	if strings.HasSuffix(login, "[bot]") {
		return true
	}
	for _, bot := range c.Bots {
		if strings.EqualFold(bot, login) {
			return true
		}
	}
	return false
}

// SameLogin compares logins case-insensitively, ignoring the `[bot]` suffix.
func SameLogin(a, b string) bool {
	return strings.EqualFold(strings.TrimSuffix(a, "[bot]"), strings.TrimSuffix(b, "[bot]"))
}
