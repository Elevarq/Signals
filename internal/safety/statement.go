package safety

import (
	"regexp"
	"strings"
)

// Only match structured credentials (INV-SIGNALS-07, #188). Arbitrary SQL
// literals, comments and user-defined code are outside this contract (#189).
const (
	sqlSpace         = `(?:\s|/\*.*?\*/|--[^\n]*\n)*`
	passwordClause   = `password(?:(?:\s+for\s+\S+)?\s*=\s*(?:password\s*\()?|\s*\()?`
	identifiedClause = `identified\s+(?:(?:with|via)\s+\S+\s+)?(?:by|as|using)(?:\s+password)?`
)

// Capture either a quoted value's delimiter or an unquoted conninfo
// password. The latter can contain escaped spaces and SQL-doubled quotes.
var credentialStart = regexp.MustCompile(`(?is)\b(?:` +
	`(?:` + passwordClause + `|` + identifiedClause + `|credentials)` + sqlSpace +
	`e?('|"|\$(?:[a-z_]\w*)?\$)|` +
	`password\s*=\s*((?:\\.|''|[^\s'])+))`)

// MySQL can require the previous credential immediately after a new one.
var replaceCredential = regexp.MustCompile(`(?i)^\s+replace\s*(['"])`)
var connectionURI = regexp.MustCompile(`(?i)(\b(?:postgres(?:ql)?|mysql|mariadb|clickhouse|singlestore)://[^@:/\s'"]*:)[^@/\s'"]*(@|$)`)

var parameter = regexp.MustCompile(`^(?:\$\d+|\?)[,;)]*$`)

// RedactStatementSecrets preserves the surrounding SQL. A returned snippet
// may end inside a literal, so a missing closing quote masks through EOF.
func RedactStatementSecrets(s string) string {
	if strings.Contains(s, "://") {
		s = connectionURI.ReplaceAllString(s, "$1<redacted>$2")
	}
	var out strings.Builder
	for {
		match := credentialStart.FindStringSubmatchIndex(s)
		if match == nil {
			if out.Len() == 0 {
				return s
			}
			out.WriteString(s)
			return out.String()
		}
		if match[4] >= 0 {
			if parameter.MatchString(s[match[4]:match[5]]) {
				out.WriteString(s[:match[5]])
			} else {
				out.WriteString(s[:match[4]])
				out.WriteString("<redacted>")
			}
			s = s[match[5]:]
			continue
		}

		delim := s[match[2]:match[3]]
		prefix := s[:match[2]]
		s = s[match[3]:]
		// Embedded libpq passwords can be quoted inside a SQL string:
		// dblink('host=h password=''value'' ...', ...).
		if delim == "'" && strings.HasPrefix(s, "'") && strings.HasSuffix(strings.TrimSpace(prefix), "=") {
			delim = "''"
			s = s[1:]
		}
		out.WriteString(prefix)
		out.WriteString(delim)
		out.WriteString("<redacted>")
		out.WriteString(delim)
		s = afterCredential(s, delim)
		if replacement := replaceCredential.FindStringSubmatchIndex(s); replacement != nil {
			out.WriteString(s[:replacement[1]])
			out.WriteString("<redacted>")
			delim = s[replacement[2]:replacement[3]]
			out.WriteString(delim)
			s = afterCredential(s[replacement[1]:], delim)
		}
	}
}

func afterCredential(s, delim string) string {
	if strings.HasPrefix(delim, "$") {
		_, rest, _ := strings.Cut(s, delim)
		return rest
	}
	doubled := delim + delim
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '\\':
			i++ // backslash escape
		case strings.HasPrefix(s[i:], doubled):
			i += 2*len(delim) - 1 // SQL doubled quote
		case strings.HasPrefix(s[i:], delim):
			return s[i+len(delim):]
		}
	}
	return ""
}

// StatementValue handles both driver text representations. Unknown types
// cannot be scrubbed, so never pass them through as raw diagnostic data.
func StatementValue(v any) any {
	switch s := v.(type) {
	case string:
		return RedactStatementSecrets(s)
	case []byte:
		return RedactStatementSecrets(string(s))
	default:
		return nil
	}
}
