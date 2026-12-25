// Package cli is the regomark command line.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/babarot/regomark/internal/config"
	"github.com/babarot/regomark/internal/gitrepo"
	"github.com/babarot/regomark/internal/input"
	"github.com/babarot/regomark/internal/judge"
	"github.com/babarot/regomark/internal/policy"
	"github.com/babarot/regomark/internal/report"
	"github.com/babarot/regomark/internal/version"
)

// Exit codes.
const (
	ExitOK          = 0   // no deny
	ExitDeny        = 1   // at least one deny
	ExitError       = 2   // the check could not be done
	ExitInterrupted = 130 // SIGINT or SIGTERM stopped it; no results are printed
)

// The limit for evaluating the policies, as a flag and in the environment.
const (
	evalTimeoutFlag = "eval-timeout"
	evalTimeoutEnv  = "REGOMARK_EVAL_TIMEOUT"
)

const usage = `Usage:
  regomark check [--config .regomark.yaml] [--format text|pretty|github|json|sarif] [--judge | --no-judge | --judgments FILE] [--` + evalTimeoutFlag + ` DURATION]
  regomark dump [--config .regomark.yaml] [--judge | --judgments FILE] [--` + evalTimeoutFlag + ` DURATION]
  regomark questions [--config .regomark.yaml] [--` + evalTimeoutFlag + ` DURATION]
  regomark --version

check evaluates the policies against the documents and reports the
violations; it exits 1 if any is a deny, and 2 if the check cannot be done.
Interrupted by SIGINT or SIGTERM, every command exits 130 without results.
With --judge, or REGOMARK_JUDGE=on in the environment, it asks the policies'
questions with judge.command; --no-judge does not, whatever the environment.
With --judgments, it takes the answers from FILE instead. The default of
--format is pretty at a terminal and text otherwise.
dump prints the input the policies receive, as JSON; with --judge or
--judgments, the judgments are in it.
questions prints the policies' questions with their prompts, as JSON, for a
judge that writes the answers to a file for --judgments.
With --` + evalTimeoutFlag + `, or ` + evalTimeoutEnv + ` in the environment, a command
whose evaluations of the policies take longer than DURATION in all, such as
30s, exits 2. The time judge.command takes does not count.

Paths, --config included, are relative to the root of the git repository,
so regomark gives the same result from any directory in it. --config,
--judgments and judge.cache take an absolute path too.
`

// Run runs regomark with the arguments (without the program name) in the
// directory dir, and returns the exit code. Once ctx is canceled, it stops
// without printing results.
func Run(ctx context.Context, args []string, dir string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return ExitError
	}
	var err error
	switch args[0] {
	case "check":
		var denied bool
		denied, err = check(ctx, args[1:], dir, stdout, stderr)
		if err == nil && denied {
			return ExitDeny
		}
	case "dump":
		err = dump(ctx, args[1:], dir, stdout, stderr)
	case "questions":
		err = questions(ctx, args[1:], dir, stdout, stderr)
	case "--version":
		if len(args) > 1 {
			err = errUsage
			break
		}
		_, err = fmt.Fprintln(stdout, "regomark", version.String())
	case "-h", "-help", "--help", "help":
		fmt.Fprint(stdout, usage)
		return ExitOK
	default:
		err = fmt.Errorf("unknown command %q", args[0])
		fmt.Fprint(stderr, usage)
	}
	switch {
	case err == nil:
		return ExitOK
	case errors.Is(err, flag.ErrHelp):
		fmt.Fprint(stdout, usage)
		return ExitOK
	case errors.Is(err, errUsage):
		fmt.Fprint(stderr, usage)
		return ExitError
	case ctx.Err() != nil:
		// err only says what the interruption stopped
		warn(stderr, "regomark: interrupted")
		return ExitInterrupted
	default:
		if _, ok := errors.AsType[*policy.TimeoutError](err); ok {
			err = fmt.Errorf("%w, the limit set with --%s or %s", err, evalTimeoutFlag, evalTimeoutEnv)
		}
		warn(stderr, "regomark: %v", err)
		return ExitError
	}
}

