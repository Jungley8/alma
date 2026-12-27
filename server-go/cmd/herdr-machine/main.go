// Command herdr-machine manages remote SSH machines, lightweight file access,
// remote terminals, and event streaming directly through herdr-core (hc)
// without starting alma-server.
//
// It uses only the Go standard library and speaks JSON-RPC 2.0 directly over
// hc's Unix socket (following the protocol contract in
// server-go/internal/herdr/coreclient.go and machine_files.go). Remote
// failures are reported explicitly and never fall back to the local host.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

const (
	defaultMaxReadBytes = 8 << 20  // 8 MiB, matching server-go/internal/herdr/machine_files.go
	coreMaxLine         = 64 << 20 // 64 MiB, matching server-go/internal/herdr/coreclient.go
)

type execResult struct {
	Code   int
	Stdout []byte
}

type machineEntry struct {
	Name string `json:"name"`
	Dir  bool   `json:"dir"`
}

type rpcError struct {
	Code    string
	Message string
	Hint    string
}

func (e *rpcError) Error() string {
	if e.Hint != "" {
		return fmt.Sprintf("%s: %s (hint: %s)", e.Code, e.Message, e.Hint)
	}
	if e.Code != "" {
		return fmt.Sprintf("%s: %s", e.Code, e.Message)
	}
	return e.Message
}

type exitCodeError struct {
	code int
	msg  string
}

func (e exitCodeError) Error() string { return e.msg }

type coreClient struct {
	socket string
	dial   func(timeout time.Duration) (net.Conn, error)
	seq    atomic.Int64
}

func (c *coreClient) dialConn(timeout time.Duration) (net.Conn, error) {
	if c.dial != nil {
		return c.dial(timeout)
	}
	if c.socket == "" {
		return nil, &rpcError{Code: "herdr_unavailable", Message: "no herdr-core socket found (set --socket or HC_SOCKET)"}
	}
	return net.DialTimeout("unix", c.socket, timeout)
}

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		var exitErr exitCodeError
		if errors.As(err, &exitErr) {
			if exitErr.msg != "" {
				fmt.Fprintln(os.Stderr, exitErr.msg)
			}
			os.Exit(exitErr.code)
		}
		fmt.Fprintf(os.Stderr, "herdr-machine: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	global := flag.NewFlagSet("herdr-machine", flag.ContinueOnError)
	global.SetOutput(stderr)
	socketFlag := global.String("socket", "", "override herdr-core (hc) socket path (default: auto-discover or HC_SOCKET)")
	if err := global.Parse(args); err != nil {
		return err
	}
	rest := global.Args()
	if len(rest) == 0 {
		printUsage(stderr)
		return errors.New("missing command")
	}

	client := &coreClient{socket: discoverSocket(*socketFlag)}
	return dispatch(client, rest, stdout, stderr)
}

func dispatch(client *coreClient, rest []string, stdout, stderr io.Writer) error {
	cmd, cmdArgs := rest[0], rest[1:]

	switch cmd {
	case "help", "-h", "--help":
		printUsage(stdout)
		return nil
	case "list", "ls":
		return cmdList(client, cmdArgs, stdout, stderr)
	case "add":
		return cmdAdd(client, cmdArgs, stdout, stderr)
	case "rename":
		return cmdRename(client, cmdArgs, stdout, stderr)
	case "remove", "rm":
		return cmdRemove(client, cmdArgs, stdout, stderr)
	case "exec":
		return cmdExec(client, cmdArgs, stdout, stderr)
	case "fs":
		return cmdFS(client, cmdArgs, stdout, stderr)
	case "terminals":
		return cmdTerminals(client, cmdArgs, stdout, stderr)
	case "run":
		return cmdRun(client, cmdArgs, stdout, stderr)
	case "kill":
		return cmdKill(client, cmdArgs, stdout, stderr)
	case "events":
		return cmdEvents(client, cmdArgs, stdout, stderr)
	default:
		printUsage(stderr)
		return fmt.Errorf("unknown command %q", cmd)
	}
}

