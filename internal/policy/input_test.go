package policy

import (
	"testing"

	"github.com/babarot/regomark/internal/input"
)

func TestNewInputWithJudgments(t *testing.T) {
	in := testInput()
	in.Judgments = []input.Judgment{{ID: "q", Path: "docs/a.md", Line: 1, Status: input.StatusNotRun}}
	if _, err := NewInput(in); err == nil {
		t.Error("NewInput accepted an input with judgments")
	}
}

// Putting the judgments in must give what converting the whole input would,
// and leave the input without them as it was, since deny is taken from it.
func TestWithJudgments(t *testing.T) {
	judgments := []input.Judgment{
		{ID: "all", Path: "docs/a.md", Line: 1, Status: input.StatusOK, Verdict: "yes", Reason: "<two> topics", EvidenceLine: 3},
		{ID: "para", Path: "docs/a.md", Line: 3, Status: input.StatusNotRun},
	}
	whole := testInput()
	whole.Judgments = judgments
	want, err := toValue(whole)
	if err != nil {
		t.Fatal(err)
	}
	in := newInput(t)
	got, err := in.withJudgments(judgments)
	if err != nil {
		t.Fatal(err)
	}
	if got.Compare(want) != 0 {
		t.Errorf("with the judgments:\n got %v\nwant %v", got, want)
	}
	if before := newInput(t).value; in.value.Compare(before) != 0 {
		t.Errorf("the input without them changed:\n got %v\nwant %v", in.value, before)
	}
}
