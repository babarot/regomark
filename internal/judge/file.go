package judge

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/babarot/regomark/internal/input"
	"github.com/babarot/regomark/internal/policy"
)

// Questions is what regomark questions prints: every question with the
// prompt judge.command would get, for a judge that is not a command run per
// question, such as an agent in a CI job.
type Questions struct {
	PromptVersion int                `json:"prompt_version"`
	AnswerSchema  json.RawMessage    `json:"answer_schema"`
	Questions     []ExportedQuestion `json:"questions"`
}

// ExportedQuestion is one question as written out. An answer names it by
// Key, which changes whenever what it sends does.
type ExportedQuestion struct {
	Key    string `json:"key"`
	ID     string `json:"id"`
	Path   string `json:"path"`
	Line   int    `json:"line"`
	Prompt string `json:"prompt"`
}

// Export returns the questions about the documents in sources, as written
// out. Questions that send the same have the same key, and only the first of
// them is written: its answer applies to them all.
func Export(qs []policy.Question, sources map[string][]byte) (*Questions, error) {
	out := &Questions{PromptVersion: PromptVersion, AnswerSchema: json.RawMessage(AnswerSchema), Questions: []ExportedQuestion{}}
	written := map[string]bool{}
	for _, q := range qs {
		src, ok := sources[q.Path]
		if !ok {
			return nil, fmt.Errorf("no source for %s", q.Path)
		}
		prompt, _, err := Prompt(q, src)
		if err != nil {
			return nil, err
		}
		key := Key(prompt)
		if written[key] {
			continue
		}
		written[key] = true
		out.Questions = append(out.Questions, ExportedQuestion{Key: key, ID: q.ID, Path: q.Path, Line: q.Line, Prompt: prompt})
	}
	return out, nil
}

// FileStats counts what reading a file of answers found.
type FileStats struct {
	Questions int // questions asked about
	Answered  int // answered by the file
	Failed    int // not answered, or answered with something that is not an answer
	Unmatched int // answers in the file that match no question
	Keyless   int // entries in the file without a key, which are ignored
	// Unreadable is why the file as a whole could not be read as answers,
	// which does not stop the check.
	Unreadable error
}

// FromFile answers the questions from data, a file of answers named name:
//
//	{"answers": [{"key": "sha256:...", "verdict": "yes", "reason": "...", "evidence_line": 16}]}
//
// An answer applies to every question with its key, which comes from what
// the question sends: if a document or a policy has changed since the
// questions were written out, the old answer matches nothing. A question
// without an answer is provider_failed, and one whose answer is not shaped as
// one, or that has answers that differ, invalid_answer.
//
// A judge writes the file, so nothing in it is an error: when it cannot be
// read as answers, every question is invalid_answer, and the stats say why.
// FromFile fails only when a question does not fit its source.
func FromFile(qs []policy.Question, sources map[string][]byte, data []byte, name string) ([]input.Judgment, FileStats, error) {
	stats := FileStats{Questions: len(qs)}
	entries, err := decodeFile(data)
	if err != nil {
		stats.Unreadable = fmt.Errorf("%s is not a file of answers: %w", name, err)
	}
	byKey := map[string][]byte{}
	differ := map[string]bool{} // the keys with answers that differ
	for _, raw := range entries {
		key, answer, ok := splitKey(raw)
		if !ok {
			stats.Keyless++
			continue
		}
		if first, dup := byKey[key]; dup {
			if !bytes.Equal(first, answer) {
				differ[key] = true
			}
			continue
		}
		byKey[key] = answer
	}

	judgments := make([]input.Judgment, len(qs))
	used := map[string]bool{}
	for i, q := range qs {
		judgments[i] = input.Judgment{ID: q.ID, Path: q.Path, Line: q.Line}
		src, ok := sources[q.Path]
		if !ok {
			return nil, FileStats{}, fmt.Errorf("no source for %s", q.Path)
		}
		prompt, sent, err := Prompt(q, src)
		if err != nil {
			return nil, FileStats{}, err
		}
		key := Key(prompt)
		raw, ok := byKey[key]
		if ok {
			used[key] = true
		}
		var a Answer
		switch {
		case stats.Unreadable != nil:
			err = stats.Unreadable
		case !ok:
			judgments[i].Status, judgments[i].Error = input.StatusFailed, "no answer in "+name
			stats.Failed++
			continue
		case differ[key]:
			err = fmt.Errorf("more than one answer in %s, and they differ", name)
		default:
			a, err = checkAnswer(raw, sent)
		}
		if err != nil {
			judgments[i].Status, judgments[i].Error = input.StatusInvalidAnswer, err.Error()
			stats.Failed++
			continue
		}
		setAnswer(&judgments[i], a)
		stats.Answered++
	}
	stats.Unmatched = len(byKey) - len(used)
	return judgments, stats, nil
}

// decodeFile returns the entries of a file of answers. Fields other than
// answers, and anything after the JSON, are ignored.
func decodeFile(data []byte) ([]json.RawMessage, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, errors.New("it is empty")
	}
	var file struct {
		Answers []json.RawMessage `json:"answers"`
	}
	err := json.NewDecoder(bytes.NewReader(data)).Decode(&file)
	if _, ok := errors.AsType[*json.UnmarshalTypeError](err); ok || err == nil && file.Answers == nil {
		return nil, errors.New(`it is not {"answers": [...]}`)
	}
	return file.Answers, err
}

// splitKey splits an entry of a file of answers into the key and the answer,
// whose fields are put in order so that two answers can be compared. It
// reports false for an entry without a key.
func splitKey(raw json.RawMessage) (string, []byte, bool) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return "", nil, false
	}
	var key string
	if err := json.Unmarshal(fields["key"], &key); err != nil || key == "" {
		return "", nil, false
	}
	delete(fields, "key")
	answer, err := json.Marshal(fields)
	return key, answer, err == nil
}