func printUsage(w io.Writer) {
	fmt.Fprint(w, `Usage: herdr-machine [--socket <path>] <command> [args...]

Manage remote SSH machines and lightweight remote operations directly via
herdr-core (hc), without starting alma-server.

Commands:
  list [--json]                                  List machines registered in hc
  add <target> [--name <name>] [--json]          Add a remote SSH machine
  rename <name> <new-name>                       Rename a machine
  remove <name>                                  Forget a machine (remote terminals keep running)
  exec <machine> [--timeout S] <cmd...>          Run a shell command via machine.exec
  fs ls <machine> <abs-dir> [--json]             List a remote directory (POSIX sh via machine.exec)
  fs read <machine> <abs-path> [--max-bytes N]   Stream a remote file to stdout
  fs get <machine> <abs-remote> <local-path>     Download a remote file to a local path
  terminals [--machine <name>] [--json]          List live terminals (optionally filtered by machine)
  run <machine> [--cwd <dir>] [--json] [--] ...  Start a terminal/agent on a remote machine
  kill <machine/terminal_id>                     Kill and remove a remote terminal
  events [--machine <name>] [--json]             Stream terminal/status events from hc

Note: fs/exec commands assume a POSIX shell on the remote machine (macOS/Linux).
Remote failures are reported explicitly and never fall back to the local host.
`)
}

var (
	sessionNameRe  = regexp.MustCompile(`^[\w.-]+$`)
	configSocketRe = regexp.MustCompile(`(?m)^\s*socket\s*=\s*["']([^"']+)["']`)
)

func discoverSocket(override string) string {
	if override != "" {
		return override
	}
	home, _ := os.UserHomeDir()
	cands := socketCandidates(os.Getenv, home, runtime.GOOS)
	for _, c := range cands {
		if runtime.GOOS == "windows" {
			return c
		}
		conn, err := net.DialTimeout("unix", c, 300*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return c
		}
	}
	if len(cands) > 0 {
		return cands[0]
	}
	return ""
}

func socketCandidates(env func(string) string, home, goos string) []string {
	var out []string
	if s := env("HC_SOCKET"); s != "" {
		out = append(out, s)
	}
	cfgDir := filepath.Join(home, ".config", "herdr-core")
	if x := env("XDG_CONFIG_HOME"); x != "" {
		cfgDir = filepath.Join(x, "herdr-core")
	}
	if b, err := os.ReadFile(filepath.Join(cfgDir, "config.toml")); err == nil {
		if m := configSocketRe.FindSubmatch(b); m != nil {
			s := string(m[1])
			if strings.HasPrefix(s, "~/") {
				s = filepath.Join(home, s[2:])
			}
			out = append(out, s)
		}
	}
	session := "default"
	if s := env("HC_SESSION"); s != "" && sessionNameRe.MatchString(s) {
		session = s
	}
	if goos == "windows" {
		user := env("USERNAME")
		if user != "" {
			var b strings.Builder
			for i := 0; i < len(user); i++ {
				if c := user[i]; c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
					b.WriteByte(c)
				}
			}
			out = append(out, `\\.\pipe\herdr-core-`+b.String()+"-"+session+".sock")
		}
		return dedupe(out)
	}
	for _, base := range []string{env("XDG_RUNTIME_DIR"), env("XDG_STATE_HOME")} {
		if base == "" {
			continue
		}
		out = append(out,
			filepath.Join(base, "herdr-core", session, session+".sock"),
			filepath.Join(base, "herdr-core", session+".sock"),
		)
	}
	out = append(out, filepath.Join(home, ".local", "state", "herdr-core", "default", "default.sock"))
	return dedupe(out)
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func (c *coreClient) call(method string, params any, timeout time.Duration) (json.RawMessage, error) {
	if params == nil {
		params = map[string]any{}
	}
	deadline := time.Now().Add(timeout)
	conn, err := c.dialConn(timeout)
	if err != nil {
		return nil, &rpcError{Code: "herdr_unavailable", Message: err.Error()}
	}
	defer conn.Close()
	_ = conn.SetDeadline(deadline)

	reqBytes, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      c.seq.Add(1),
		"method":  method,
		"params":  params,
	})
	if err != nil {
		return nil, err
	}
	if _, err := conn.Write(append(reqBytes, '\n')); err != nil {
		return nil, &rpcError{Code: "herdr_unavailable", Message: err.Error()}
	}

	line, err := readLineLimit(bufio.NewReaderSize(conn, 64*1024), coreMaxLine)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Code    any    `json:"code"`
			Message string `json:"message"`
			Data    *struct {
				Kind string `json:"kind"`
				Hint string `json:"hint"`
			} `json:"data"`
		} `json:"error"`
	}
	if err := json.Unmarshal(line, &resp); err != nil {
		return nil, fmt.Errorf("invalid herdr-core response: %w", err)
	}
	if resp.Error != nil {
		code := "error"
		hint := ""
		if resp.Error.Data != nil {
			if resp.Error.Data.Kind != "" {
				code = resp.Error.Data.Kind
			}
			hint = resp.Error.Data.Hint
		}
		return nil, &rpcError{Code: code, Message: resp.Error.Message, Hint: hint}
	}
	return resp.Result, nil
}

