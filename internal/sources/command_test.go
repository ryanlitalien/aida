package sources

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ryanlitalien/aida/internal/config"
	"github.com/ryanlitalien/aida/internal/execx"
)

// shellSyntax are queries a shell would act on. Each would create the file
// "pwned" in the working directory if any part of it were run.
var shellSyntax = []string{
	`x; touch pwned`,
	`x && touch pwned`,
	`x | touch pwned`,
	"x\ntouch pwned",
	`$(touch pwned)`,
	"`touch pwned`",
	`x > pwned`,
	`"; touch pwned; "`,
	`'; touch pwned; '`,
	`" $(touch pwned) "`,
	`' $(touch pwned) '`,
	`it's; touch pwned`,
	`\"; touch pwned #`,
}

func assertNotRun(t *testing.T, dir, what string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(dir, "pwned")); err == nil {
		t.Fatalf("shell syntax in the query was run: %s", what)
	}
}

func TestRunTemplateNeverRunsTheQuery(t *testing.T) {
	templates := []string{
		`printf '%s\n' {query}`,
		`printf '%s\n' "{query}"`,
		`printf '%s\n' '{query}'`,
		`printf '%s\n' a{query}b`,
		`printf '%s\n' "a {query} b" | cat`,
		`printf '%s\n' {query} | cat`,
		`echo "$(printf '%s' "{query}")"`,
		"cat <<END\n{query}\nEND",
		`sh -c 'printf "%s\n" "$1"' _ "{query}"`,
	}
	for _, tmpl := range templates {
		for _, q := range shellSyntax {
			dir := t.TempDir()
			if _, err := runTemplate(context.Background(), tmpl, q, execx.RunOpts{Dir: dir}); err != nil {
				t.Errorf("%q with %q: %v", tmpl, q, err)
			}
			assertNotRun(t, dir, tmpl+" with "+q)
		}
	}
}

func TestRunTemplateArguments(t *testing.T) {
	tests := []struct{ tmpl, query, want string }{
		{`printf '[%s]' {query}`, `pr list --repo a/b`, `[pr][list][--repo][a/b]`},
		{`printf '[%s]' {query}`, `--search "is:open bug" x`, `[--search][is:open bug][x]`},
		{`printf '[%s]' {query}`, `a; b | c`, `[a;][b][|][c]`},
		{`printf '[%s]' {query}`, `what's new`, `[what's new]`},
		{`printf '[%s]' {query}`, `* ~ $HOME`, `[*][~][$HOME]`},
		{`printf '[%s]' "{query}"`, `select "a" from b`, `[select "a" from b]`},
		{`printf '[%s]' '{query}'`, `it's $HOME`, `[it's $HOME]`},
		{`printf '[%s]' "http://x/{query}?a=1&b=2"`, `AFRM`, `[http://x/AFRM?a=1&b=2]`},
		{`printf '[%s]' {query} | tr a b`, `a c`, `[b][c]`},
		{`printf '[%s]' "\"{query}\""`, `x y`, `["x y"]`},
	}
	for _, tc := range tests {
		res, err := runTemplate(context.Background(), tc.tmpl, tc.query, execx.RunOpts{})
		if err != nil || string(res.Stdout) != tc.want {
			t.Errorf("%q with %q = %q, %v; want %q", tc.tmpl, tc.query, res.Stdout, err, tc.want)
		}
	}
}

func TestCompileTemplateRefusesNestedCode(t *testing.T) {
	for _, tmpl := range []string{
		`sh -c "tool {query}"`,
		`/bin/bash -lc 'tool {query}'`,
		`bash -c {query}`,
		`cd /x && zsh -c "{query}"`,
		`python3 -c "print('{query}')"`,
		`node -e "{query}"`,
		`sh -c"tool {query}"`,
		`{query}`,
		`cd /x && {query}`,
		`eval {query}`,
		`eval "tool {query}"`,
		`ssh host "tool {query}"`,
		`ssh host 'tool "{query}"'`,
		`ssh host tool "{query}"`,
	} {
		if script, _, err := compileTemplate(tmpl); err == nil {
			t.Errorf("%q was accepted as %q", tmpl, script)
		}
	}
	for _, tmpl := range []string{
		`gh {query}`,
		`push {query}`,
		`curl "https://x/{query}" | python3 -c "import sys"`,
		`sh -c 'tool "$1"' _ {query}`,
		`ssh -p 22 host /opt/ask {query}`,
	} {
		if _, _, err := compileTemplate(tmpl); err != nil {
			t.Errorf("%q was refused: %v", tmpl, err)
		}
	}
}

