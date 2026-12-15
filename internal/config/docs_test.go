package config

import (
	"os"
	"reflect"
	"regexp"
	"testing"
)

// configBlock is a ```yaml block of the doc that starts with "repo:": the config with its defaults.
var configBlock = regexp.MustCompile("(?s)```yaml\n(repo:.*?)```")

// The config blocks of README.md and SPEC.md parse, and give the defaults.
func TestDocsConfigBlocks(t *testing.T) {
	for _, doc := range []string{"../../README.md", "../../SPEC.md"} {
		data, err := os.ReadFile(doc)
		if err != nil {
			t.Fatal(err)
		}
		m := configBlock.FindSubmatch(data)
		if m == nil {
			t.Errorf("%s has no config block", doc)
			continue
		}
		cfg, err := Parse(m[1])
		if err != nil {
			t.Errorf("%s: %v", doc, err)
			continue
		}
		if want := Default(); !reflect.DeepEqual(cfg.Values(nil), want.Values(nil)) {
			t.Errorf("%s: the config block isn't the defaults:\n%s", doc, Describe(cfg.Values(nil)))
		}
	}
}