var errUsage = errors.New("usage")

func newFlagSet(name string, stderr io.Writer) (*flag.FlagSet, *string) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {} // Run prints usage, which describes the flags
	cfg := fs.String("config", config.DefaultPath, "")
	fs.String(evalTimeoutFlag, "", "")
	return fs, cfg
}

func parse(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return err
		}
		return errUsage // the flag package has said what was wrong
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("%s: unexpected argument %q", fs.Name(), fs.Arg(0))
	}
	return nil
}

// flagGiven reports whether the user gave the flag, be it with its default
// value.
func flagGiven(fs *flag.FlagSet, name string) bool {
	given := false
	fs.Visit(func(f *flag.Flag) { given = given || f.Name == name })
	return given
}

// evalTimeout returns the limit for evaluating the policies: of the flag, or
// else of the environment, or 0 for none. The configuration cannot set it,
// since it comes with the policies that the limit is there for.
func evalTimeout(fs *flag.FlagSet, env string) (time.Duration, error) {
	parse := func(s string) (time.Duration, bool) {
		d, err := time.ParseDuration(s)
		return d, err == nil && d > 0
	}
	if flagGiven(fs, evalTimeoutFlag) {
		s := fs.Lookup(evalTimeoutFlag).Value.String()
		d, ok := parse(s)
		if !ok {
			return 0, fmt.Errorf("--%s: %q is not a positive duration such as 30s", evalTimeoutFlag, s)
		}
		return d, nil
	}
	if env == "" {
		return 0, nil
	}
	d, ok := parse(env)
	if !ok {
		return 0, fmt.Errorf("%s is %q; set it to a positive duration such as 30s, or unset it", evalTimeoutEnv, env)
	}
	return d, nil
}

// load finds the repository root from dir, reads the configuration and builds
// the input, validated. given is whether the user named cfgPath.
func load(dir, cfgPath string, given bool) (string, *config.Config, *input.Input, error) {
	root, err := gitrepo.Root(dir)
	if err != nil {
		return "", nil, nil, err
	}
	cfg, err := loadConfig(root, cfgPath, given)
	if err != nil {
		return "", nil, nil, err
	}
	in, err := input.Build(root, cfg)
	if err != nil {
		return "", nil, nil, err
	}
	if err := input.Validate(in); err != nil {
		return "", nil, nil, err
	}
	return root, cfg, in, nil
}

// loadPolicies loads the policy set, and converts the input, which load has
// validated, for its evaluations. A timeout other than 0 limits them.
func loadPolicies(root string, cfg *config.Config, in *input.Input, timeout time.Duration) (*policy.Set, *policy.Input, error) {
	set, err := policy.Load(root, cfg.Policy, cfg.Entrypoint)
	if err != nil {
		return nil, nil, err
	}
	set.LimitEval(timeout)
	pin, err := policy.NewInput(in)
	if err != nil {
		return nil, nil, err
	}
	return set, pin, nil
}