func readLineLimit(r *bufio.Reader, maxLen int) ([]byte, error) {
	var buf []byte
	for {
		chunk, err := r.ReadSlice('\n')
		buf = append(buf, chunk...)
		if len(buf) > maxLen {
			return nil, &rpcError{Code: "too_large", Message: "herdr-core answer too large"}
		}
		if err == nil {
			return bytes.TrimSuffix(buf, []byte{'\n'}), nil
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if errors.Is(err, io.EOF) {
			return nil, &rpcError{Code: "herdr_unavailable", Message: "herdr-core closed the connection"}
		}
		return nil, err
	}
}

func (c *coreClient) subscribe(ctx context.Context, onEvent func(kind string, params map[string]any)) error {
	conn, err := c.dialConn(5 * time.Second)
	if err != nil {
		return &rpcError{Code: "herdr_unavailable", Message: err.Error()}
	}
	defer conn.Close()

	go func() {
		<-ctx.Done()
		_ = conn.Close()
	}()

	reqBytes, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      c.seq.Add(1),
		"method":  "events.subscribe",
		"params":  map[string]any{},
	})
	if _, err := conn.Write(append(reqBytes, '\n')); err != nil {
		return err
	}

	r := bufio.NewReaderSize(conn, 64*1024)
	first := true
	for {
		line, err := readLineLimit(r, coreMaxLine)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		var msg struct {
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(line, &msg) != nil {
			continue
		}
		if first {
			first = false
			if msg.Error != nil {
				return &rpcError{Code: "error", Message: msg.Error.Message}
			}
			continue
		}
		kind, _ := msg.Params["type"].(string)
		if kind == "" {
			kind = msg.Method
		}
		if kind != "" && kind != "heartbeat" {
			onEvent(kind, msg.Params)
		}
	}
}

func shq(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func machineListScript(dir string) string {
	return "cd -- " + shq(dir) + " 2>/dev/null || exit 3\n" +
		"for f in * .[!.]* ..?*; do\n" +
		"  [ -e \"$f\" ] || [ -L \"$f\" ] || continue\n" +
		"  if [ -d \"$f\" ]; then printf 'd/%s\\0' \"$f\"; else printf 'f/%s\\0' \"$f\"; fi\n" +
		"done | head -c 1048576\n"
}

func machineReadScript(p string, max int) string {
	f := shq(p)
	return "[ -f " + f + " ] || exit 3\n" +
		"n=$(wc -c < " + f + " | tr -d ' ')\n" +
		"[ \"$n\" -le " + strconv.Itoa(max) + " ] || exit 4\n" +
		"cat -- " + f + "\n"
}

func parseMachineList(out []byte) []machineEntry {
	list := []machineEntry{}
	for _, rec := range bytes.Split(out, []byte{0}) {
		if len(rec) < 3 || rec[1] != '/' {
			continue
		}
		list = append(list, machineEntry{Name: string(rec[2:]), Dir: rec[0] == 'd'})
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].Dir != list[j].Dir {
			return list[i].Dir
		}
		return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name)
	})
	return list
}

