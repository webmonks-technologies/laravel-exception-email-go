package exceptionemail

import (
	"context"
	"errors"

	"go.laravel.com/console"
)

type testCommand struct{ p *Package }

func (testCommand) Name() string        { return "exceptionemail:test" }
func (testCommand) Description() string { return "Send a test exception email" }

// Run sends now and returns any error, so a wrong mail setting shows up here
// and not with the first real error.
func (t testCommand) Run(ctx context.Context, c *console.Console) error {
	err := errors.New("this is a test from exceptionemail:test")
	to := t.p.recipients(ctx, err)
	if len(to) == 0 {
		return errors.New("nobody to email: set EXCEPTION_EMAIL_TO")
	}
	if err := t.p.send(ctx, to, t.p.message(ctx, err, 0)); err != nil {
		return err
	}
	for _, address := range to {
		c.Successf("Test email sent to %s.", address.Email)
	}

	return nil
}
