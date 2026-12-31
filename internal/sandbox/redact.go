package sandbox

import (
	"regexp"
	"slices"
	"strings"
)

var (
	secretFlag  = regexp.MustCompile(`(?i)^--(accessToken|session|clientId|xuid|username|uuid|userProperties|proxyUser|proxyPass)$`)
	secretValue = regexp.MustCompile(`(?i)^(--(?:accessToken|session|clientId|xuid|username|uuid|userProperties|proxyUser|proxyPass)=|-D[^=]*(?:token|secret|password|key)[^=]*=).+`)
	secretText  = regexp.MustCompile(`(token:)[^\s]+|eyJ[\w-]+\.[\w-]+\.[\w-]+`)
)

// Redact hides login secrets and account names in a command before it is shown, so that the output
// of --dry-run is safe to copy to someone else.
func Redact(args []string) []string {
	out := slices.Clone(args)
	for i, a := range out {
		switch {
		case i > 0 && secretFlag.MatchString(args[i-1]):
			out[i] = "REDACTED"
		case secretValue.MatchString(a):
			out[i] = a[:strings.Index(a, "=")+1] + "REDACTED"
		default:
			out[i] = secretText.ReplaceAllString(a, "${1}REDACTED")
		}
	}
	return out
}
