package exceptionemail

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"maps"
	"net/url"
	"slices"
	"strings"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/log"
	"go.laravel.com/mail"
	"go.laravel.com/web"
)

// maxInput is the size of the largest body that is shown.
const maxInput = 16 << 10

//go:embed email.html
var emailHTML string

var emailTemplate = template.Must(template.New("email").Parse(emailHTML))

type field struct{ Name, Value string }

type details struct {
	App, Env, Type, Message, Held, Stack, Input string
	Causes                                      []string
	Facts, Headers                              []field
}

func (p *Package) message(ctx context.Context, err error, held int64) mail.Message {
	d := details{App: p.name, Env: p.env, Type: typeOf(err), Message: err.Error()}
	if held == 1 {
		d.Held = "This error also happened 1 more time since the last email."
	} else if held > 1 {
		d.Held = fmt.Sprintf("This error also happened %d more times since the last email.", held)
	}
	if thrown, ok := errors.AsType[*web.PanicError](err); ok {
		d.Stack = string(thrown.Stack)
	}
	for inner := errors.Unwrap(err); inner != nil; inner = errors.Unwrap(inner) {
		d.Causes = append(d.Causes, fmt.Sprintf("%T: %s", inner, inner))
	}

	d.Facts = append(d.Facts, field{"Time", date.Now(ctx).Format(time.RFC1123Z)})
	if r, ok := ctx.(*web.Request); ok {
		p.addRequest(&d, r)
	}
	for _, attr := range log.Attrs(ctx) {
		value := attr.Value.String()
		if isHidden(attr.Key, p.hidden) {
			value = hiddenValue
		}
		d.Facts = append(d.Facts, field{attr.Key, value})
	}

	var html bytes.Buffer
	if err := emailTemplate.Execute(&html, d); err != nil {
		html.Reset()
	}

	return mail.Message{Subject: subject(d), HTML: html.String(), Text: d.text()}
}

func (p *Package) addRequest(d *details, r *web.Request) {
	d.Facts = append(d.Facts, field{"Request", r.Method + " " + r.Root() + r.URL.EscapedPath()})
	if query := r.URL.Query(); len(query) > 0 {
		d.Facts = append(d.Facts, field{"Query", p.values(query)})
	}
	if route := r.Route(); route.URI != "" {
		d.Facts = append(d.Facts, field{"Route", route.URI}, field{"Handler", route.Handler})
	}
	user := auth.ID(r)
	if user == "" {
		user = "Guest"
	}
	d.Facts = append(d.Facts, field{"User", user}, field{"IP address", r.IP()}, field{"Request ID", r.ID()})

	for _, name := range slices.Sorted(maps.Keys(r.Header)) {
		value := strings.Join(r.Header[name], ", ")
		if isHidden(name, p.hidden) {
			value = hiddenValue
		}
		d.Headers = append(d.Headers, field{name, value})
	}
	d.Input = p.input(r)
}

// input returns the form or JSON that the handler received, unless it is large.
func (p *Package) input(r *web.Request) string {
	if r.ContentLength > maxInput && !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
		return fmt.Sprintf("%d bytes, not shown", r.ContentLength)
	}
	input, err := r.Bind[map[string]any]()
	if err != nil || len(input) == 0 {
		return ""
	}

	return indent(mask(input, p.hidden))
}

func (p *Package) values(values url.Values) string {
	shown := make(map[string]any, len(values))
	for name, list := range values {
		if len(list) == 1 {
			shown[name] = list[0]
		} else {
			shown[name] = list
		}
		// user[password] and user.password are hidden like password.
		last := name[strings.LastIndexAny(strings.TrimRight(name, "[]"), "[.")+1:]
		if isHidden(last, p.hidden) {
			shown[name] = hiddenValue
		}
	}

	return indent(mask(shown, p.hidden))
}

func indent(value any) string {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if encoder.Encode(value) != nil {
		return ""
	}

	return strings.TrimSpace(out.String())
}

// subject keeps the message on one short line.
func subject(d details) string {
	message := []rune(strings.Join(strings.Fields(d.Message), " "))
	if len(message) > 120 {
		message = append(message[:119], '…')
	}

	return fmt.Sprintf("[%s %s] %s", d.App, d.Env, string(message))
}

func (d details) text() string {
	var out strings.Builder
	section := func(title, body string) {
		if body != "" {
			fmt.Fprintf(&out, "\n%s\n%s\n", title, body)
		}
	}
	list := func(fields []field) string {
		var lines []string
		for _, f := range fields {
			lines = append(lines, f.Name+": "+f.Value)
		}

		return strings.Join(lines, "\n")
	}

	fmt.Fprintf(&out, "%s\n%s\n", d.Message, d.Type)
	section("Held back", d.Held)
	section("Caused by", strings.Join(d.Causes, "\n"))
	section("Details", list(d.Facts))
	section("Stack trace", d.Stack)
	section("Input", d.Input)
	section("Headers", list(d.Headers))

	return out.String()
}
