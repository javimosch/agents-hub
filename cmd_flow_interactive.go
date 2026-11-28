package main

import (
	"maps"
	"os"
	"time"

	"github.com/javimosch/agents-hub/internal/flow"
	"github.com/javimosch/agents-hub/internal/out"
	"github.com/javimosch/agents-hub/internal/term"
)

// -i is the only way ahub asks a person anything. It is never inferred from
// there being a terminal: an agent running in one would hang on a question.

// checkInteractive refuses -i where it cannot work. It runs before anything
// else, so that a refusal leaves nothing started.
func checkInteractive(fl *flags) {
	if !fl.has("interactive") {
		return
	}
	if sub := fl.arg(0); sub != "run" && sub != "resume" {
		out.Fail(out.InvalidArguments, "unknown_flag",
			"only flow run and flow resume ask questions; nothing was run", "ahub flow --help")
	}
	if fl.has("no-interactive") {
		out.Fail(out.InvalidValue, "invalid_value",
			"-i and --no-interactive say opposite things; nothing was run")
	}
	// The prompts go to stderr, so a person has to be able to see that too.
	if !term.IsTerminal(os.Stdin) || !term.IsTerminal(os.Stderr) {
		why := "-i needs a terminal on stdin and stderr; nothing was run"
		if !term.Supported {
			why = "-i is supported on Linux only; nothing was run"
		}
		out.Fail(out.ValidationError, "no_terminal", why,
			"leave out -i: a run pauses with exit 92 and says what to resume it with")
	}
}

// conversation is what -i needs from the outside.
type conversation struct {
	advance func(inputs map[string]string) // runs until the flow stops
	save    func() error
	ask     func(flow.Need) (string, error)
	say     func(string)
}

// converse runs a flow, putting each thing it pauses for to a person. The run
// is saved before every question, so leaving at any point loses nothing but
// what was not kept anyway. held are the secrets this command already has;
// they and those typed are held in memory until it ends, so that a later
// pause does not make somebody type one again.
func converse(run *flow.Run, c conversation, held map[string]string) error {
	held = maps.Clone(held)
	if held == nil {
		held = map[string]string{}
	}
	said := len(run.Messages) // what an earlier command showed is not repeated
	c.advance(held)
	for {
		if err := c.save(); err != nil {
			return err
		}
		for ; said < len(run.Messages); said++ {
			c.say(run.Messages[said])
		}
		if run.Status != flow.StatusPaused || run.Needs == nil {
			return nil
		}
		need := *run.Needs
		answer, err := c.ask(need)
		if err != nil {
			return nil // left: the run stays paused, as saved
		}
		inputs := maps.Clone(held)
		inputs[need.Var] = answer
		if need.Secret {
			held[need.Var] = answer
		}
		c.advance(inputs)
	}
}

// askTerminal puts one question on the terminal.
func askTerminal(need flow.Need) (string, error) {
	prompt := term.Clean(need.Prompt) + " "
	if need.Secret {
		prompt += "(hidden) "
	}
	return term.Ask(os.Stdin, os.Stderr, prompt, need.Secret)
}

// budget is a flow's time limit. Only running counts against it: how long
// somebody takes to answer is not the flow being slow.
type budget struct {
	left time.Duration
	now  func() time.Time
}

func (b *budget) spend(work func(allowed time.Duration)) {
	start := b.now()
	work(b.left)
	b.left = max(0, b.left-b.now().Sub(start))
}