// loadConfig reads the configuration file at name, relative to root unless
// absolute. One the user has not named comes with the repository, which may
// not be the user's own, so it must be a file of the repository: an error in
// what is not a configuration would print some of it.
func loadConfig(root, name string, given bool) (*config.Config, error) {
	file := name
	if !given {
		real, err := gitrepo.Resolve(root, name)
		const hint = "a file given with --config may be anywhere"
		switch {
		case errors.Is(err, gitrepo.ErrOutside):
			return nil, fmt.Errorf("config: %s resolves to a path outside the repository; %s", name, hint)
		case errors.Is(err, fs.ErrNotExist):
			return nil, fmt.Errorf("config: %s does not exist", name)
		case err != nil:
			return nil, fmt.Errorf("config: %s: %w", name, gitrepo.UnwrapPath(err))
		case gitrepo.InGitDir(root, real):
			return nil, fmt.Errorf("config: %s resolves to a path in .git; %s", name, hint)
		}
		file = real
	}
	if !filepath.IsAbs(file) {
		file = filepath.Join(root, filepath.FromSlash(file))
	}
	b, err := os.ReadFile(file)
	if err != nil {
		switch {
		case errors.Is(err, fs.ErrNotExist) && given:
			return nil, fmt.Errorf("config: %w", notExist(name))
		case errors.Is(err, fs.ErrNotExist):
			return nil, fmt.Errorf("config: %s does not exist", name)
		}
		return nil, fmt.Errorf("config: %w", err)
	}
	cfg, err := config.Parse(b)
	if err != nil {
		return nil, fmt.Errorf("config: %s: %w", name, err)
	}
	return cfg, nil
}

// notExist is the error for a file the user named in an argument, where a
// shell completes a path from the current directory.
func notExist(name string) error {
	if filepath.IsAbs(name) {
		return fmt.Errorf("%s does not exist", name)
	}
	return fmt.Errorf("%s does not exist; a relative path is from the repository root, not the current directory", name)
}

