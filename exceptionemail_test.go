package exceptionemail_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/cache"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mail"
	"go.laravel.com/mailtest"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	exceptionemail "github.com/webmonks-technologies/laravel-exception-email-go"
)

var errStock = errors.New("stock service is down")

type order struct {
	Item     string `json:"item"`
	Password string `json:"password"`
}

func routes(route *routing.Router, _ *config.Config) {
	route.Get("/orders/{order}", func(r *web.Request) *web.Response {
		return web.Fail(fmt.Errorf("loading order %s: %w", r.PathValue("order"), errStock))
	})
	route.Post("/orders", func(r *web.Request) *web.Response {
		if _, err := r.Bind[order](); err != nil {
			return web.Fail(err)
		}

		return web.Fail(errStock)
	})
	route.Get("/panic", func(*web.Request) *web.Response { panic("no price") })
	route.Get("/missing", func(*web.Request) *web.Response { return web.Abort(404) })
}

type app struct {
	*laraveltest.Client
	mail *mailtest.Fake
}

func newApp(t *testing.T, env map[string]string, options laravel.Options, configure ...func(cfg *exceptionemail.Config)) app {
	t.Helper()

	vars := map[string]string{"EXCEPTION_EMAIL_TO": "ops@example.com", "APP_NAME": "Shop"}
	for name, value := range env {
		vars[name] = value
	}
	options.Packages = []laravel.Package{exceptionemail.New(configure...)}
	options.Routes.API = routes
	client := laraveltest.New(t, options, laraveltest.Env(vars))

	return app{client, mailtest.New(client)}
}

func (a app) assertSent(t *testing.T, want int) {
	t.Helper()

	if got := len(a.mail.Emails()); got != want {
		t.Fatalf("%d emails sent, want %d", got, want)
	}
}

func TestSendsTheErrorWithItsRequest(t *testing.T) {
	a := newApp(t, nil, laravel.Options{})
	a.WithHeader("Authorization", "Bearer abc123").Get("/api/orders/7?page=2&api_key=k-55").AssertInternalServerError()

	a.assertSent(t, 1)
	email := a.mail.Emails()[0]
	if !email.HasTo("ops@example.com") {
		t.Errorf("sent to %v", email.To)
	}
	if want := "[Shop testing] loading order 7: stock service is down"; email.Subject != want {
		t.Errorf("subject %q, want %q", email.Subject, want)
	}
	for _, body := range []string{email.HTML, email.Text} {
		for _, want := range []string{"loading order 7", "GET http", "/api/orders/{order}", "Guest", "[hidden]"} {
			if !strings.Contains(body, want) {
				t.Errorf("%q is missing in:\n%s", want, body)
			}
		}
		for _, secret := range []string{"abc123", "k-55"} {
			if strings.Contains(body, secret) {
				t.Errorf("%q was emailed", secret)
			}
		}
	}
}

func TestShowsTheInputWithoutSecrets(t *testing.T) {
	a := newApp(t, nil, laravel.Options{})
	a.PostJSON("/api/orders", map[string]any{"item": "lamp", "password": "hunter2"}).AssertInternalServerError()

	a.assertSent(t, 1)
	text := a.mail.Emails()[0].Text
	if !strings.Contains(text, `"item": "lamp"`) || strings.Contains(text, "hunter2") {
		t.Errorf("wrong input in:\n%s", text)
	}
}

func TestShowsAFormWithoutSecrets(t *testing.T) {
	a := newApp(t, nil, laravel.Options{})
	a.PostBody("/api/orders", "application/x-www-form-urlencoded", []byte("user[name]=Asha&user[password]=hunter2"))

	a.assertSent(t, 1)
	text := a.mail.Emails()[0].Text
	if !strings.Contains(text, `"name": "Asha"`) || strings.Contains(text, "hunter2") {
		t.Errorf("wrong input in:\n%s", text)
	}
}

func TestShowsTheStackOfAPanic(t *testing.T) {
	a := newApp(t, nil, laravel.Options{})
	a.Get("/api/panic").AssertInternalServerError()

	a.assertSent(t, 1)
	if text := a.mail.Emails()[0].Text; !strings.Contains(text, "exceptionemail_test.go") {
		t.Errorf("no stack trace in:\n%s", text)
	}
}

func TestClientErrorsSendNothing(t *testing.T) {
	a := newApp(t, nil, laravel.Options{})
	a.Get("/api/missing").AssertNotFound()
	a.assertSent(t, 0)
}

func TestSameErrorIsHeldBack(t *testing.T) {
	a := newApp(t, nil, laravel.Options{})
	now := time.Now()
	a.TravelTo(now)

	// The order number differs, but it is the same problem.
	for id := range 4 {
		a.Get(fmt.Sprintf("/api/orders/%d", id))
	}
	a.assertSent(t, 1)
	a.Get("/api/panic")
	a.assertSent(t, 2)

	a.TravelTo(now.Add(6 * time.Minute))
	a.Get("/api/orders/9")
	a.assertSent(t, 3)
	if text := a.mail.Emails()[2].Text; !strings.Contains(text, "3 more times") {
		t.Errorf("held back emails are not counted in:\n%s", text)
	}
}

func TestWaitsUntilTheErrorHappenedOftenEnough(t *testing.T) {
	a := newApp(t, map[string]string{"EXCEPTION_EMAIL_REPORT_AFTER": "3"}, laravel.Options{})
	a.Get("/api/orders/1")
	a.Get("/api/orders/1")
	a.assertSent(t, 0)
	a.Get("/api/orders/1")
	a.assertSent(t, 1)
}

