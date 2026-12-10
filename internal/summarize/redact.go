package summarize

import (
	"regexp"
	"unicode"
)

const redacted = "[redacted]"

// tokenPatterns match whole credentials with a known prefix.
var tokenPatterns = []*regexp.Regexp{
	regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{16,}`),
	regexp.MustCompile(`\bxai-[A-Za-z0-9_-]{16,}`),
	regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{20,}`),
	regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{20,}`),
	regexp.MustCompile(`\bxox[abeoprs]-[A-Za-z0-9-]{10,}`),
	regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`),
}

// keyValue matches name=value or name: value where the name ends in key,
// token, secret, or password. The name and separator are kept.
var keyValue = regexp.MustCompile(`(?i)\b([A-Za-z0-9_]*(?:key|token|secret|password|passwd))(\s*[=:]\s*)(\S+)`)

// bearer matches an HTTP bearer credential; the scheme word is kept.
var bearer = regexp.MustCompile(`(?i)\b(bearer\s+)[A-Za-z0-9._~+/=-]{16,}`)

var (
	longHex = regexp.MustCompile(`\b[0-9a-fA-F]{32,}\b`)
	// longRun is a base64-ish run. "/" is left out so file paths never
	// match; a run only counts when it mixes digits, upper, and lower case.
	longRun = regexp.MustCompile(`[A-Za-z0-9+_-]{32,}={0,2}`)
)

// redactSecrets replaces text that looks like a credential with
// "[redacted]": prefixed API keys and tokens (sk-, xai-, ghp_ and other
// GitHub tokens, Slack xox, AWS AKIA), bearer credentials, key=value pairs, hex runs of 32+ characters, and long
// mixed-case base64 runs. It errs toward redacting; a summary line loses
// little when an identifier is hidden.
func redactSecrets(s string) string {
	for _, re := range tokenPatterns {
		s = re.ReplaceAllString(s, redacted)
	}
	s = bearer.ReplaceAllString(s, "${1}"+redacted)
	s = keyValue.ReplaceAllString(s, "${1}${2}"+redacted)
	s = longHex.ReplaceAllString(s, redacted)
	return longRun.ReplaceAllStringFunc(s, func(run string) string {
		if mixedClasses(run) {
			return redacted
		}
		return run
	})
}

func mixedClasses(s string) bool {
	var digit, upper, lower bool
	for _, r := range s {
		switch {
		case unicode.IsDigit(r):
			digit = true
		case unicode.IsUpper(r):
			upper = true
		case unicode.IsLower(r):
			lower = true
		}
	}
	return digit && upper && lower
}
