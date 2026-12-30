package safety

import (
	"regexp"
	"strings"
)

// StringSyntax distinguishes ordinary PostgreSQL strings from the escape
// syntax used by MySQL-wire engines and ClickHouse. PostgreSQL E strings
// explicitly opt in to backslash escapes.
type StringSyntax int

const (
	PostgreSQLStrings StringSyntax = iota
	BackslashStrings
)

// Only match structured credentials (INV-SIGNALS-07, #188). Arbitrary SQL
// literals, comments and user-defined code are outside this contract (#189).
const (
	sqlComment       = `(?:/\*(?:[^*]|\*+[^*/])*\*+/|--[^\n]*\n)`
	sqlGap           = `(?:\s|` + sqlComment + `)`
	sqlSpace         = sqlGap + `*`
	sqlSep           = sqlGap + `+`
	passwordClause   = `password(?:(?:\s+for\s+\S+)?\s*=\s*(?:password\s*\()?|\s*\()?`
	identifiedClause = `identified` + sqlSep +
		`(?:(?:with|via)` + sqlSep + `\S+` + sqlSep + `)?` +
		`(?:by|as|using)(?:` + sqlSep + `password)?`
)

// Capture either a quoted value's delimiter or an unquoted conninfo
// password. The latter can contain escaped spaces and SQL-doubled quotes.
var credentialStart = regexp.MustCompile(`(?is)\b(?:` +
	`(?:` + passwordClause + `|` + identifiedClause + `|credentials)` + sqlSpace +
	`e?('|"|\$(?:[a-z_]\w*)?\$)|` +
	`password\s*=\s*((?:\\.|''|[^\s'])+))`)

// MySQL can require the previous credential immediately after a new one.
var replaceCredential = regexp.MustCompile(`(?i)^` + sqlSpace + `replace` + sqlSpace + `(['"])`)

// PostgreSQL joins quoted literals separated by whitespace containing a
// newline, including a line comment. Each fragment can carry credentials.
var continuation = regexp.MustCompile(`^` + sqlSpace + `'`)
var connectionURI = regexp.MustCompile(`(?i)(\b(?:postgres(?:ql)?|mysql|mariadb|clickhouse|singlestore)://[^@:/\s'"]*:)[^@/\s'"]*(@|$)`)

var parameter = regexp.MustCompile(`^(?:\$\d+|\?)[,;)]*$`)

// Track outer SQL quotes across successive credentials in the same
// connection string. A quote in a comment or quoted identifier outside
// a literal must not turn nested conninfo quoting into an empty assignment.
var sqlQuoteOrSkip = regexp.MustCompile(sqlComment + `|"(?:[^"]|"")*"|'`)

func insideSQLString(s string, inside bool) bool {
	for {
		if inside {
			_, rest, found := strings.Cut(s, "'")
			if !found {
				return true
			}
			// A doubled quote immediately reopens the string.
			s, inside = rest, false
		} else {
			token := sqlQuoteOrSkip.FindStringIndex(s)
			if token == nil {
				return false
			}
			inside = s[token[0]] == '\''
			s = s[token[1]:]
		}
	}
}

// RedactStatementSecrets preserves the surrounding SQL. A returned snippet
// may end inside a literal, so a missing closing quote masks through EOF.
func RedactStatementSecrets(s string, syntax StringSyntax) string {
	if strings.Contains(s, "://") {
		s = connectionURI.ReplaceAllString(s, "$1<redacted>$2")
	}
	var out strings.Builder
	inString := false
	for {
		match := credentialStart.FindStringSubmatchIndex(s)
		if match == nil {
			if out.Len() == 0 {
				return s
			}
			out.WriteString(s)
			return out.String()
		}
		inString = insideSQLString(s[:match[0]], inString)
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
		// A top-level password = '' is an empty SQL value.
		if inString && delim == "'" && strings.HasPrefix(s, "'") && strings.HasSuffix(strings.TrimSpace(prefix), "=") {
			delim = "''"
			s = s[1:]
		}
		out.WriteString(prefix)
		out.WriteString(delim)
		out.WriteString("<redacted>")
		out.WriteString(delim)
		escapes := syntax == BackslashStrings || delim == "''" || strings.HasSuffix(prefix, "E") || strings.HasSuffix(prefix, "e")
		s = afterCredential(s, delim, escapes)
		if syntax == PostgreSQLStrings && delim == "'" {
			for {
				more := continuation.FindString(s)
				if !strings.ContainsAny(more, "\n\r") {
					break
				}
				out.WriteString(more)
				out.WriteString("<redacted>'")
				s = afterCredential(s[len(more):], delim, escapes)
			}
		}
		if replacement := replaceCredential.FindStringSubmatchIndex(s); replacement != nil {
			out.WriteString(s[:replacement[1]])
			out.WriteString("<redacted>")
			delim = s[replacement[2]:replacement[3]]
			out.WriteString(delim)
			s = afterCredential(s[replacement[1]:], delim, true)
		}
	}
}

func afterCredential(s, delim string, escapes bool) string {
	if strings.HasPrefix(delim, "$") {
		_, rest, _ := strings.Cut(s, delim)
		return rest
	}
	doubled := delim + delim
	for i := 0; i < len(s); i++ {
		switch {
		case escapes && s[i] == '\\':
			i++ // backslash escape
			if delim == "''" && strings.HasPrefix(s[i:], delim) {
				i++ // libpq quote escaped inside the outer SQL literal
			}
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
func StatementValue(v any, syntax StringSyntax) any {
	switch s := v.(type) {
	case string:
		return RedactStatementSecrets(s, syntax)
	case []byte:
		return RedactStatementSecrets(string(s), syntax)
	default:
		return nil
	}
}
