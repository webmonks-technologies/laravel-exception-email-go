# Exception Email for Laravel Go

[![Go Reference](https://pkg.go.dev/badge/github.com/webmonks-technologies/laravel-exception-email-go.svg)](https://pkg.go.dev/github.com/webmonks-technologies/laravel-exception-email-go)
[![CI](https://github.com/webmonks-technologies/laravel-exception-email-go/actions/workflows/ci.yml/badge.svg)](https://github.com/webmonks-technologies/laravel-exception-email-go/actions/workflows/ci.yml)
[![Stars](https://img.shields.io/github/stars/webmonks-technologies/laravel-exception-email-go?label=stars)](https://github.com/webmonks-technologies/laravel-exception-email-go)

Get an email when your [Laravel for Go](https://github.com/laravel/go-framework) application reports a server error, with the request, the input and the stack trace of a panic. When the same error keeps happening you get one email, not a thousand.

## Install

```bash
go get github.com/webmonks-technologies/laravel-exception-email-go
```

Add it to `Packages` in `bootstrap/app.go`:

```go
import exceptionemail "github.com/webmonks-technologies/laravel-exception-email-go"

Packages: []laravel.Package{
	exceptionemail.New(),
},
```

Set who gets the emails, and send a test:

```bash
EXCEPTION_EMAIL_TO=you@example.com,team@example.com
```

```bash
laravel exceptionemail:test
```

That is all. The emails go out through your application's mailer.

This package needs Laravel for Go 0.7, which is in beta. Until both reach 1.0, a new minor version may change the API.

## What you get

- The error, its type and the errors it wraps
- The route, handler, method, URL, user ID, IP address and request ID
- The query, headers and input, **without passwords, tokens, cookies, PINs and card details**
- The stack trace, when it was a panic. Other Go errors do not carry one, so wrap them with `fmt.Errorf("loading order %d: %w", id, err)` to know where they came from.
- The values you added to the log context

Client errors, such as 404 and failed validation, are never emailed.

## The same error, again and again

An error is the same when its route, type and message are the same. Numbers and IDs in the message do not count, so `loading order 7` and `loading order 8` are one problem.

| Variable | Default | Meaning |
|---|---|---|
| `EXCEPTION_EMAIL_THROTTLE_MINUTES` | `5` | How long the same error stays quiet after an email. `0` emails every one. |
| `EXCEPTION_EMAIL_REPORT_AFTER` | `1` | Wait until the error has happened this many times |
| `EXCEPTION_EMAIL_REPORT_WITHIN_MINUTES` | `60` | The time to count them in |

The next email says how many were held back. The counts are in your application's cache. If the cache fails, the package counts in memory, so a broken cache does not flood your inbox or hide the error.

## Other settings

| Variable | Meaning |
|---|---|
| `EXCEPTION_EMAIL_TO` | Who gets the emails, separated by commas. Nothing is sent while it is empty. |
| `EXCEPTION_EMAIL_CC` | Who gets a copy |
| `EXCEPTION_EMAIL_FROM` | Another sender than your application's |
| `EXCEPTION_EMAIL_MAILER` | Another mailer than the default |
| `EXCEPTION_EMAIL_QUEUE` | Send through this queue. When empty, emails go out in the background of the same process. |
| `EXCEPTION_EMAIL_IGNORE_ENVIRONMENTS` | Values of `APP_ENV` that send nothing, such as `local,testing` |

## Choose what is emailed

```go
exceptionemail.New(func(cfg *exceptionemail.Config) {
	// Never email these
	cfg.IgnorePaths = []string{"webhooks/*"}
	cfg.Ignore = func(ctx context.Context, err error) bool {
		return errors.Is(err, context.DeadlineExceeded)
	}

	// Always email these, whatever the rules above and the throttle say
	cfg.Critical = func(ctx context.Context, err error) bool {
		return errors.Is(err, payments.ErrCaptureFailed)
	}

	// Send some errors to other people. nil means EXCEPTION_EMAIL_TO.
	cfg.Recipients = func(ctx context.Context, err error) []mail.Address {
		if errors.Is(err, payments.ErrCaptureFailed) {
			return []mail.Address{mail.Addr("billing@example.com")}
		}

		return nil
	}

	// Hide more fields and headers
	cfg.Hidden = append(cfg.Hidden, "salary", "*bank*")
}),
```

During a request, `ctx` is the `*web.Request`, so your function can look at the route or the headers.

## Good to know

- It adds to your own `Errors.Report` hook and your logs. It does not replace them.
- If an email cannot be sent, that is logged, and your visitors never notice.
- Errors that you report yourself with `laravel.Report(ctx, err)` in jobs and commands are emailed too.
- Secrets are recognised by the name of the field or header. A secret inside the text of an error message is not, so do not put one there.
- Input over 16 KB is not shown, only its size. Uploaded files are shown by name and size.

## Questions and problems

Open an [issue](https://github.com/webmonks-technologies/laravel-exception-email-go/issues). For a security problem, see [SECURITY.md](SECURITY.md). To help with the code, see [CONTRIBUTING.md](CONTRIBUTING.md).

[llms.txt](llms.txt) describes the whole package in one short file, for coding assistants and for anyone who wants the quick version.

## License

MIT. See [LICENSE.md](LICENSE.md).

## About WebMonks Technologies

<a href="https://webmonks.in"><img src="docs/webmonks-technologies.png" alt="WebMonks Technologies" height="48"></a>

[WebMonks Technologies](https://webmonks.in) has built web apps, mobile apps and SaaS products since 2015, from Ahmedabad, India. Need help with a Laravel or Go project? [Get in touch](https://webmonks.in) or email [info@webmonks.in](mailto:info@webmonks.in).

Our other Go packages: [India Toolkit for Go](https://github.com/webmonks-technologies/india-toolkit-go), [Document Numbers for Laravel Go](https://github.com/webmonks-technologies/laravel-document-numbers-go), [Encrypted API Logs for Laravel Go](https://github.com/webmonks-technologies/laravel-encrypted-api-logs-go). The PHP version of this package is [here](https://github.com/damku999/excptionemail).

This package also exists for [Rust](https://github.com/webmonks-technologies/laravel-exception-email-rust).
