// Package exceptionemail emails you when your application reports a server
// error, without filling your inbox when the same error keeps happening.
package exceptionemail

import (
	"context"
	"fmt"
	"net/mail"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/cache"
	laravelmail "go.laravel.com/mail"
	"go.laravel.com/web"
)

// Config is the package's settings. New fills it from the environment.
type Config struct {
	// To lists who gets the emails, from EXCEPTION_EMAIL_TO. Separate addresses
	// with commas. Nothing is sent while To is empty and Recipients is nil.
	To []laravelmail.Address
	// CC lists who gets a copy, from EXCEPTION_EMAIL_CC.
	CC []laravelmail.Address
	// From replaces the application's sender, from EXCEPTION_EMAIL_FROM.
	From laravelmail.Address
	// Mailer names the mailer to send with, from EXCEPTION_EMAIL_MAILER. The
	// default mailer is used when empty.
	Mailer string
	// Queue names a queue to send the emails through, from
	// EXCEPTION_EMAIL_QUEUE. When empty, emails are sent in the background of
	// the process that reported the error.
	Queue string

	// Throttle is how long the same error stays quiet after an email, from
	// EXCEPTION_EMAIL_THROTTLE_MINUTES (5 by default). The next email says how
	// many were held back. Zero emails every error.
	Throttle time.Duration
	// ReportAfter is how many times an error must happen within ReportWithin
	// before the first email, from EXCEPTION_EMAIL_REPORT_AFTER (1 by default).
	ReportAfter int
	// ReportWithin is the time that ReportAfter counts in, from
	// EXCEPTION_EMAIL_REPORT_WITHIN_MINUTES (60 by default).
	ReportWithin time.Duration

	// IgnoreEnvironments lists values of APP_ENV that send nothing, from
	// EXCEPTION_EMAIL_IGNORE_ENVIRONMENTS.
	IgnoreEnvironments []string
	// IgnorePaths lists request paths that send nothing, such as "webhooks/*".
	IgnorePaths []string
	// Ignore returns true for an error that must not be emailed. During a
	// request, ctx is the [*web.Request].
	Ignore func(ctx context.Context, err error) bool
	// Critical returns true for an error that is emailed every time, whatever
	// Ignore, IgnorePaths, ReportAfter and Throttle say.
	Critical func(ctx context.Context, err error) bool
	// Recipients returns who gets the email about err, instead of To. Return
	// nil to use To.
	Recipients func(ctx context.Context, err error) []laravelmail.Address

	// Hidden lists the names of headers and input fields whose values are left
	// out of the email. Case, "-" and "_" don't matter, and "*" matches
	// anything. It starts as [DefaultHidden].
	Hidden []string
}

// Package is the exception email package. Install it with
// laravel.Options.Packages.
type Package struct {
	configure []func(cfg *Config)
	cfg       Config
	hidden    []string
	name      string
	env       string
	// local counts errors in this process while the application's cache fails.
	local *cache.Cache
}

// New returns the package. Each configure function changes the settings that
// the package read from the environment.
func New(configure ...func(cfg *Config)) *Package {
	return &Package{configure: configure}
}

// Register installs the package in an application.
func (p *Package) Register(app *laravel.Registrar) error {
	env := app.Env()
	cfg := Config{
		Mailer:             env.String("EXCEPTION_EMAIL_MAILER"),
		Queue:              env.String("EXCEPTION_EMAIL_QUEUE"),
		Throttle:           time.Duration(env.Int("EXCEPTION_EMAIL_THROTTLE_MINUTES", 5)) * time.Minute,
		ReportAfter:        env.Int("EXCEPTION_EMAIL_REPORT_AFTER", 1),
		ReportWithin:       time.Duration(env.Int("EXCEPTION_EMAIL_REPORT_WITHIN_MINUTES", 60)) * time.Minute,
		IgnoreEnvironments: env.List("EXCEPTION_EMAIL_IGNORE_ENVIRONMENTS"),
		Hidden:             append([]string(nil), DefaultHidden...),
	}

	var err error
	if cfg.To, err = addresses("EXCEPTION_EMAIL_TO", env.List("EXCEPTION_EMAIL_TO")); err != nil {
		return err
	}
	if cfg.CC, err = addresses("EXCEPTION_EMAIL_CC", env.List("EXCEPTION_EMAIL_CC")); err != nil {
		return err
	}
	if from := env.String("EXCEPTION_EMAIL_FROM"); from != "" {
		list, err := addresses("EXCEPTION_EMAIL_FROM", []string{from})
		if err != nil {
			return err
		}
		cfg.From = list[0]
	}
	for _, change := range p.configure {
		change(&cfg)
	}
	if cfg.ReportAfter > 1 && cfg.ReportWithin <= 0 {
		return fmt.Errorf("exceptionemail: ReportWithin is %s: ReportAfter needs a time to count in", cfg.ReportWithin)
	}

	p.cfg = cfg
	p.hidden = normalizeAll(cfg.Hidden)
	p.name = app.Config().App.Name
	p.env = string(app.Config().App.Env)
	p.local = cache.New(cache.NewMemoryStore(), "")

	app.Services(p)
	app.Errors(web.Errors{Report: p.report})
	app.Commands(testCommand{p})

	return nil
}

func addresses(name string, list []string) ([]laravelmail.Address, error) {
	var out []laravelmail.Address
	for _, entry := range list {
		address, err := mail.ParseAddress(entry)
		if err != nil {
			return nil, fmt.Errorf("%s: %q is not an email address", name, entry)
		}
		out = append(out, laravelmail.Addr(address.Address, address.Name))
	}

	return out, nil
}
