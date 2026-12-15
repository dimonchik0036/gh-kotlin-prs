package classify

import (
	"testing"

	"github.com/dimonchik0036/gh-kotlin-prs/internal/model"
)

// The PR's page, its links to that page and a cherry-pick's original open at prURL; its URL
// stays GitHub's.
func TestWebURL(t *testing.T) {
	c := testClassifier()
	c.Config.PRURL = "https://review.example.org/#/{repo}/pull/{number}"
	pr := c.PR(cherryPick(me).mergeable("CONFLICTING").build(), model.SectionMine)
	if pr.URL != "https://github.com/JetBrains/kotlin/pull/1" || pr.WebURL != "https://review.example.org/#/JetBrains/kotlin/pull/1" ||
		pr.Web() != pr.WebURL {
		t.Errorf("url %q, web %q", pr.URL, pr.WebURL)
	}
	if r := pr.PrimaryReason(); r.Text != "conflicts with 2.5.0, rebase" || r.URL != pr.WebURL {
		t.Errorf("reason = %+v", r)
	}
	if o := pr.CherryPickOf; o == nil || o.URL != "https://github.com/JetBrains/kotlin/pull/5" ||
		o.WebURL != "https://review.example.org/#/JetBrains/kotlin/pull/5" || o.Web() != o.WebURL {
		t.Errorf("original = %+v", o)
	}

	// By default it's GitHub's page.
	def := testClassifier().PR(readyPR().mergeable("CONFLICTING").build(), model.SectionMine)
	if def.WebURL != "https://github.com/JetBrains/kotlin/pull/1" || def.PrimaryReason().URL != def.WebURL {
		t.Errorf("default: web %q, reason %+v", def.WebURL, def.PrimaryReason())
	}
}
