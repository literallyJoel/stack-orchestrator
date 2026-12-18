package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/identity"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/host"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/settings"
	pluginstore "github.com/literallyJoel/stack-orchestrator/internal/plugin/store"
	"github.com/literallyJoel/stack-orchestrator/internal/plural"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
)

// The command line exposes the server's methods as they are, built from the
// same method list and signatures the app uses: `methods` lists them and
// `call` runs one. Nothing here knows about particular methods, so every new
// method is available without changes, and other front ends can be built the
// same way. A plugin's methods are the exception: their arguments are read
// from the plugin's manifest.

// allowList limits which methods a command line may call. A nil list allows
// every method.
type allowList []string

func (a allowList) allows(method string) bool {
	if a == nil {
		return true
	}
	for _, pattern := range a {
		if ok, _ := path.Match(pattern, method); ok {
			return true
		}
	}
	return false
}

type cli struct {
	appDir string
	exe    string
	allow  allowList
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer
	// poll is how often call checks on a job it waits for.
	poll time.Duration
}

func newCLI(appDir, exe string, allow allowList) *cli {
	return &cli{appDir: appDir, exe: exe, allow: allow, stdin: os.Stdin, stdout: os.Stdout, stderr: os.Stderr, poll: 500 * time.Millisecond}
}

// methods lists the methods this command line may call, with their arguments
// and results.
func (c *cli) methods() int {
	srv := New("", nil).RPC
	for _, name := range srv.Methods() {
		sig, _ := srv.Signature(name)
		params := make([]string, len(sig.Params))
		for i, p := range sig.Params {
			params[i] = p.String()
		}
		var result string
		if sig.Result != nil {
			result = sig.Result.String()
		}
		if err := c.printMethod(name, params, result); err != nil {
			return c.fail(err)
		}
	}
	// A plugin's types are its manifest's JSON Schema types.
	for _, m := range c.pluginMethods() {
		params := make([]string, len(m.Params))
		for i, p := range m.Params {
			params[i] = schemaType(p.Schema)
		}
		result := schemaType(m.Result)
		if isJobResult(m.Result) {
			result = reflect.TypeFor[jobs.Info]().String()
		}
		if err := c.printMethod(m.Name, params, result); err != nil {
			return c.fail(err)
		}
	}
	return 0
}

func (c *cli) printMethod(name string, params []string, result string) error {
	if !c.allow.allows(name) {
		return nil
	}
	line := name + "(" + strings.Join(params, ", ") + ")"
	if result != "" {
		line += " " + result
	}
	_, err := fmt.Fprintln(c.stdout, line)
	return err
}

const callUsage = `Usage: call [--no-wait] <Service.Method> [arguments...]

Each argument is a string for a string parameter, and JSON otherwise. An
argument of - reads that argument from standard input, so one call's output
can feed the next. The result prints as JSON. When a method starts a job,
call follows its output and exits with its outcome; --no-wait returns at once.`

