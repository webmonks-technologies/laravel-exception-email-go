package exceptionemail

import (
	"fmt"
	"path"
	"strings"

	"go.laravel.com/web"
)

// DefaultHidden is the default of [Config.Hidden].
var DefaultHidden = []string{
	"*password*", "*passwd*", "pwd", "*passcode*", "*secret*", "*token*", "*apikey*", "*privatekey*", "*accesskey*",
	"*credential*", "*authorization*", "cookie", "setcookie", "*otp", "otpcode", "pin", "mpin", "upipin", "cvv", "cvv2",
	"cvc", "*signature*", "cardnumber", "pan", "aadhaar*", "aadhar*",
}

const hiddenValue = "[hidden]"

// mask returns a copy of the input without the values of hidden names, at any
// depth. A file becomes its name and size.
func mask(value any, hidden []string) any {
	switch value := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(value))
		for name, inner := range value {
			if isHidden(name, hidden) {
				out[name] = hiddenValue
			} else {
				out[name] = mask(inner, hidden)
			}
		}

		return out
	case []any:
		out := make([]any, len(value))
		for i, inner := range value {
			out[i] = mask(inner, hidden)
		}

		return out
	case *web.Upload:
		return fmt.Sprintf("[file %s, %d bytes]", value.Name, value.Size)
	}

	return value
}

func isHidden(name string, hidden []string) bool {
	name = normalize(name)
	for _, pattern := range hidden {
		if ok, _ := path.Match(pattern, name); ok {
			return true
		}
	}

	return false
}

func normalizeAll(patterns []string) []string {
	out := make([]string, len(patterns))
	for i, pattern := range patterns {
		out[i] = normalize(pattern)
	}

	return out
}

// normalize keeps lower case letters, digits and "*".
func normalize(name string) string {
	return strings.Map(func(r rune) rune {
		if r == '*' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}

		return -1
	}, strings.ToLower(name))
}
