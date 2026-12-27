package exceptionemail

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/cache"
	"go.laravel.com/db"
	"go.laravel.com/mail"
	"go.laravel.com/web"
)

// heldFor is how long the number of held back emails is remembered.
const heldFor = 7 * 24 * time.Hour

// report is the application's Report hook. The application has already logged
// err, so a failure here is logged too and never reaches the visitor.
func (p *Package) report(ctx context.Context, err error) {
	defer func() {
		if value := recover(); value != nil {
			slog.ErrorContext(ctx, "exceptionemail: the error could not be emailed", "error", value)
		}
	}()

	held, send := p.decide(ctx, err)
	if !send {
		return
	}
	to := p.recipients(ctx, err)
	if len(to) == 0 {
		return
	}
	message := p.message(ctx, err, held)

	// The email must go out even if the error rolled a transaction back.
	laravel.Background(db.Outside(ctx), func(ctx context.Context) error {
		// Returning the error would report it, and so email it again.
		if err := p.send(ctx, to, message); err != nil {
			slog.ErrorContext(ctx, "exceptionemail: the email was not sent", "error", err)
		}

		return nil
	})
}

func (p *Package) decide(ctx context.Context, err error) (held int64, send bool) {
	if slices.Contains(p.cfg.IgnoreEnvironments, p.env) {
		return 0, false
	}
	if p.cfg.Critical != nil && p.cfg.Critical(ctx, err) {
		return 0, true
	}
	if r, ok := ctx.(*web.Request); ok && len(p.cfg.IgnorePaths) > 0 && r.Is(p.cfg.IgnorePaths...) {
		return 0, false
	}
	if p.cfg.Ignore != nil && p.cfg.Ignore(ctx, err) {
		return 0, false
	}

	key := "exceptionemail:" + fingerprint(ctx, err)
	held, send, failed := p.count(ctx, cache.From(ctx), key)
	if failed != nil {
		// Without a cache every error would send an email, so count here.
		slog.WarnContext(ctx, "exceptionemail: the cache failed, counting in memory", "error", failed)
		held, send, _ = p.count(ctx, p.local, key)
	}

	return held, send
}

// count records that the error happened, and reports whether to email it now
// and how many were held back since the last email.
func (p *Package) count(ctx context.Context, store *cache.Cache, key string) (held int64, send bool, err error) {
	if p.cfg.ReportAfter > 1 {
		times, err := store.IncrementOrAdd(ctx, key+":times", 1, p.cfg.ReportWithin)
		if err != nil || times < int64(p.cfg.ReportAfter) {
			return 0, false, err
		}
	}
	if p.cfg.Throttle <= 0 {
		return 0, true, nil
	}

	first, err := store.Add(ctx, key+":sent", true, p.cfg.Throttle)
	if err != nil {
		return 0, false, err
	}
	if !first {
		_, err := store.IncrementOrAdd(ctx, key+":held", 1, heldFor)

		return 0, false, err
	}
	held, _, err = store.Pull[int64](ctx, key+":held")

	return held, true, err
}

func (p *Package) recipients(ctx context.Context, err error) []mail.Address {
	if p.cfg.Recipients != nil {
		if to := p.cfg.Recipients(ctx, err); len(to) > 0 {
			return to
		}
	}

	return p.cfg.To
}

func (p *Package) send(ctx context.Context, to []mail.Address, message mail.Message) error {
	mailer := mail.To()
	if p.cfg.Mailer != "" {
		mailer = mailer.Use(p.cfg.Mailer)
	}
	message.To, message.CC, message.From = to, p.cfg.CC, p.cfg.From

	if p.cfg.Queue != "" {
		return mailer.OnQueue(p.cfg.Queue).Queue(ctx, message)
	}

	return mailer.Send(ctx, message)
}

// changing matches the parts of a message that differ each time the same
// error happens: numbers, and IDs such as UUIDs and ULIDs.
var changing = regexp.MustCompile(`(?i)\b[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}\b|\b[0-9A-HJKMNP-TV-Z]{26}\b|\d+`)

// fingerprint is equal for errors that are the same problem: the same route,
// the same type and the same message apart from its numbers and IDs.
func fingerprint(ctx context.Context, err error) string {
	route := ""
	if r, ok := ctx.(*web.Request); ok {
		route = r.Method + " " + r.Route().URI
	}
	sum := sha256.Sum256([]byte(route + "\n" + typeOf(err) + "\n" + changing.ReplaceAllString(err.Error(), "#")))

	return hex.EncodeToString(sum[:16])
}

// typeOf names the innermost error, because the outer ones are usually
// fmt.Errorf's.
func typeOf(err error) string {
	if thrown, ok := errors.AsType[*web.PanicError](err); ok {
		return fmt.Sprintf("panic(%T)", thrown.Value)
	}
	for {
		inner := errors.Unwrap(err)
		if inner == nil {
			return fmt.Sprintf("%T", err)
		}
		err = inner
	}
}