func machineOf(address string) string {
	if i := strings.IndexByte(address, '/'); i > 0 {
		return address[:i]
	}
	return ""
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func strField(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

func remoteExec(client *coreClient, machine, line string, timeoutS int) (execResult, error) {
	if machine == "" {
		return execResult{}, errors.New("machine name is required")
	}
	if timeoutS <= 0 {
		timeoutS = 20
	}
	raw, err := client.call("machine.exec", map[string]any{
		"on":      machine,
		"line":    line,
		"timeout": timeoutS,
	}, time.Duration(timeoutS+5)*time.Second)
	if err != nil {
		return execResult{}, fmt.Errorf("remote machine %q exec failed: %w", machine, err)
	}
	var resp struct {
		Code   *int   `json:"code"`
		Stdout string `json:"stdout"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return execResult{}, fmt.Errorf("parse machine.exec result from %q: %w", machine, err)
	}
	out := execResult{Code: -1}
	if resp.Code != nil {
		out.Code = *resp.Code
	}
	if resp.Stdout != "" {
		decoded, derr := base64.StdEncoding.DecodeString(resp.Stdout)
		if derr != nil {
			return execResult{}, fmt.Errorf("decode stdout from %q: %w", machine, derr)
		}
		out.Stdout = decoded
	}
	return out, nil
}

func cmdList(client *coreClient, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	raw, err := client.call("machine.list", map[string]any{}, 10*time.Second)
	if err != nil {
		return err
	}
	var resp struct {
		Machines []struct {
			Name    string `json:"name"`
			Target  string `json:"target,omitempty"`
			Host    string `json:"host,omitempty"`
			State   string `json:"state,omitempty"`
			Version string `json:"version,omitempty"`
		} `json:"machines"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(stdout, map[string]any{"machines": resp.Machines})
	}
	if len(resp.Machines) == 0 {
		fmt.Fprintln(stdout, "No machines registered.")
		return nil
	}
	for _, m := range resp.Machines {
		state := m.State
		if state == "" {
			state = "unknown"
		}
		target := m.Target
		if target == "" {
			target = m.Host
		}
		fmt.Fprintf(stdout, "%s\t%s\t%s\t%s\n", m.Name, state, target, m.Version)
	}
	return nil
}

func cmdAdd(client *coreClient, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("add", flag.ContinueOnError)
	fs.SetOutput(stderr)
	name := fs.String("name", "", "optional machine name")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("usage: herdr-machine add <target> [--name <name>] [--json]")
	}
	params := map[string]any{"target": fs.Arg(0)}
	if *name != "" {
		params["name"] = *name
	}
	raw, err := client.call("machine.add", params, 90*time.Second)
	if err != nil {
		return err
	}
	if *asJSON {
		_, err = stdout.Write(append(raw, '\n'))
		return err
	}
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	fmt.Fprintf(stdout, "Added machine %s (%s)\n", strField(m, "name"), strField(m, "target"))
	return nil
}

func cmdRename(client *coreClient, args []string, stdout, _ io.Writer) error {
	if len(args) != 2 {
		return errors.New("usage: herdr-machine rename <name> <new-name>")
	}
	if _, err := client.call("machine.rename", map[string]any{"machine": args[0], "new_name": args[1]}, 15*time.Second); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Renamed machine %s -> %s\n", args[0], args[1])
	return nil
}

func cmdRemove(client *coreClient, args []string, stdout, _ io.Writer) error {
	if len(args) != 1 {
		return errors.New("usage: herdr-machine remove <name>")
	}
	if _, err := client.call("machine.rm", map[string]any{"machine": args[0]}, 15*time.Second); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Removed machine %s\n", args[0])
	return nil
}

func cmdExec(client *coreClient, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: herdr-machine exec <machine> [--timeout S] <command...>")
	}
	machine := args[0]
	fs := flag.NewFlagSet("exec", flag.ContinueOnError)
	fs.SetOutput(stderr)
	timeoutS := fs.Int("timeout", 30, "command timeout in seconds")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return errors.New("usage: herdr-machine exec <machine> [--timeout S] <command...>")
	}
	res, err := remoteExec(client, machine, strings.Join(fs.Args(), " "), *timeoutS)
	if err != nil {
		return err
	}
	if len(res.Stdout) > 0 {
		if _, err := stdout.Write(res.Stdout); err != nil {
			return err
		}
	}
	if res.Code != 0 {
		code := res.Code
		if code < 0 || code > 255 {
			code = 1
		}
		return exitCodeError{code: code}
	}
	return nil
}