func check(ctx context.Context, args []string, dir string, stdout, stderr io.Writer) (bool, error) {
	flags, cfgPath := newFlagSet("check", stderr)
	format := flags.String("format", "", "")
	judgeFlag := flags.Bool("judge", false, "")
	noJudge := flags.Bool("no-judge", false, "")
	file := flags.String("judgments", "", "")
	if err := parse(flags, args); err != nil {
		return false, err
	}
	width, tty := terminal(stdout)
	if *format == "" {
		*format = "text"
		if tty {
			*format = "pretty"
		}
	}
	if !slices.Contains(report.Formats, *format) {
		return false, fmt.Errorf("--format: unknown format %q (want one of %s)", *format, strings.Join(report.Formats, ", "))
	}
	how, err := judging(*judgeFlag, *noJudge, *file, os.Getenv("REGOMARK_JUDGE"))
	if err != nil {
		return false, err
	}
	timeout, err := evalTimeout(flags, os.Getenv(evalTimeoutEnv))
	if err != nil {
		return false, err
	}
	root, cfg, in, err := load(dir, *cfgPath, flagGiven(flags, "config"))
	if err != nil {
		return false, err
	}
	set, pin, err := loadPolicies(root, cfg, in, timeout)
	if err != nil {
		return false, err
	}
	qs, err := set.Questions(ctx, pin)
	if err != nil {
		return false, err
	}
	judgments, err := ask(ctx, how, root, *cfgPath, cfg, in, qs, stderr)
	if err != nil {
		return false, err
	}
	res, err := set.Eval(ctx, pin, judgments, stderr)
	if err != nil {
		return false, err
	}
	if err := res.Skip(cfg.SkipRules); err != nil {
		return false, err
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if err := report.Write(colored(stdout), *format, res.RuleIDs, res.Violations, width); err != nil {
		return false, fmt.Errorf("output: %w", err)
	}
	return res.Denied(), nil
}

// How the questions are answered, if at all.
const (
	noJudging   = iota
	judgeByFlag // --judge
	judgeByEnv  // REGOMARK_JUDGE=on
	judgeByFile // --judgments FILE
)

type judgingMode struct {
	how  int
	file string // with judgeByFile
}

// judging decides how to answer the questions. Only the user turns judging
// on, with a flag or REGOMARK_JUDGE=on; nothing in the repository can, so
// that checking a repository never runs a command it names unasked.
func judging(judgeFlag, noJudge bool, file, env string) (judgingMode, error) {
	given := 0
	for _, b := range []bool{judgeFlag, noJudge, file != ""} {
		if b {
			given++
		}
	}
	switch {
	case given > 1:
		return judgingMode{}, errors.New("give only one of --judge, --no-judge and --judgments")
	case file != "":
		return judgingMode{how: judgeByFile, file: file}, nil
	case judgeFlag:
		return judgingMode{how: judgeByFlag}, nil
	case noJudge:
		return judgingMode{how: noJudging}, nil
	}
	switch env {
	case "on":
		return judgingMode{how: judgeByEnv}, nil
	case "off", "":
		return judgingMode{how: noJudging}, nil
	default:
		return judgingMode{}, fmt.Errorf("REGOMARK_JUDGE is %q; set it to on or off, or unset it", env)
	}
}

// ask answers the questions as mode says, and returns their judgments: not
// run unless they are asked.
func ask(ctx context.Context, mode judgingMode, root, cfgPath string, cfg *config.Config, in *input.Input, qs []policy.Question, stderr io.Writer) ([]input.Judgment, error) {
	notRun := policy.NotRun(qs)
	how := mode.how
	if how == noJudging {
		return notRun, nil
	}
	if how == judgeByFile {
		return fromFile(root, mode.file, in, qs, stderr)
	}
	if cfg.Judge.Command == nil {
		if how == judgeByFlag {
			return nil, fmt.Errorf("--judge: %s sets no judge.command", cfgPath)
		}
		if len(qs) > 0 {
			// REGOMARK_JUDGE=on may be set for every repository, so a
			// repository without a judge does not stop the check
			warn(stderr, "regomark: REGOMARK_JUDGE is on, but %s sets no judge.command; the questions are not asked", cfgPath)
		}
		return notRun, nil
	}
	if len(qs) == 0 {
		return notRun, nil
	}
	if err := checkMaxQuestions(cfg, qs); err != nil {
		return nil, err
	}
	cache, err := cacheDir(root, cfg.Judge.Cache)
	if err != nil {
		return nil, err
	}
	j := &judge.Judge{
		Command:  cfg.Judge.Command,
		Dir:      root,
		Parallel: cfg.Judge.Parallel,
		Timeout:  cfg.Judge.TimeoutDuration,
		CacheDir: cache,
	}
	note(stderr, "regomark: judge: %s", quote(cfg.Judge.Command))
	js, stats, err := j.Run(ctx, qs, in.Sources)
	if err != nil {
		return nil, fmt.Errorf("judge: %w", err)
	}
	note(stderr, "regomark: judge: %s, %d cached, %d asked, %d failed", report.Plural(stats.Questions, "question"), stats.Cached, stats.Asked, stats.Failed)
	if stats.CacheErr != nil {
		warn(stderr, "regomark: judge: answers not cached: %v", stats.CacheErr)
	}
	return js, nil
}

// checkMaxQuestions fails when the policies ask more questions than
// judge.max_questions allows. It is checked before anything is asked, or
// written out to be asked elsewhere; once there are answers, their cost is
// spent.
func checkMaxQuestions(cfg *config.Config, qs []policy.Question) error {
	if len(qs) > cfg.Judge.MaxQuestions {
		return fmt.Errorf("judge: the policies ask %d questions, more than judge.max_questions (%d)", len(qs), cfg.Judge.MaxQuestions)
	}
	return nil
}

// fromFile answers the questions from a file of answers, at a path relative
// to root unless absolute.
func fromFile(root, file string, in *input.Input, qs []policy.Question, stderr io.Writer) ([]input.Judgment, error) {
	p := file
	if !filepath.IsAbs(p) {
		p = filepath.Join(root, filepath.FromSlash(file))
	}
	data, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("--judgments: %w", notExist(file))
		}
		return nil, fmt.Errorf("--judgments: %s: %w", file, gitrepo.UnwrapPath(err))
	}
	js, stats, err := judge.FromFile(qs, in.Sources, data, file)
	if err != nil {
		return nil, fmt.Errorf("--judgments: %w", err)
	}
	note(stderr, "regomark: judge: %s, %d answered from %s, %d failed", report.Plural(stats.Questions, "question"), stats.Answered, file, stats.Failed)
	if stats.Unreadable != nil {
		warn(stderr, "regomark: judge: %v", stats.Unreadable)
	}
	if stats.Keyless > 0 {
		warn(stderr, "regomark: judge: answers without a key in %s, ignored: %d", file, stats.Keyless)
	}
	if stats.Unmatched > 0 {
		match := "match"
		if stats.Unmatched == 1 {
			match = "matches"
		}
		warn(stderr, "regomark: judge: %s in %s %s no question; were the documents or the policies changed after regomark questions?", report.Plural(stats.Unmatched, "answer"), file, match)
	}
	return js, nil
}