// ssh joins its arguments with spaces and the remote shell parses the result.
// A stand-in ssh does the same locally.
func TestRunTemplateQuotesForSSH(t *testing.T) {
	bin := t.TempDir()
	fake := "#!/bin/sh\nshift\nexec sh -c \"$*\"\n"
	if err := os.WriteFile(filepath.Join(bin, "ssh"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, q := range shellSyntax {
		dir := t.TempDir()
		if _, err := runTemplate(context.Background(), `ssh host echo {query}`, q, execx.RunOpts{Dir: dir}); err != nil {
			t.Errorf("%q: %v", q, err)
		}
		assertNotRun(t, dir, "ssh with "+q)
	}
	res, err := runTemplate(context.Background(), `ssh host echo {query}`, `status "a  b" $HOME`, execx.RunOpts{})
	if err != nil || strings.TrimSpace(string(res.Stdout)) != `status a  b $HOME` {
		t.Errorf("got %q, %v", res.Stdout, err)
	}
}

func TestSplitWords(t *testing.T) {
	tests := []struct {
		in   string
		want []string
	}{
		{"", nil},
		{"  a\tb\nc ", []string{"a", "b", "c"}},
		{`--author="Jo Doe" -5`, []string{"--author=Jo Doe", "-5"}},
		{`a '' "b \"c\""`, []string{"a", "", `b "c"`}},
		{`'a\b' "c\d" e\ f`, []string{`a\b`, `c\d`, "e f"}},
		{`unclosed "quote here`, []string{`unclosed "quote here`}},
	}
	for _, tc := range tests {
		if got := splitWords(tc.in); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("splitWords(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestAdaptersNeverRunTheQuery(t *testing.T) {
	for _, q := range shellSyntax {
		dir := t.TempDir()
		t.Chdir(dir)
		if err := os.WriteFile("doc.md", []byte("hello\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		src := config.Source{Path: dir}
		_, _ = (&GrepAdapter{}).Execute(context.Background(), q, src)
		assertNotRun(t, dir, "grep with "+q)

		src.Exec = map[string]string{"query": "echo {query}"}
		_, _ = (&ExecAdapter{}).Execute(context.Background(), q, src)
		assertNotRun(t, dir, "exec with "+q)
		_, _ = (&NotionAdapter{}).Execute(context.Background(), q, src)
		assertNotRun(t, dir, "notion with "+q)
	}
}

func TestGitAdapterArguments(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	dir := t.TempDir()
	t.Chdir(dir)
	for _, args := range [][]string{
		{"init", "-q"},
		{"-c", "user.name=Jo Doe", "-c", "user.email=jo@example.com", "commit", "-q", "--allow-empty", "-m", "first"},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	src := config.Source{Path: dir}
	r, err := (&GitAdapter{}).Execute(context.Background(), `git log --author="Jo Doe" -5`, src)
	if err != nil || len(r.Artifacts) != 1 || !strings.Contains(r.Artifacts[0].Snippet, "first") {
		t.Fatalf("got %+v, %v", r, err)
	}
	for _, q := range append([]string{"--output=pwned", "--output pwned", `"--output=pwned"`}, shellSyntax...) {
		_, _ = (&GitAdapter{}).Execute(context.Background(), q, src)
		assertNotRun(t, dir, "git with "+q)
	}
}

func TestGrepAdapterQueryStartingWithDash(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "doc.md"), []byte("use --verbose here\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := (&GrepAdapter{}).Execute(context.Background(), "--verbose", config.Source{Path: dir})
	if err != nil || len(r.Artifacts) != 1 {
		t.Fatalf("got %+v, %v", r, err)
	}
}