func cmdFS(client *coreClient, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: herdr-machine fs <ls|read|get> ...")
	}
	switch args[0] {
	case "ls":
		return cmdFSLs(client, args[1:], stdout, stderr)
	case "read":
		return cmdFSRead(client, args[1:], stdout, stderr)
	case "get":
		return cmdFSGet(client, args[1:], stdout, stderr)
	default:
		return fmt.Errorf("unknown fs subcommand %q (expected ls, read, or get)", args[0])
	}
}

func cmdFSLs(client *coreClient, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("fs ls", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 2 {
		return errors.New("usage: herdr-machine fs ls <machine> <abs-dir> [--json]")
	}
	machine, dir := fs.Arg(0), fs.Arg(1)
	if !path.IsAbs(dir) {
		return fmt.Errorf("absolute remote path required, got %q", dir)
	}
	res, err := remoteExec(client, machine, machineListScript(dir), 20)
	if err != nil {
		return err
	}
	if res.Code == 3 {
		return fmt.Errorf("remote folder not found on %s: %s", machine, dir)
	}
	if res.Code != 0 {
		return fmt.Errorf("failed to list %s on %s (exit %d)", dir, machine, res.Code)
	}
	entries := parseMachineList(res.Stdout)
	if *asJSON {
		return writeJSON(stdout, map[string]any{"machine": machine, "dir": dir, "entries": entries})
	}
	for _, e := range entries {
		kind := "f"
		if e.Dir {
			kind = "d"
		}
		fmt.Fprintf(stdout, "%s\t%s\n", kind, e.Name)
	}
	return nil
}

func readRemoteFile(client *coreClient, machine, remotePath string, maxBytes int) ([]byte, error) {
	if !path.IsAbs(remotePath) {
		return nil, fmt.Errorf("absolute remote path required, got %q", remotePath)
	}
	if maxBytes <= 0 {
		maxBytes = defaultMaxReadBytes
	}
	res, err := remoteExec(client, machine, machineReadScript(remotePath, maxBytes), 60)
	if err != nil {
		return nil, err
	}
	switch res.Code {
	case 0:
		return res.Stdout, nil
	case 3:
		return nil, fmt.Errorf("remote file not found on %s: %s", machine, remotePath)
	case 4:
		return nil, fmt.Errorf("remote file exceeds limit (%d bytes) on %s: %s", maxBytes, machine, remotePath)
	default:
		return nil, fmt.Errorf("failed to read %s on %s (exit %d)", remotePath, machine, res.Code)
	}
}

func cmdFSRead(client *coreClient, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("fs read", flag.ContinueOnError)
	fs.SetOutput(stderr)
	maxBytes := fs.Int("max-bytes", defaultMaxReadBytes, "maximum file size to read in bytes")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 2 {
		return errors.New("usage: herdr-machine fs read <machine> <abs-path> [--max-bytes N]")
	}
	data, err := readRemoteFile(client, fs.Arg(0), fs.Arg(1), *maxBytes)
	if err != nil {
		return err
	}
	_, err = stdout.Write(data)
	return err
}

func cmdFSGet(client *coreClient, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("fs get", flag.ContinueOnError)
	fs.SetOutput(stderr)
	maxBytes := fs.Int("max-bytes", defaultMaxReadBytes, "maximum file size to download in bytes")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 3 {
		return errors.New("usage: herdr-machine fs get <machine> <abs-remote-path> <local-path>")
	}
	machine, remotePath, localPath := fs.Arg(0), fs.Arg(1), fs.Arg(2)
	data, err := readRemoteFile(client, machine, remotePath, *maxBytes)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(localPath), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(localPath, data, 0o644); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Downloaded %s:%s -> %s (%d bytes)\n", machine, remotePath, localPath, len(data))
	return nil
}

func cmdTerminals(client *coreClient, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("terminals", flag.ContinueOnError)
	fs.SetOutput(stderr)
	machine := fs.String("machine", "", "filter to terminals on this machine")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	raw, err := client.call("terminal.list", map[string]any{}, 10*time.Second)
	if err != nil {
		return err
	}
	var resp struct {
		Terminals []struct {
			Address string `json:"address"`
			State   string `json:"state,omitempty"`
			Status  string `json:"status,omitempty"`
			Cwd     string `json:"cwd,omitempty"`
			Title   string `json:"title,omitempty"`
		} `json:"terminals"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return err
	}
	type termItem struct {
		Address string `json:"address"`
		Machine string `json:"machine,omitempty"`
		State   string `json:"state,omitempty"`
		Status  string `json:"status,omitempty"`
		Cwd     string `json:"cwd,omitempty"`
		Title   string `json:"title,omitempty"`
	}
	items := make([]termItem, 0, len(resp.Terminals))
	for _, t := range resp.Terminals {
		m := machineOf(t.Address)
		if *machine != "" && m != *machine {
			continue
		}
		items = append(items, termItem{
			Address: t.Address,
			Machine: m,
			State:   t.State,
			Status:  t.Status,
			Cwd:     t.Cwd,
			Title:   t.Title,
		})
	}
	if *asJSON {
		return writeJSON(stdout, map[string]any{"terminals": items})
	}
	if len(items) == 0 {
		fmt.Fprintln(stdout, "No terminals found.")
		return nil
	}
	for _, t := range items {
		fmt.Fprintf(stdout, "%s\t%s\t%s\t%s\n", t.Address, t.State, t.Status, t.Cwd)
	}
	return nil
}

func cmdRun(client *coreClient, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: herdr-machine run <machine> [--cwd <dir>] [--json] [--] [argv...]")
	}
	machine := args[0]
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cwd := fs.String("cwd", "", "working directory on the remote machine")
	keep := fs.Bool("keep", true, "keep the terminal open after exit")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	argv := fs.Args()
	if argv == nil {
		argv = []string{}
	}
	params := map[string]any{
		"on":   machine,
		"argv": argv,
		"keep": *keep,
	}
	if *cwd != "" {
		params["cwd"] = *cwd
	}
	raw, err := client.call("terminal.run", params, 30*time.Second)
	if err != nil {
		return err
	}
	if *asJSON {
		_, err = stdout.Write(append(raw, '\n'))
		return err
	}
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	fmt.Fprintln(stdout, strField(m, "address"))
	return nil
}

func cmdKill(client *coreClient, args []string, stdout, _ io.Writer) error {
	if len(args) != 1 {
		return errors.New("usage: herdr-machine kill <machine/terminal_id>")
	}
	addr := args[0]
	if _, err := client.call("terminal.kill", map[string]any{"terminal": addr}, 15*time.Second); err != nil {
		return err
	}
	_, _ = client.call("terminal.rm", map[string]any{"terminal": addr}, 5*time.Second)
	fmt.Fprintf(stdout, "Killed %s\n", addr)
	return nil
}

func cmdEvents(client *coreClient, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("events", flag.ContinueOnError)
	fs.SetOutput(stderr)
	machine := fs.String("machine", "", "only print events for terminals on this machine")
	asJSON := fs.Bool("json", false, "output one JSON object per line")
	if err := fs.Parse(args); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	return client.subscribe(ctx, func(kind string, params map[string]any) {
		term := strField(params, "terminal")
		if term == "" {
			term = strField(params, "address")
		}
		if *machine != "" && machineOf(term) != *machine {
			return
		}
		if *asJSON {
			b, _ := json.Marshal(params)
			fmt.Fprintf(stdout, "%s\n", b)
			return
		}
		fmt.Fprintf(stdout, "%s\t%s\t%s\n", kind, term, strField(params, "status"))
	})
}
