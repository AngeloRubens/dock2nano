package gunicorn

import (
	"regexp"
	"slices"
	"strings"
)

var gunicornConfCoding = regexp.MustCompile(`^[ \t\f]*#.*?coding[:=][ \t]*([-\w.]+)`)

// gunicornConfStdlib are the modules a configuration file may import: importing a module runs its
// code, which can set names of the file, so any other module is named and withholds.
var gunicornConfStdlib = map[string]bool{
	"os": true, "sys": true, "multiprocessing": true, "math": true, "platform": true,
	"socket": true, "logging": true, "json": true, "re": true, "pathlib": true, "time": true,
}

// gunicornConfCalled are the names a value calls (the first part of each of gunicornConfCallees).
var gunicornConfCalled = map[string]bool{}

func init() {
	for c := range gunicornConfCallees {
		gunicornConfCalled[strings.SplitN(c, ".", 2)[0]] = true
	}
}

var gunicornConfRead = map[string]bool{"bind": true, "worker_class": true, "wsgi_app": true, "chdir": true}
var gunicornConfString = regexp.MustCompile(`^(?:"([^"\\]*)"|'([^'\\]*)')$`)
var gunicornConfList = regexp.MustCompile(`^\[[ \t]*(?:"([^"\\]*)"|'([^'\\]*)')[ \t]*(?:,.*)?\]$`)
var gunicornConfListOne = regexp.MustCompile(`^\[[ \t]*(?:"[^"\\]*"|'[^'\\]*')[ \t]*,?[ \t]*\]$`)
var gunicornConfAssign = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)[ \t]*=([^=].*)?$`)
var gunicornConfWord = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.]*`)
var gunicornConfImport = regexp.MustCompile(`^import[ \t]+(.+)$`)
var gunicornConfFrom = regexp.MustCompile(`^from[ \t]+(\.*[A-Za-z_][A-Za-z0-9_.]*|\.+)[ \t]+import[ \t]+(.+)$`)
var gunicornConfModule = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_][A-Za-z0-9_]*)*(?:[ \t]+as[ \t]+([A-Za-z_][A-Za-z0-9_]*))?$`)
var gunicornConfName = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)(?:[ \t]+as[ \t]+([A-Za-z_][A-Za-z0-9_]*))?$`)

// gunicornConfSettings are all the settings gunicorn knows: a name bound at the top level of the
// configuration file that is one of them and is neither read nor harmless changes what the server
// is (certfile, raw_env, user, ...).
var gunicornConfSettings = map[string]bool{}

func init() {
	for _, n := range strings.Fields(`config bind backlog workers worker_class threads worker_connections
		max_requests max_requests_jitter timeout graceful_timeout keepalive limit_request_line
		limit_request_fields limit_request_field_size reload reload_engine reload_extra_files spew
		check_config print_config preload_app sendfile reuse_port chdir daemon raw_env pidfile
		worker_tmp_dir user group umask initgroups tmp_upload_dir secure_scheme_headers
		forwarded_allow_ips accesslog disable_redirect_access_to_syslog access_log_format errorlog
		loglevel capture_output logger_class logconfig logconfig_dict logconfig_json syslog_addr
		syslog syslog_prefix syslog_facility enable_stdio_inheritance statsd_host dogstatsd_tags
		statsd_prefix proc_name default_proc_name pythonpath paste on_starting on_reload when_ready
		pre_fork post_fork post_worker_init worker_int worker_abort pre_exec pre_request
		post_request child_exit worker_exit nworkers_changed on_exit ssl_version certfile keyfile
		cert_reqs ca_certs suppress_ragged_eof do_handshake_on_connect ciphers
		raw_paste_global_conf strip_header_spaces permit_unconventional_http_method
		permit_unconventional_http_version casefold_http_method header_map wsgi_app proxy_protocol
		proxy_allow_ips forwarder_headers`) {
		gunicornConfSettings[n] = true
	}
}

// gunicornConfCallees are the only functions a value may call: they bind no name.
var gunicornConfCallees = map[string]bool{
	"multiprocessing.cpu_count": true, "os.cpu_count": true, "os.getenv": true,
	"os.environ.get": true, "getenv": true, "environ.get": true, "int": true, "float": true,
	"str": true, "max": true, "min": true, "abs": true, "round": true, "len": true,
}

