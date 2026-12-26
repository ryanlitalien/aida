package sources

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/ryanlitalien/aida/internal/execx"
)

// Exec templates are shell written by the source's author. The query that
// fills them is text written by an LLM, so it must never be parsed as shell.
//
// runTemplate therefore never puts the query in the script. It hands it to
// `sh -c` out of band and swaps each {query} placeholder for a quoted
// expansion, whose value the shell does not parse again:
//
//	gh {query}             -> gh "$@"                  query split into arguments
//	db query "{query}"     -> db query "${AIDA_QUERY}" query kept as one argument
//	db query '{query}'     -> db query ''"${AIDA_QUERY}"''
const (
	queryPlaceholder = "{query}"
	queryEnvVar      = "AIDA_QUERY"
)

var (
	// interpreterCodeArg matches the text before an argument that a program
	// runs as code, such as `sh -c ` or `python3 -c `.
	interpreterCodeArg = regexp.MustCompile(`(^|[\s/;|&(])((ba|z|da|k)?sh|python[\d.]*|node|perl|ruby|php)(\s+-\S+)*\s+-\w*[cer]\s*$`)
	attachedCodeFlag   = regexp.MustCompile(`^-\w*[cer]['"]`)
	evalCommand        = regexp.MustCompile(`(^|[\s;|&(])eval\s`)
	sshCommand         = regexp.MustCompile(`(^|[\s/])ssh\s`)
)

// runTemplate runs an exec template with query filled in as plain text.
func runTemplate(ctx context.Context, tmpl, query string, opts execx.RunOpts) (execx.Result, error) {
	script, remote, err := compileTemplate(tmpl)
	if err != nil {
		return execx.Result{}, err
	}
	words := splitWords(query)
	if remote {
		// ssh joins its arguments and gives them to the remote shell, so
		// they need one more layer of quoting to arrive as text.
		for i, w := range words {
			words[i] = singleQuote(w)
		}
	}
	if opts.Env == nil {
		opts.Env = os.Environ()
	}
	opts.Env = append(opts.Env[:len(opts.Env):len(opts.Env)], queryEnvVar+"="+strings.ReplaceAll(query, "\x00", ""))
	return execx.Run(ctx, "sh", append([]string{"-c", script, "aida"}, words...), opts)
}

// compileTemplate rewrites the {query} placeholders in tmpl. It returns an
// error for templates where something other than the local shell would parse
// the query as code. remote is true when the query is passed through ssh.
func compileTemplate(tmpl string) (script string, remote bool, err error) {
	var out strings.Builder
	var quote byte // 0, '\'' or '"'
	segment, word := 0, 0
	for i := 0; i < len(tmpl); {
		if strings.HasPrefix(tmpl[i:], queryPlaceholder) {
			before := tmpl[segment:word]
			if attachedCodeFlag.MatchString(tmpl[word:i]) { // sh -c"..."
				before += "-c"
			}
			if interpreterCodeArg.MatchString(before) || evalCommand.MatchString(tmpl[segment:i]) {
				return "", false, fmt.Errorf("exec template puts {query} inside code that another interpreter runs; pass it as an argument instead, for example: sh -c 'tool \"$1\"' _ \"{query}\"")
			}
			if strings.TrimSpace(tmpl[segment:i]) == "" && !strings.Contains(tmpl[:i], "<<") { // a line of its own is fine in a heredoc
				return "", false, fmt.Errorf("exec template lets {query} choose which program runs; put a command in front of it, for example: gh {query}")
			}
			bare := quote == 0 && word == i && endsWord(tmpl[i+len(queryPlaceholder):])
			if sshCommand.MatchString(tmpl[segment:i]) {
				if !bare {
					return "", false, fmt.Errorf("exec template puts {query} inside a quoted ssh command; use it unquoted as its own argument, for example: ssh host tool {query}")
				}
				remote = true
			}
			switch {
			case bare:
				out.WriteString(`"$@"`)
			case quote == '"':
				out.WriteString("${" + queryEnvVar + "}")
			case quote == '\'':
				out.WriteString(`'"${` + queryEnvVar + `}"'`)
			default:
				out.WriteString(`"${` + queryEnvVar + `}"`)
			}
			i += len(queryPlaceholder)
			continue
		}
		c := tmpl[i]
		if c == '\\' && quote != '\'' && i+1 < len(tmpl) {
			out.WriteString(tmpl[i : i+2])
			i += 2
			continue
		}
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
		case strings.IndexByte(" \t", c) >= 0:
			word = i + 1
		case strings.IndexByte("\n;|&()", c) >= 0:
			segment, word = i+1, i+1
		}
		out.WriteByte(c)
		i++
	}
	return out.String(), remote, nil
}

// endsWord reports whether rest starts at a shell word boundary.
func endsWord(rest string) bool {
	return rest == "" || strings.IndexByte(" \t\n;|&()<>", rest[0]) >= 0
}

// splitWords splits s into arguments, honoring quotes and backslashes the way
// a shell would but expanding nothing: `;`, `|`, `$(...)` and globs stay
// literal. Text with an unclosed quote ("what's new") comes back as one word.
func splitWords(s string) []string {
	s = strings.ReplaceAll(s, "\x00", "")
	var words []string
	var cur strings.Builder
	var quote rune
	inWord := false
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case quote == '\'':
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\\' && i+1 < len(rs) && (quote == 0 || strings.ContainsRune("\"\\$`", rs[i+1])):
			i++
			cur.WriteRune(rs[i])
			inWord = true
		case quote == '"':
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote = r
			inWord = true
		case strings.ContainsRune(" \t\r\n", r):
			if inWord {
				words = append(words, cur.String())
				cur.Reset()
				inWord = false
			}
		default:
			cur.WriteRune(r)
			inWord = true
		}
	}
	if quote != 0 {
		return []string{strings.TrimSpace(s)}
	}
	if inWord {
		words = append(words, cur.String())
	}
	return words
}

// singleQuote quotes s so a POSIX shell reads it back unchanged.
func singleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
