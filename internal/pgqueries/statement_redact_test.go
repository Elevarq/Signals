package pgqueries

import "testing"

// REDACT-R002 / REDACT-R003 (pg_stat_statements_v1, #188): RedactStatementSecrets
// masks structured credential literals in statement text while leaving everything
// else untouched. Written failing before the implementation exists.
func TestRedactStatementSecrets(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "create role password (the reported leak)",
			in:   "CREATE ROLE signals WITH LOGIN PASSWORD 'monitor_pass'",
			want: "CREATE ROLE signals WITH LOGIN PASSWORD '<redacted>'",
		},
		{
			name: "alter user encrypted password",
			in:   "ALTER USER bob ENCRYPTED PASSWORD 'sekret-123'",
			want: "ALTER USER bob ENCRYPTED PASSWORD '<redacted>'",
		},
		{
			name: "alter role password with special chars",
			in:   "ALTER ROLE admin PASSWORD 'p@ss w0rd!$%'",
			want: "ALTER ROLE admin PASSWORD '<redacted>'",
		},
		{
			name: "conninfo password= in dblink",
			in:   "SELECT dblink('host=db port=5432 password=topsecret dbname=app', 'select 1')",
			want: "SELECT dblink('host=db port=5432 password=<redacted> dbname=app', 'select 1')",
		},
		{
			name: "create subscription connection conninfo",
			in:   "CREATE SUBSCRIPTION s CONNECTION 'host=h dbname=d user=u password=hunter2' PUBLICATION p",
			want: "CREATE SUBSCRIPTION s CONNECTION 'host=h dbname=d user=u password=<redacted>' PUBLICATION p",
		},
		{
			name: "parameterized DML is unchanged (no over-redaction)",
			in:   "SELECT * FROM users WHERE id = $1 AND token = $2",
			want: "SELECT * FROM users WHERE id = $1 AND token = $2",
		},
		{
			name: "the word password without a value is unchanged",
			in:   "SELECT count(*) FROM audit WHERE event = 'password_reset'",
			want: "SELECT count(*) FROM audit WHERE event = 'password_reset'",
		},
		{
			name: "empty string",
			in:   "",
			want: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := RedactStatementSecrets(tc.in)
			if got != tc.want {
				t.Errorf("RedactStatementSecrets(%q)\n  got:  %q\n  want: %q", tc.in, got, tc.want)
			}
			if tc.want != tc.in && got == tc.in {
				t.Errorf("secret was NOT redacted: %q", got)
			}
		})
	}
}