// cacheDir returns the directory of cached answers: dir as configured,
// relative to root unless absolute, or regomark/judge in the user cache
// directory. The answers are keyed by what was asked, so repositories can
// share them.
func cacheDir(root, dir string) (string, error) {
	if dir != "" {
		if filepath.IsAbs(dir) {
			return dir, nil
		}
		return filepath.Join(root, filepath.FromSlash(dir)), nil
	}
	base, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("judge: no cache directory (set judge.cache): %w", err)
	}
	return filepath.Join(base, "regomark", "judge"), nil
}

// quote shows a command as a shell would take it.
func quote(args []string) string {
	var b strings.Builder
	for i, a := range args {
		if i > 0 {
			b.WriteByte(' ')
		}
		if a != "" && strings.Trim(a, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_./=:,+@%") == "" {
			b.WriteString(a)
			continue
		}
		b.WriteString("'" + strings.ReplaceAll(a, "'", `'\''`) + "'")
	}
	return b.String()
}

func dump(ctx context.Context, args []string, dir string, stdout, stderr io.Writer) error {
	flags, cfgPath := newFlagSet("dump", stderr)
	judgeFlag := flags.Bool("judge", false, "")
	file := flags.String("judgments", "", "")
	if err := parse(flags, args); err != nil {
		return err
	}
	// Not REGOMARK_JUDGE: what dump prints does not depend on the environment
	mode, err := judging(*judgeFlag, false, *file, "")
	if err != nil {
		return err
	}
	timeout, err := evalTimeout(flags, os.Getenv(evalTimeoutEnv))
	if err != nil {
		return err
	}
	root, cfg, in, err := load(dir, *cfgPath, flagGiven(flags, "config"))
	if err != nil {
		return err
	}
	if mode.how != noJudging {
		set, pin, err := loadPolicies(root, cfg, in, timeout)
		if err != nil {
			return err
		}
		qs, err := set.Questions(ctx, pin)
		if err != nil {
			return err
		}
		js, err := ask(ctx, mode, root, *cfgPath, cfg, in, qs, stderr)
		if err != nil {
			return err
		}
		in.Judgments = js
		if err := input.Validate(in); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return writeJSON(stdout, in)
}

func questions(ctx context.Context, args []string, dir string, stdout, stderr io.Writer) error {
	flags, cfgPath := newFlagSet("questions", stderr)
	if err := parse(flags, args); err != nil {
		return err
	}
	timeout, err := evalTimeout(flags, os.Getenv(evalTimeoutEnv))
	if err != nil {
		return err
	}
	root, cfg, in, err := load(dir, *cfgPath, flagGiven(flags, "config"))
	if err != nil {
		return err
	}
	set, pin, err := loadPolicies(root, cfg, in, timeout)
	if err != nil {
		return err
	}
	qs, err := set.Questions(ctx, pin)
	if err != nil {
		return err
	}
	if err := checkMaxQuestions(cfg, qs); err != nil {
		return err
	}
	out, err := judge.Export(qs, in.Sources)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return writeJSON(stdout, out)
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return fmt.Errorf("output: %w", err)
	}
	return nil
}
