package migrationx_test

import (
	"slices"
	"testing"

	"github.com/Wigata-Intech/w-tools/cli/migrationx"
)

// scanInput is one ParseScript invocation: the file source and the
// dialect's backslash-escape and dollar-quote flags.
type scanInput struct {
	src       string
	backslash bool
	dollar    bool
}

// scanExpected is the parse outcome: the split statements, the
// no-transaction flag, and the exact error text ("" means success).
type scanExpected struct {
	statements []string
	noTx       bool
	errMsg     string
}

func TestParseScript(t *testing.T) {
	tests := []struct {
		name     string
		input    scanInput
		expected scanExpected
	}{
		{
			name:     "single statement without a trailing semicolon",
			input:    scanInput{src: "CREATE TABLE t (id INTEGER)"},
			expected: scanExpected{statements: []string{"CREATE TABLE t (id INTEGER)"}},
		},
		{
			name:     "single statement with a trailing semicolon",
			input:    scanInput{src: "CREATE TABLE t (id INTEGER);\n"},
			expected: scanExpected{statements: []string{"CREATE TABLE t (id INTEGER)"}},
		},
		{
			name:  "multiple statements split on semicolons",
			input: scanInput{src: "CREATE TABLE a (id INTEGER);\nCREATE TABLE b (id INTEGER);\n"},
			expected: scanExpected{statements: []string{
				"CREATE TABLE a (id INTEGER)",
				"CREATE TABLE b (id INTEGER)",
			}},
		},
		{
			name:     "semicolon inside single quotes not split",
			input:    scanInput{src: "INSERT INTO t VALUES ('a; b');"},
			expected: scanExpected{statements: []string{"INSERT INTO t VALUES ('a; b')"}},
		},
		{
			name:     "semicolon inside double quotes not split",
			input:    scanInput{src: `SELECT "a; b";`},
			expected: scanExpected{statements: []string{`SELECT "a; b"`}},
		},
		{
			name:     "semicolon inside backticks not split",
			input:    scanInput{src: "SELECT `a; b`;"},
			expected: scanExpected{statements: []string{"SELECT `a; b`"}},
		},
		{
			name:  "postgres anonymous dollar body keeps its semicolons",
			input: scanInput{src: "CREATE FUNCTION f() RETURNS int AS $$\nBEGIN\n\tRETURN 1;\nEND;\n$$ LANGUAGE plpgsql;\nSELECT 2;\n", dollar: true},
			expected: scanExpected{statements: []string{
				"CREATE FUNCTION f() RETURNS int AS $$\nBEGIN\n\tRETURN 1;\nEND;\n$$ LANGUAGE plpgsql",
				"SELECT 2",
			}},
		},
		{
			name:     "postgres tagged dollar body ignores an inner anonymous delimiter",
			input:    scanInput{src: "DO $body$ BEGIN PERFORM $$x;$$; END $body$;\n", dollar: true},
			expected: scanExpected{statements: []string{"DO $body$ BEGIN PERFORM $$x;$$; END $body$"}},
		},
		{
			name:     "postgres a different tag does not close the dollar body",
			input:    scanInput{src: "DO $a$ x; $b$ y; $a$;\n", dollar: true},
			expected: scanExpected{statements: []string{"DO $a$ x; $b$ y; $a$"}},
		},
		{
			name:     "postgres an apostrophe inside a dollar body opens no quote",
			input:    scanInput{src: "DO $$ BEGIN -- don't; stop\nEND $$;\nSELECT 1;\n", dollar: true},
			expected: scanExpected{statements: []string{"DO $$ BEGIN -- don't; stop\nEND $$", "SELECT 1"}},
		},
		{
			name:     "postgres annotation text inside a dollar body stays literal",
			input:    scanInput{src: "DO $$\n-- migrationx:bogus\n$$;\n", dollar: true},
			expected: scanExpected{statements: []string{"DO $$\n-- migrationx:bogus\n$$"}},
		},
		{
			name:     "postgres a dollar inside an identifier opens nothing",
			input:    scanInput{src: "SELECT a$b$c;\nSELECT 2;\n", dollar: true},
			expected: scanExpected{statements: []string{"SELECT a$b$c", "SELECT 2"}},
		},
		{
			name:     "postgres a positional parameter opens nothing",
			input:    scanInput{src: "PREPARE p AS SELECT $1;\nSELECT 2;\n", dollar: true},
			expected: scanExpected{statements: []string{"PREPARE p AS SELECT $1", "SELECT 2"}},
		},
		{
			name:     "postgres a tag broken by a semicolon opens nothing",
			input:    scanInput{src: "SELECT $abc;\nSELECT 2;", dollar: true},
			expected: scanExpected{statements: []string{"SELECT $abc", "SELECT 2"}},
		},
		{
			name:     "postgres a tag running to the end of the line opens nothing",
			input:    scanInput{src: "SELECT $abc\nFROM t;\nSELECT 2;", dollar: true},
			expected: scanExpected{statements: []string{"SELECT $abc\nFROM t", "SELECT 2"}},
		},
		{
			name:     "postgres a dollar inside a single-quoted string opens nothing",
			input:    scanInput{src: "SELECT '$$';\nSELECT 2;\n", dollar: true},
			expected: scanExpected{statements: []string{"SELECT '$$'", "SELECT 2"}},
		},
		{
			name:     "dollar quotes off for sqlite and mysql still split after $$",
			input:    scanInput{src: "SELECT $$; SELECT 2"},
			expected: scanExpected{statements: []string{"SELECT $$", "SELECT 2"}},
		},
		{
			name:     "doubled quote escapes inside a string",
			input:    scanInput{src: "INSERT INTO t VALUES ('it''s; fine');"},
			expected: scanExpected{statements: []string{"INSERT INTO t VALUES ('it''s; fine')"}},
		},
		{
			name:     "mysql backslash escape keeps the quote open",
			input:    scanInput{src: `SELECT 'a\'b; c';`, backslash: true},
			expected: scanExpected{statements: []string{`SELECT 'a\'b; c'`}},
		},
		{
			name:  "sqlite literal backslash lets the quote close and splits",
			input: scanInput{src: `SELECT 'a\'b; c\'';`},
			expected: scanExpected{statements: []string{
				`SELECT 'a\'b`,
				`c\''`,
			}},
		},
		{
			name:  "semicolon in a line comment not split",
			input: scanInput{src: "-- setup; note the semicolon\nCREATE TABLE t (id INTEGER);\n"},
			expected: scanExpected{statements: []string{
				"-- setup; note the semicolon\nCREATE TABLE t (id INTEGER)",
			}},
		},
		{
			name:     "trailing comment after the final semicolon is dropped, not executed",
			input:    scanInput{src: "SELECT 1; -- done; really\n"},
			expected: scanExpected{statements: []string{"SELECT 1"}},
		},
		{
			name:     "near-miss annotation without the space aborts",
			input:    scanInput{src: "--migrationx:no-transaction\nSELECT 1;\n"},
			expected: scanExpected{errMsg: `line 1: unknown migrationx annotation: "--migrationx:no-transaction"`},
		},
		{
			name:     "mysql hash comment does not split or execute",
			input:    scanInput{src: "# note; here\nSELECT 1;\n", backslash: true},
			expected: scanExpected{statements: []string{"# note; here\nSELECT 1"}},
		},
		{
			name:     "comment-only file yields no statements",
			input:    scanInput{src: "-- header\n/* block; */\n"},
			expected: scanExpected{statements: nil},
		},
		{
			name:     "semicolon in a block comment spanning lines not split",
			input:    scanInput{src: "/* multi\nline; comment */\nSELECT 1;\n"},
			expected: scanExpected{statements: []string{"/* multi\nline; comment */\nSELECT 1"}},
		},
		{
			name: "statement region keeps semicolons and flushes as one",
			input: scanInput{src: "CREATE TABLE t (id INTEGER);\n" +
				"-- migrationx:statement begin\n" +
				"CREATE TRIGGER trg AFTER INSERT ON t BEGIN\n" +
				"UPDATE t SET id = 1;\n" +
				"END;\n" +
				"-- migrationx:statement end\n" +
				"SELECT 1;\n"},
			expected: scanExpected{statements: []string{
				"CREATE TABLE t (id INTEGER)",
				"CREATE TRIGGER trg AFTER INSERT ON t BEGIN\nUPDATE t SET id = 1;\nEND;",
				"SELECT 1",
			}},
		},
		{
			name:  "no-transaction annotation sets the flag",
			input: scanInput{src: "-- migrationx:no-transaction\nCREATE INDEX i ON t (id);\n"},
			expected: scanExpected{
				statements: []string{"CREATE INDEX i ON t (id)"},
				noTx:       true,
			},
		},
		{
			name:     "annotation text inside an open quote stays literal",
			input:    scanInput{src: "SELECT 'a\n-- migrationx:bogus\nb';"},
			expected: scanExpected{statements: []string{"SELECT 'a\n-- migrationx:bogus\nb'"}},
		},
		{
			name:  "crlf line endings",
			input: scanInput{src: "-- migrationx:no-transaction\r\nSELECT 1;\r\nSELECT 2;\r\n"},
			expected: scanExpected{
				statements: []string{"SELECT 1", "SELECT 2"},
				noTx:       true,
			},
		},
		{
			name:     "empty file yields no statements",
			input:    scanInput{src: ""},
			expected: scanExpected{},
		},
		{
			name:     "nested statement begin",
			input:    scanInput{src: "-- migrationx:statement begin\n-- migrationx:statement begin\n"},
			expected: scanExpected{errMsg: "line 2: statement begin inside an open statement region"},
		},
		{
			name:     "statement end without a begin",
			input:    scanInput{src: "-- migrationx:statement end\n"},
			expected: scanExpected{errMsg: "line 1: statement end without a begin"},
		},
		{
			name:     "unknown annotation",
			input:    scanInput{src: "SELECT 1;\n-- migrationx:bogus\n"},
			expected: scanExpected{errMsg: `line 2: unknown migrationx annotation: "-- migrationx:bogus"`},
		},
		{
			name:     "statement region never closed",
			input:    scanInput{src: "-- migrationx:statement begin\nSELECT 1;\n"},
			expected: scanExpected{errMsg: "statement region never closed"},
		},
		{
			name:     "unterminated quote",
			input:    scanInput{src: "SELECT 'oops\n"},
			expected: scanExpected{errMsg: "unterminated quote or comment at end of file"},
		},
		{
			name:     "unterminated block comment",
			input:    scanInput{src: "/* oops\n"},
			expected: scanExpected{errMsg: "unterminated quote or comment at end of file"},
		},
		{
			name:     "postgres unterminated dollar body",
			input:    scanInput{src: "DO $$ BEGIN\n", dollar: true},
			expected: scanExpected{errMsg: "unterminated quote or comment at end of file"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			statements, noTx, err := migrationx.ParseScript(tt.input.src, tt.input.backslash, tt.input.dollar)
			if tt.expected.errMsg != "" {
				if err == nil {
					t.Fatalf("ParseScript succeeded, want error %q", tt.expected.errMsg)
				}
				if err.Error() != tt.expected.errMsg {
					t.Fatalf("error = %q, want %q", err, tt.expected.errMsg)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseScript: %v", err)
			}
			if !slices.Equal(statements, tt.expected.statements) {
				t.Errorf("statements = %q, want %q", statements, tt.expected.statements)
			}
			if noTx != tt.expected.noTx {
				t.Errorf("noTx = %t, want %t", noTx, tt.expected.noTx)
			}
		})
	}
}