func TestStructuredStatementCredentials(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{`ALTER ROLE r PASSWORD 'a\''SYNTHETIC'`, "ALTER ROLE r PASSWORD '<redacted>'"},
		{`ALTER ROLE r PASSWORD 'a\''SYNTHETIC`, "ALTER ROLE r PASSWORD '<redacted>'"},
		{`ALTER ROLE r PASSWORD 'ends\' VALID UNTIL 'tomorrow'`, "ALTER ROLE r PASSWORD '<redacted>' VALID UNTIL 'tomorrow'"},
		{`ALTER ROLE r PASSWORD e'a\'SYNTHETIC' VALID UNTIL 'tomorrow'`, "ALTER ROLE r PASSWORD e'<redacted>' VALID UNTIL 'tomorrow'"},
		{`UPDATE t SET password = '', status = 'ok' WHERE id = 1`, "UPDATE t SET password = '<redacted>', status = 'ok' WHERE id = 1"},
		{`UPDATE t SET password = '' WHERE id = 1`, "UPDATE t SET password = '<redacted>' WHERE id = 1"},
		{`SELECT dblink('password='',SYNTHETIC'' host=h', 'SELECT 1')`, "SELECT dblink('password=''<redacted>'' host=h', 'SELECT 1')"},
		{`SELECT dblink('password=''SYNTHETIC`, "SELECT dblink('password=''<redacted>''"},
		{`SELECT dblink('password=''a\''SYNTHETIC'' host=h', 'SELECT 1')`, "SELECT dblink('password=''<redacted>'' host=h', 'SELECT 1')"},
		{`/* client's link */ SELECT dblink('password=''SYNTHETIC'' host=h', 'SELECT 1')`, "/* client's link */ SELECT dblink('password=''<redacted>'' host=h', 'SELECT 1')"},
		{"ALTER ROLE r PASSWORD 'abc'\n'SYNTHETIC' VALID UNTIL 'tomorrow'", "ALTER ROLE r PASSWORD '<redacted>'\n'<redacted>' VALID UNTIL 'tomorrow'"},
		{"ALTER ROLE r PASSWORD 'abc' -- note\n'SYNTHETIC'\n'other", "ALTER ROLE r PASSWORD '<redacted>' -- note\n'<redacted>'\n'<redacted>'"},
		{"ALTER USER r IDENTIFIED /*policy*/ BY 'SYNTHETIC'", "ALTER USER r IDENTIFIED /*policy*/ BY '<redacted>'"},
		{"ALTER USER r IDENTIFIED BY 'new' /*policy*/ REPLACE /*note*/ 'SYNTHETIC'", "ALTER USER r IDENTIFIED BY '<redacted>' /*policy*/ REPLACE /*note*/ '<redacted>'"},
		{"ALTER ROLE r PASSWORD 'synthetic", "ALTER ROLE r PASSWORD '<redacted>'"},
		{"ALTER ROLE r PASSWORD 'a''synthetic' VALID UNTIL 'tomorrow'", "ALTER ROLE r PASSWORD '<redacted>' VALID UNTIL 'tomorrow'"},
		{`ALTER ROLE r PASSWORD E'a\'synthetic'`, "ALTER ROLE r PASSWORD E'<redacted>'"},
		{"CREATE ROLE r PASSWORD $tag$synthetic$tag$ LOGIN", "CREATE ROLE r PASSWORD $tag$<redacted>$tag$ LOGIN"},
		{"SELECT dblink('password=a''synthetic host=h', 'SELECT 1')", "SELECT dblink('password=<redacted> host=h', 'SELECT 1')"},
		{"SELECT dblink('password=''a synthetic'' host=h', 'SELECT 1')", "SELECT dblink('password=''<redacted>'' host=h', 'SELECT 1')"},
		{"CREATE USER r IDENTIFIED BY 'synthetic'", "CREATE USER r IDENTIFIED BY '<redacted>'"},
		{"ALTER USER r IDENTIFIED WITH sha256_password BY 'synthetic'", "ALTER USER r IDENTIFIED WITH sha256_password BY '<redacted>'"},
		{"ALTER USER r IDENTIFIED VIA mysql_native_password USING PASSWORD('synthetic')", "ALTER USER r IDENTIFIED VIA mysql_native_password USING PASSWORD('<redacted>')"},
		{"SET PASSWORD FOR r = PASSWORD('synthetic')", "SET PASSWORD FOR r = PASSWORD('<redacted>')"},
		{"SET PASSWORD = PASSWORD('synthetic')", "SET PASSWORD = PASSWORD('<redacted>')"},
		{"ALTER USER r IDENTIFIED BY 'new' REPLACE 'synthetic'", "ALTER USER r IDENTIFIED BY '<redacted>' REPLACE '<redacted>'"},
		{"CREATE ROLE r PASSWORD/* management */'synthetic'", "CREATE ROLE r PASSWORD/* management */'<redacted>'"},
		{"SELECT dblink('postgresql://u:synthetic@db/app','SELECT 1')", "SELECT dblink('postgresql://u:<redacted>@db/app','SELECT 1')"},
		{"SELECT dblink('postgresql://u:synthetic", "SELECT dblink('postgresql://u:<redacted>"},
		{"SET PASSWORD = 'synthetic'", "SET PASSWORD = '<redacted>'"},
		{"CREATE PIPELINE p CREDENTIALS '{\"key\":\"synthetic\"}'", "CREATE PIPELINE p CREDENTIALS '<redacted>'"},
		{"SELECT * FROM t WHERE password = $1;", "SELECT * FROM t WHERE password = $1;"},
		{"SELECT * FROM t WHERE password = ?", "SELECT * FROM t WHERE password = ?"},
	} {
		got := RedactStatementSecrets(tc.in)
		if got != tc.want || RedactStatementSecrets(got) != got {
			t.Errorf("%q → %q, want idempotent %q", tc.in, got, tc.want)
		}
	}
}