// call runs one method and prints its result.
func (c *cli) call(args []string) int {
	wait := true
	for len(args) > 0 && strings.HasPrefix(args[0], "--") {
		switch args[0] {
		case "--no-wait":
			wait = false
		case "--help":
			fmt.Fprintln(c.stdout, callUsage)
			return 0
		default:
			return c.fail(fmt.Errorf("unknown option %s\n\n%s", args[0], callUsage))
		}
		args = args[1:]
	}
	if len(args) == 0 {
		return c.fail(callUsage)
	}
	method, args := args[0], args[1:]
	if !c.allow.allows(method) {
		return c.fail(fmt.Errorf("%s is not allowed here", method))
	}
	local := New("", nil)
	sig, ok := local.RPC.Signature(method)
	if !ok {
		methods := c.pluginMethods()
		if i := slices.IndexFunc(methods, func(m manifest.Method) bool { return m.Name == method }); i >= 0 {
			sig, ok = pluginSignature(methods[i]), true
		}
	}
	if !ok {
		return c.fail(fmt.Errorf("there is no method %s; run methods to list them", method))
	}
	params, err := cliArgs(method, sig, args, c.stdin)
	if err != nil {
		return c.fail(err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	client, err := c.connect(ctx, local.Contract())
	if err != nil {
		return c.fail(err)
	}
	defer client.Close()

	var result json.RawMessage
	if err := client.Call(ctx, method, &result, params...); err != nil {
		return c.fail(err)
	}
	if wait && sig.Result == reflect.TypeFor[jobs.Info]() {
		var job jobs.Info
		if err := json.Unmarshal(result, &job); err != nil {
			return c.fail(err)
		}
		return c.follow(ctx, client, job)
	}
	return c.print(result)
}

const pluginsUsage = `Usage: plugins list | enable <id> | disable <id> | install <file> | logs <id>

list shows the installed plugins and their state, install adds the plugin in a
zip archive without enabling it, and logs prints the plugin's recent log lines.
Each runs the PluginService method of its name through call, so an allow list
applies to them as it does to call.`

// pluginCommands maps each plugins command to its method and argument count.
var pluginCommands = map[string]struct {
	method string
	args   int
}{
	"list":    {"PluginService.List", 0},
	"enable":  {"PluginService.Enable", 1},
	"disable": {"PluginService.Disable", 1},
	"install": {"PluginService.InstallFile", 1},
	"logs":    {"PluginService.Logs", 1},
}

// plugins runs one of the plugin commands as a call.
func (c *cli) plugins(args []string) int {
	if len(args) == 0 {
		return c.fail(pluginsUsage)
	}
	cmd, ok := pluginCommands[args[0]]
	if !ok || len(args)-1 != cmd.args {
		return c.fail(pluginsUsage)
	}
	callArgs := append([]string{cmd.method}, args[1:]...)
	switch args[0] {
	case "install":
		// The server reads the file from its own folder, not this command's.
		abs, err := filepath.Abs(args[1])
		if err != nil {
			return c.fail(err)
		}
		callArgs[1] = abs
	case "logs":
		callArgs = append(callArgs, strconv.Itoa(host.LogLimit))
	}
	return c.call(callArgs)
}

// pluginMethods returns the installed plugins' server methods from their
// manifests, which works while a plugin is stopped.
func (c *cli) pluginMethods() []manifest.Method {
	plugins := pluginstore.Open(c.appDir)
	installed, err := plugins.State()
	if err != nil {
		return nil
	}
	manifests := settings.Open(c.appDir, plugins, settings.Server)
	var methods []manifest.Method
	for _, id := range slices.Sorted(maps.Keys(installed)) {
		if m, err := manifests.Manifest(id); err == nil {
			methods = append(methods, m.Methods...)
		}
	}
	return methods
}

// pluginSignature describes a method of an installed plugin: a parameter
// whose schema is a string takes text, any other JSON
// (docs/plugins/manifest.md, "Methods").
func pluginSignature(m manifest.Method) rpc.Signature {
	var sig rpc.Signature
	if isJobResult(m.Result) {
		sig.Result = reflect.TypeFor[jobs.Info]()
	}
	for _, p := range m.Params {
		if schemaType(p.Schema) == "string" {
			sig.Params = append(sig.Params, reflect.TypeFor[string]())
		} else {
			sig.Params = append(sig.Params, reflect.TypeFor[json.RawMessage]())
		}
	}
	return sig
}

// Only follow an explicitly declared job. Other plugin results may also
// contain an ID and a status, or embed a job alongside other data.
func isJobResult(schema json.RawMessage) bool {
	var s struct{ Type, Format string }
	return json.Unmarshal(schema, &s) == nil && s.Type == "object" && s.Format == "job"
}

// schemaType returns a JSON Schema's type, if it names one.
func schemaType(schema json.RawMessage) string {
	var s struct{ Type string }
	_ = json.Unmarshal(schema, &s) // the manifest check made it a schema
	return s.Type
}

func (c *cli) connect(ctx context.Context, contract string) (*rpc.Client, error) {
	dialCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	conn, err := EnsureRunning(dialCtx, c.appDir, c.exe, "serve")
	if err != nil {
		return nil, err
	}
	client, err := rpc.NewClient(dialCtx, conn, nil)
	if err != nil {
		return nil, err
	}
	// The arguments were read with this build's signatures, which another
	// build's server may not share.
	if got := client.Hello().Contract; got != contract {
		client.Close()
		return nil, fmt.Errorf("the running server (version %s) is a different build from this command; restart it with `%s stop` and try again",
			client.Hello().Version, filepath.Base(c.exe))
	}
	if err := client.SetCaller(string(identity.CLI)); err != nil {
		client.Close()
		return nil, err
	}
	return client, nil
}

// follow prints a job's output as it runs, then its final state, and returns
// its outcome as an exit code.
func (c *cli) follow(ctx context.Context, client *rpc.Client, job jobs.Info) int {
	stopped := func(err error) int {
		if errors.Is(err, context.Canceled) {
			fmt.Fprintf(c.stderr, "Stopped following job %s, which keeps running on the server.\n", job.ID)
			return 130
		}
		return c.fail(err)
	}
	var printed []string
	for {
		info, err := jobInfo(ctx, client, job.ID)
		if err != nil {
			return stopped(err)
		}
		var lines []string
		if err := client.Call(ctx, "JobService.Output", &lines, job.ID); err != nil {
			return stopped(err)
		}
		for _, line := range newLines(printed, lines) {
			fmt.Fprintln(c.stderr, line)
		}
		printed = lines
		if info.Status != jobs.Running {
			if code := c.print(mustJSON(info)); code != 0 {
				return code
			}
			switch info.Status {
			case jobs.Succeeded:
				return 0
			case jobs.Cancelled:
				return c.fail(fmt.Errorf("%s cancelled", info.Title))
			default:
				return c.fail(fmt.Errorf("%s %s: %s", info.Title, info.Status, info.Error))
			}
		}
		select {
		case <-ctx.Done():
			return stopped(ctx.Err())
		case <-time.After(c.poll):
		}
	}
}

func jobInfo(ctx context.Context, client *rpc.Client, id string) (jobs.Info, error) {
	var list []jobs.Info
	if err := client.Call(ctx, "JobService.List", &list); err != nil {
		return jobs.Info{}, err
	}
	for _, info := range list {
		if info.ID == id {
			return info, nil
		}
	}
	return jobs.Info{}, fmt.Errorf("the server no longer has job %s", id)
}

// newLines returns the lines in now that were not in before. A job keeps only
// its latest lines, so once it has dropped some, before and now overlap
// partway: the new lines follow the longest end of before that starts now.
func newLines(before, now []string) []string {
	for start := 0; start <= len(before); start++ {
		tail := before[start:]
		if len(tail) <= len(now) && slices.Equal(tail, now[:len(tail)]) {
			return now[len(tail):]
		}
	}
	return now
}

func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

func (c *cli) print(result json.RawMessage) int {
	if len(result) == 0 || string(result) == "null" {
		return 0
	}
	var out bytes.Buffer
	if err := json.Indent(&out, result, "", "  "); err != nil {
		return c.fail(err)
	}
	if _, err := fmt.Fprintln(c.stdout, out.String()); err != nil {
		return c.fail(err)
	}
	return 0
}

func (c *cli) fail(problem any) int {
	fmt.Fprintln(c.stderr, problem)
	return 1
}

// cliArgs turns command-line arguments into a method's parameters: as is for
// a string parameter, and decoded from JSON otherwise. "-" reads the argument
// from stdin, once.
func cliArgs(method string, sig rpc.Signature, args []string, stdin io.Reader) ([]any, error) {
	if len(args) != len(sig.Params) {
		if len(sig.Params) == 0 {
			return nil, fmt.Errorf("%s takes no arguments, got %d", method, len(args))
		}
		names := make([]string, len(sig.Params))
		for i, p := range sig.Params {
			names[i] = p.String()
		}
		return nil, fmt.Errorf("%s takes %s (%s), not %d", method, plural.Count(len(sig.Params), "argument", "arguments"), strings.Join(names, ", "), len(args))
	}
	out := make([]any, len(args))
	for i, arg := range args {
		t := sig.Params[i]
		if arg == "-" {
			if slices.Contains(args[i+1:], "-") {
				return nil, errors.New("only one argument can be read from standard input")
			}
			data, err := io.ReadAll(stdin)
			if err != nil {
				return nil, err
			}
			arg = strings.TrimRight(string(data), "\r\n")
		}
		if t.Kind() == reflect.String {
			out[i] = reflect.ValueOf(arg).Convert(t).Interface()
			continue
		}
		// encoding/json silently turns null into the zero value for a scalar
		// or struct. A missing pipeline value must not count as false or 0.
		if strings.TrimSpace(arg) == "null" {
			switch t.Kind() {
			case reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
			default:
				return nil, fmt.Errorf("argument %d of %s requires %s, got null", i+1, method, t)
			}
		}
		v := reflect.New(t)
		if err := json.Unmarshal([]byte(arg), v.Interface()); err != nil {
			return nil, fmt.Errorf("argument %d of %s is a %s, given as JSON: %w", i+1, method, t, err)
		}
		out[i] = v.Elem().Interface()
	}
	return out, nil
}

// restricted runs the command an SSH client asked for, as a key's forced
// command, when the allow list permits it. The client's command is in
// SSH_ORIGINAL_COMMAND.
func (c *cli) restricted(command string) int {
	for _, pattern := range c.allow {
		if _, err := path.Match(pattern, ""); err != nil {
			return c.fail(fmt.Errorf("invalid method pattern %q: %w", pattern, err))
		}
	}
	words, err := splitWords(command)
	if err != nil {
		return c.fail(err)
	}
	if len(words) > 0 && strings.TrimSuffix(filepath.Base(words[0]), ".exe") == filepath.Base(strings.TrimSuffix(c.exe, ".exe")) {
		words = words[1:]
	}
	if len(words) == 0 {
		return c.fail(errors.New("this key runs only `methods`, `call <Service.Method> [arguments...]` and `plugins`"))
	}
	switch words[0] {
	case "methods":
		if len(words) != 1 {
			return c.fail("Usage: methods")
		}
		return c.methods()
	case "call":
		return c.call(words[1:])
	case "plugins":
		return c.plugins(words[1:])
	}
	return c.fail(fmt.Errorf("this key runs only `methods`, `call` and `plugins`, not %q", words[0]))
}

// splitWords splits a command line the way a POSIX shell splits words, with
// single quotes, double quotes and backslashes, but without expanding
// anything.
func splitWords(s string) ([]string, error) {
	var words []string
	var word strings.Builder
	inWord := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch {
		case ch == '\'':
			end := strings.IndexByte(s[i+1:], '\'')
			if end < 0 {
				return nil, errors.New("unterminated single quote")
			}
			word.WriteString(s[i+1 : i+1+end])
			i += end + 1
			inWord = true
		case ch == '"':
			i++
			for ; i < len(s) && s[i] != '"'; i++ {
				if s[i] == '\\' && i+1 < len(s) && strings.IndexByte("\\\"$`\n", s[i+1]) >= 0 {
					i++
					if s[i] == '\n' {
						continue
					}
				}
				word.WriteByte(s[i])
			}
			if i >= len(s) {
				return nil, errors.New("unterminated double quote")
			}
			inWord = true
		case ch == '\\':
			i++
			if i == len(s) {
				return nil, errors.New("trailing backslash")
			}
			if s[i] == '\n' {
				continue
			}
			word.WriteByte(s[i])
			inWord = true
		case ch == ' ' || ch == '\t' || ch == '\n':
			if inWord {
				words = append(words, word.String())
				word.Reset()
				inWord = false
			}
		default:
			word.WriteByte(ch)
			inWord = true
		}
	}
	if inWord {
		words = append(words, word.String())
	}
	return words, nil
}