// gunicornConfStringEnd gives the index after the string literal that starts at s[i] (a quote),
// or -1 when it is not closed.
func gunicornConfStringEnd(s string, i int) int {
	q := string(s[i])
	if strings.HasPrefix(s[i:], strings.Repeat(q, 3)) {
		q = strings.Repeat(q, 3)
	}
	for j := i + len(q); j < len(s); {
		switch {
		case s[j] == '\\' && j+1 < len(s):
			j += 2
		case strings.HasPrefix(s[j:], q):
			return j + len(q)
		default:
			j++
		}
	}
	return -1
}

func gunicornConfIdent(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// gunicornConfSafeValue tells whether the text of a value is an expression that binds no name:
// literals, names, arithmetic and comparisons, subscripts, and calls of gunicornConfCallees only.
// An = that is not part of ==, <=, >= or !=, a :, a lambda, an exec and the like are not. Python
// binds a name inside an expression with := and with a chained assignment, and the value of a
// setting that is not looked at can set certfile.
func gunicornConfSafeValue(v string) bool {
	v = strings.TrimSpace(v)
	if v == "" {
		return false
	}
	chain, prev := "", byte(0) // prev: the last token: 'i' a name, '.', ')' (also ]), 'o' other
	for i := 0; i < len(v); {
		c := v[i]
		switch {
		case c == ' ' || c == '\t':
			i++
		case c == '"' || c == '\'':
			e := gunicornConfStringEnd(v, i)
			if e < 0 {
				return false
			}
			i, prev = e, 'o'
		case c >= '0' && c <= '9':
			for i < len(v) && (gunicornConfIdent(v[i]) || v[i] == '.') {
				i++
			}
			prev = 'o'
		case gunicornConfIdent(c):
			j := i
			for j < len(v) && gunicornConfIdent(v[j]) {
				j++
			}
			word := v[i:j]
			if j < len(v) && (v[j] == '"' || v[j] == '\'') {
				return false // a prefixed string (an f-string can bind a name)
			}
			switch word {
			case "lambda", "exec", "eval", "yield", "await", "import", "global", "nonlocal":
				return false
			}
			if prev == '.' {
				chain += "." + word
			} else {
				chain = word
			}
			i, prev = j, 'i'
		case c == '(':
			if prev == 'i' && !gunicornConfCallees[chain] || prev == ')' {
				return false
			}
			i, prev = i+1, 'o'
		case c == '=' || c == '<' || c == '>' || c == '!':
			if i+1 < len(v) && v[i+1] == '=' {
				i += 2
			} else if c == '=' || c == '!' {
				return false
			} else {
				i++
			}
			prev = 'o'
		case c == '.':
			i, prev = i+1, '.'
		case c == ')' || c == ']':
			i, prev = i+1, ')'
		case strings.IndexByte("[,+-*/%&|^~", c) >= 0:
			i, prev = i+1, 'o'
		default:
			return false
		}
	}
	return true
}

// gunicornConfLiteralString says whether the logical line is one string literal and nothing else.
func gunicornConfLiteralString(line string) bool {
	line = strings.TrimSpace(line)
	if line != "" && strings.IndexByte("rRuU", line[0]) >= 0 {
		line = line[1:]
	}
	if line == "" || line[0] != '"' && line[0] != '\'' {
		return false
	}
	return gunicornConfStringEnd(line, 0) == len(line)
}

// gunicornConfHarmless are the settings of a gunicorn configuration file that are known and not
// carried because they do not change what the server is (how many workers, timeouts, logs): the
// command that is built says that only the bind, the application, the worker class and chdir are
// carried. Every other setting withholds the command.
var gunicornConfHarmless = map[string]bool{
	"workers": true, "threads": true, "timeout": true, "graceful_timeout": true, "keepalive": true,
	"loglevel": true, "accesslog": true, "errorlog": true, "access_log_format": true,
	"capture_output": true, "worker_connections": true, "max_requests": true,
	"max_requests_jitter": true, "backlog": true, "proc_name": true, "preload_app": true,
	"worker_tmp_dir": true, "pidfile": true,
}

// ParseGunicornConf reads the settings bind, worker_class, wsgi_app and chdir of a gunicorn
// configuration file (Python) when they are written at the top level as a text, and for bind also
// as a list of texts (the first is taken). Any other form (a variable, a call, an environment
// lookup) is not read, and the setting is absent from the result. The last assignment counts.
func ParseGunicornConf(src string) map[string]string {
	out, _ := ReadGunicornConf(src)
	return out
}

// ReadGunicornConf is ParseGunicornConf that also names the top-level statements it does not know:
// an assignment of a setting that is not one of the read ones or of gunicornConfHarmless
// (certfile, raw_env, pythonpath, forwarded_allow_ips, ...; given as "the setting NAME"), and any
// statement that is not an import, a comment or an assignment (a def, an if, a call). The file is
// read as Python reads it as far as the forms that matter go: a string (with its quotes, also
// triple-quoted) and a bracket keep a statement going over lines, a comment ends at the end of the
// line, a backslash at the end of a line joins it with the next, and a ; outside a string anywhere
// in the file is reported (a second statement could set anything), import lines included.
// Indented lines belong to the statement before them. The names are given once, in the order of the
// file.
func ReadGunicornConf(src string) (settings map[string]string, unknown []string) {
	out := map[string]string{}
	marks := 0
	mark := func(name string) {
		marks++
		if !slices.Contains(unknown, name) {
			unknown = append(unknown, name)
		}
	}
	// bindName is a name that an import binds at the top level: a setting that is not read and
	// not harmless changes what the server is, a read one is no longer the text that was seen, and
	// a name that a value calls (int, os, getenv, ...) is trusted by its name, so binding it to
	// anything else (from builtins import exec as int) lets a value run any statement. genuine is
	// set when the name is bound to what it names (import os, from os import environ).
	bindName := func(n string, genuine bool) {
		switch {
		case gunicornConfRead[n]:
			delete(out, n)
			mark("the setting " + n + " bound by an import")
		case gunicornConfSettings[n] && !gunicornConfHarmless[n]:
			mark("the setting " + n)
		case gunicornConfCalled[n] && !genuine:
			mark("the name " + n + " (a function the file calls) bound by an import")
		}
	}
	// the text is read as Python reads it: a carriage return alone ends a line as \n does, and
	// a NUL byte or an encoding other than utf-8 (PEP 263: utf-7 can spell a newline in ASCII) is
	// a file that is not read here
	src = strings.ReplaceAll(strings.ReplaceAll(src, "\r\n", "\n"), "\r", "\n")
	if strings.IndexByte(src, 0) >= 0 {
		mark("a NUL byte in the file")
	}
	head := strings.SplitN(src, "\n", 3)
	for _, l := range head[:min(2, len(head))] {
		if m := gunicornConfCoding.FindStringSubmatch(l); m != nil {
			switch strings.ToLower(m[1]) {
			case "utf-8", "utf8", "ascii":
			default:
				mark("a coding declaration (" + m[1] + ") that is not utf-8")
			}
		}
	}
	var logical []string
	var cur strings.Builder
	depth, quote := 0, ""
	for i := 0; i < len(src); {
		c := src[i]
		if quote != "" {
			cur.WriteByte(c)
			switch {
			case c == '\\' && i+1 < len(src):
				cur.WriteByte(src[i+1])
				i += 2
			case strings.HasPrefix(src[i:], quote):
				cur.WriteString(quote[1:])
				i += len(quote)
				quote = ""
			case c == '\n' && len(quote) == 1:
				// a string that is not closed on its line: Python stops reading there
				quote = ""
				i++
			default:
				i++
			}
			continue
		}
		switch {
		case c == '#':
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case c == '"' || c == '\'':
			quote = string(c)
			if strings.HasPrefix(src[i:], strings.Repeat(string(c), 3)) {
				quote = strings.Repeat(string(c), 3)
			}
			cur.WriteString(quote)
			i += len(quote)
		case c == '\\' && strings.HasPrefix(src[i+1:], "\n"):
			cur.WriteByte(' ')
			i += 2
		case c == '\\' && strings.HasPrefix(src[i+1:], "\r\n"):
			cur.WriteByte(' ')
			i += 3
		case c == '\n':
			if depth == 0 {
				logical = append(logical, cur.String())
				cur.Reset()
			} else {
				cur.WriteByte(' ')
			}
			i++
		default:
			switch c {
			case ';':
				mark("a statement with ; (a second statement on a line)")
			case '(', '[', '{':
				depth++
			case ')', ']', '}':
				if depth > 0 {
					depth--
				}
			}
			cur.WriteByte(c)
			i++
		}
	}
	logical = append(logical, cur.String())
	// a ; outside a string is already named, and the command is withheld for it: the value of a
	// line that has one is not named a second time
	semicolon := len(unknown) > 0
	// an indented line is the body of the statement before it only when that one was named (an if,
	// a def, ...): Python rejects an indented line after any other statement, so naming it costs
	// nothing. The indentation is what follows the last form feed of the white space at the start
	// of the line, as the tokenizer of Python counts it.
	startMarks := marks
	for _, line := range logical {
		line = strings.TrimRight(line, " \t\r\f")
		white := line[:len(line)-len(strings.TrimLeft(line, " \t\f"))]
		if len(white) == len(line) {
			continue
		}
		if strings.ContainsAny(white[strings.LastIndexByte(white, '\f')+1:], " \t") {
			if marks == startMarks {
				mark("an indented line that follows no statement that was named")
			}
			continue
		}
		line = line[len(white):]
		startMarks = marks
		switch {
		case gunicornConfLiteralString(line):
			// a docstring: one string that is the whole statement sets nothing
			continue
		}
		if m := gunicornConfImport.FindStringSubmatch(line); m != nil {
			for _, part := range strings.Split(m[1], ",") {
				part = strings.TrimSpace(part)
				mm := gunicornConfModule.FindStringSubmatch(part)
				if mm == nil {
					mark("the statement import")
					continue
				}
				module, _, _ := strings.Cut(part, " ")
				module = strings.TrimSpace(module)
				if !gunicornConfStdlib[strings.SplitN(module, ".", 2)[0]] {
					mark("the import of the module " + module)
					continue
				}
				root := strings.SplitN(module, ".", 2)[0]
				if mm[1] != "" {
					bindName(mm[1], false)
				} else {
					bindName(root, true)
				}
			}
			continue
		}
		if m := gunicornConfFrom.FindStringSubmatch(line); m != nil {
			module := m[1]
			if !gunicornConfStdlib[strings.SplitN(module, ".", 2)[0]] {
				mark("the import of the module " + module)
				continue
			}
			names := strings.TrimSpace(m[2])
			if names == "*" {
				mark("the statement from " + module + " import *")
				continue
			}
			if strings.HasPrefix(names, "(") && strings.HasSuffix(names, ")") {
				names = strings.TrimSpace(names[1 : len(names)-1])
			}
			names = strings.TrimSuffix(strings.TrimSpace(names), ",")
			for _, part := range strings.Split(names, ",") {
				nm := gunicornConfName.FindStringSubmatch(strings.TrimSpace(part))
				if nm == nil {
					mark("the statement from " + module + " import")
					continue
				}
				if nm[2] != "" {
					bindName(nm[2], false)
				} else {
					bindName(nm[1], module == "os" && (nm[1] == "environ" || nm[1] == "getenv"))
				}
			}
			continue
		}
		a := gunicornConfAssign.FindStringSubmatch(line)
		if a == nil {
			if w := gunicornConfWord.FindString(line); w != "" {
				mark("the statement " + w)
			} else {
				mark("a statement that is not an assignment")
			}
			continue
		}
		name, value := a[1], strings.TrimSpace(a[2])
		switch {
		case gunicornConfRead[name]:
			if !gunicornConfSafeValue(value) {
				if !semicolon {
					mark("the value of the setting " + name)
				}
				delete(out, name)
			} else if v := gunicornConfString.FindStringSubmatch(value); v != nil {
				out[name] = v[1] + v[2]
			} else if l := gunicornConfList.FindStringSubmatch(value); l != nil && name == "bind" {
				out[name] = l[1] + l[2]
				if !gunicornConfListOne.MatchString(value) {
					mark("the value of the setting bind (several addresses: only the first is carried)")
				}
			} else {
				// a value that binds nothing and is not a text (a sum of texts, an environment lookup,
				// a tuple): gunicorn reads it, and the code does not
				delete(out, name)
				if !semicolon {
					mark("the value of the setting " + name + " is not a text")
				}
			}
		case gunicornConfHarmless[name]:
			if !gunicornConfSafeValue(value) && !semicolon {
				mark("the value of the setting " + name)
			}
		default:
			mark("the setting " + name)
		}
	}
	return out, unknown
}