func TestIgnoredErrors(t *testing.T) {
	ignore := func(cfg *exceptionemail.Config) {
		cfg.Ignore = func(_ context.Context, err error) bool { return errors.Is(err, errStock) }
	}
	paths := func(cfg *exceptionemail.Config) { cfg.IgnorePaths = []string{"api/orders/*"} }
	critical := func(cfg *exceptionemail.Config) {
		cfg.Critical = func(_ context.Context, err error) bool { return errors.Is(err, errStock) }
	}

	for name, test := range map[string]struct {
		env       map[string]string
		configure []func(cfg *exceptionemail.Config)
		want      int
	}{
		"ignored error":       {nil, []func(*exceptionemail.Config){ignore}, 0},
		"ignored path":        {nil, []func(*exceptionemail.Config){paths}, 0},
		"ignored environment": {map[string]string{"EXCEPTION_EMAIL_IGNORE_ENVIRONMENTS": "local,testing"}, nil, 0},
		"no recipient":        {map[string]string{"EXCEPTION_EMAIL_TO": ""}, nil, 0},
		"critical":            {nil, []func(*exceptionemail.Config){ignore, paths, critical}, 2},
		"no throttle":         {map[string]string{"EXCEPTION_EMAIL_THROTTLE_MINUTES": "0"}, nil, 2},
	} {
		t.Run(name, func(t *testing.T) {
			a := newApp(t, test.env, laravel.Options{}, test.configure...)
			a.Get("/api/orders/1")
			a.Get("/api/orders/1")
			a.assertSent(t, test.want)
		})
	}
}

func TestRecipientsCanDependOnTheError(t *testing.T) {
	a := newApp(t, map[string]string{
		"EXCEPTION_EMAIL_CC":   "Lead <lead@example.com>",
		"EXCEPTION_EMAIL_FROM": "alerts@example.com",
	}, laravel.Options{}, func(cfg *exceptionemail.Config) {
		cfg.Recipients = func(_ context.Context, err error) []mail.Address {
			if errors.Is(err, errStock) {
				return []mail.Address{mail.Addr("stock@example.com")}
			}

			return nil
		}
	})
	a.Get("/api/orders/1")
	a.Get("/api/panic")

	a.assertSent(t, 2)
	stock, other := a.mail.Emails()[0], a.mail.Emails()[1]
	if !stock.HasTo("stock@example.com") || stock.HasTo("ops@example.com") || !stock.HasCC("lead@example.com") {
		t.Errorf("sent to %v, cc %v", stock.To, stock.CC)
	}
	if stock.From.Email != "alerts@example.com" || !other.HasTo("ops@example.com") {
		t.Errorf("sent from %v, other to %v", stock.From, other.To)
	}
}

func TestCanUseAQueue(t *testing.T) {
	a := newApp(t, map[string]string{"EXCEPTION_EMAIL_QUEUE": "alerts"}, laravel.Options{})
	a.Get("/api/orders/1")

	if queued := a.mail.QueuedEmails(); len(queued) != 1 {
		t.Fatalf("%d emails queued, want 1", len(queued))
	}
}

// brokenStore is a cache server that is down.
type brokenStore struct{ cache.DiscardStore }

var errCache = errors.New("cache is down")

func (brokenStore) Get(context.Context, string) ([]byte, error) { return nil, errCache }
func (brokenStore) CompareAndSwap(context.Context, string, []byte, []byte, time.Duration) (bool, error) {
	return false, errCache
}
func (brokenStore) Increment(context.Context, string, int64) (int64, bool, error) {
	return 0, false, errCache
}

func TestABrokenCacheStillSendsOnce(t *testing.T) {
	a := newApp(t, nil, laravel.Options{Cache: brokenStore{}})
	a.Get("/api/orders/1").AssertInternalServerError()
	a.Get("/api/orders/1").AssertInternalServerError()
	a.assertSent(t, 1)
}

func TestAPanicInAHookKeepsTheResponse(t *testing.T) {
	a := newApp(t, nil, laravel.Options{}, func(cfg *exceptionemail.Config) {
		cfg.Ignore = func(context.Context, error) bool { panic("bad hook") }
	})
	a.Get("/api/orders/1").AssertInternalServerError().AssertReported(errStock)
	a.assertSent(t, 0)
}

func TestReportedOutsideARequest(t *testing.T) {
	a := newApp(t, nil, laravel.Options{}, func(cfg *exceptionemail.Config) { cfg.Queue = "alerts" })
	laravel.Report(a.Context(), errStock)

	for range 100 {
		if len(a.mail.QueuedEmails()) == 1 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the email was not queued")
}

func TestCommand(t *testing.T) {
	a := newApp(t, nil, laravel.Options{})
	a.Command("exceptionemail:test").AssertSuccessful()
	a.assertSent(t, 1)

	newApp(t, map[string]string{"EXCEPTION_EMAIL_TO": ""}, laravel.Options{}).Command("exceptionemail:test").AssertFailed()
}

func TestWrongSettingsStopTheApplication(t *testing.T) {
	_, err := laravel.New(laravel.Options{
		Env:      config.NewEnv(map[string]string{"EXCEPTION_EMAIL_TO": "not an address", "APP_KEY": strings.Repeat("k", 32)}),
		Packages: []laravel.Package{exceptionemail.New()},
	})
	if err == nil || !strings.Contains(err.Error(), "EXCEPTION_EMAIL_TO") {
		t.Errorf("got %v", err)
	}
}
