package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/babarot/regomark/internal/config"
	"github.com/babarot/regomark/internal/input"
)

// readmeExample returns the first code block of the language lang right under
// the heading in README.md.
func readmeExample(t *testing.T, heading, lang string) string {
	t.Helper()
	blocks, _, _, err := input.Parse([]byte(read(t, filepath.Join("..", "..", "README.md"))))
	if err != nil {
		t.Fatal(err)
	}
	level, title, _ := strings.Cut(heading, " ")
	in := false
	for _, b := range blocks {
		if b.Kind == "heading" {
			in = b.Level == len(level) && b.Text == title
		}
		if in && b.Kind == "code" && b.Lang == lang {
			return b.Text
		}
	}
	t.Fatalf("README.md has no %q code block under %q", lang, heading)
	return ""
}

func TestReadmeUsage(t *testing.T) {
	_, rest, _ := strings.Cut(usage, "Usage:\n")
	synopsis, _, _ := strings.Cut(rest, "\n\n")
	want := strings.ReplaceAll("\n"+synopsis+"\n", "\n  ", "\n")[1:]
	if got := readmeExample(t, "## Usage", ""); got != want {
		t.Errorf("README.md:\n%s\nregomark --help:\n%s", got, want)
	}
}

func TestReadmeInput(t *testing.T) {
	example := []byte(readmeExample(t, "### Input", "json"))
	dec := json.NewDecoder(bytes.NewReader(example))
	dec.DisallowUnknownFields()
	var in input.Input
	if err := dec.Decode(&in); err != nil {
		t.Fatal(err)
	}
	if err := input.Validate(&in); err != nil {
		t.Error(err)
	}
	// Encoded again, it has every field, so one the example lacks shows up
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var got, want any
	if err := json.Unmarshal(example, &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("README.md:\n%s\nwith every field:\n%s", example, b)
	}
}

// TestReadmePolicies runs the configuration and the policies of README.md on a
// small repository.
func TestReadmePolicies(t *testing.T) {
	isolateGit(t)
	example := readmeExample(t, "### Configuration", "yaml")
	cfg, err := config.Parse([]byte(example))
	if err != nil {
		t.Fatal(err)
	}
	// The second example adds to the policy set of the first, and reports a
	// rule of its own
	const ids = `rule_ids := {"ADR001"}`
	policy := readmeExample(t, "### Policies", "rego")
	if !strings.Contains(policy, ids) {
		t.Fatalf("the policy in README.md does not have %s", ids)
	}
	policy = strings.Replace(policy, ids, `rule_ids := {"ADR001", "ADR015"}`, 1)
	questions := "package adr\n\n" + readmeExample(t, "### Asking questions", "rego")

	root := t.TempDir()
	for name, content := range map[string]string{
		".regomark.yaml":                example,
		cfg.Policy + "/name.rego":       policy,
		cfg.Policy + "/detail.rego":     questions,
		cfg.Documents.Dir + "/001-a.md": "# A\n\n## Decision\n\nCall cache.Store.\n",
		cfg.Documents.Dir + "/b.md":     "# B\n",
		"deploy/action.yml":             "name: deploy\n",
	} {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		write(t, p, content)
	}
	git(t, root, "init", "-q")

	regomark := func(want int, args ...string) string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if code := Run(context.Background(), args, root, &stdout, &stderr); code != want {
			t.Fatalf("regomark %s: exit code = %d, want %d\n%s", strings.Join(args, " "), code, want, stderr.String())
		}
		return stdout.String()
	}
	var asked struct {
		Questions []struct{ Key string }
	}
	if err := json.Unmarshal([]byte(regomark(ExitOK, "questions")), &asked); err != nil {
		t.Fatal(err)
	}
	if len(asked.Questions) != 1 {
		t.Fatalf("%d questions, want 1", len(asked.Questions))
	}
	answers := filepath.Join(t.TempDir(), "answers.json")
	write(t, answers, `{"answers": [{"key": "`+asked.Questions[0].Key+`", "verdict": "yes", "reason": "It names cache.Store.", "evidence_line": 5}]}`)
	got := regomark(ExitDeny, "check", "--judgments", answers)
	want := "docs/adr/001-a.md:5: warning: [ADR015] It names cache.Store.\n" +
		"docs/adr/b.md:1: [ADR001] the file name must be NNN-title.md\n"
	if got != want {
		t.Errorf("stdout:\n%s\nwant:\n%s", got, want)
	}
}
