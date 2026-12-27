package main

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeCore struct {
	client *coreClient
	calls  []map[string]any
}

func newFakeCore(emitEvent bool) *fakeCore {
	fc := &fakeCore{}
	fc.client = &coreClient{
		dial: func(time.Duration) (net.Conn, error) {
			c1, c2 := net.Pipe()
			go fc.handle(c2, emitEvent)
			return c1, nil
		},
	}
	return fc
}

func (fc *fakeCore) handle(conn net.Conn, emitEvent bool) {
	defer conn.Close()
	r := bufio.NewReader(conn)
	line, err := r.ReadBytes('\n')
	if err != nil {
		return
	}
	var req struct {
		ID     any            `json:"id"`
		Method string         `json:"method"`
		Params map[string]any `json:"params"`
	}
	if err := json.Unmarshal(line, &req); err != nil {
		return
	}
	fc.calls = append(fc.calls, map[string]any{"method": req.Method, "params": req.Params})

	reply := func(result any) {
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
		_, _ = conn.Write(append(b, '\n'))
	}

	switch req.Method {
	case "machine.list":
		reply(map[string]any{
			"machines": []map[string]any{
				{"name": "box", "target": "user@box", "state": "connected", "version": "0.9.1"},
			},
		})
	case "machine.add":
		reply(map[string]any{"name": req.Params["name"], "target": req.Params["target"], "state": "connected"})
	case "machine.rename", "machine.rm", "terminal.kill", "terminal.rm":
		reply(map[string]any{"ok": true})
	case "machine.exec":
		script, _ := req.Params["line"].(string)
		out, err := exec.Command("/bin/sh", "-c", script).Output()
		code := 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		}
		reply(map[string]any{
			"code":   code,
			"stdout": base64.StdEncoding.EncodeToString(out),
		})
	case "terminal.list":
		reply(map[string]any{
			"terminals": []map[string]any{
				{"address": "t1", "state": "live", "status": "idle", "cwd": "/local"},
				{"address": "box/t7", "state": "live", "status": "working", "cwd": "/remote/app"},
			},
		})
	case "terminal.run":
		reply(map[string]any{"address": "box/t8"})
	case "events.subscribe":
		reply(map[string]any{"ok": true})
		if emitEvent {
			ev1, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"method":  "event",
				"params":  map[string]any{"type": "terminal.status", "terminal": "t1", "status": "idle"},
			})
			ev2, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"method":  "event",
				"params":  map[string]any{"type": "terminal.status", "terminal": "box/t7", "status": "done"},
			})
			_, _ = conn.Write(append(ev1, '\n'))
			_, _ = conn.Write(append(ev2, '\n'))
		}
	default:
		b, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      req.ID,
			"error":   map[string]any{"code": -32601, "message": "method not found"},
		})
		_, _ = conn.Write(append(b, '\n'))
	}
}

func runCLI(fc *fakeCore, args ...string) (string, string, error) {
	var out, errBuf bytes.Buffer
	err := dispatch(fc.client, args, &out, &errBuf)
	return out.String(), errBuf.String(), err
}

func TestMachineLifecycleAndTerminals(t *testing.T) {
	fc := newFakeCore(false)

	out, _, err := runCLI(fc, "list")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if !strings.Contains(out, "box\tconnected\tuser@box\t0.9.1") {
		t.Fatalf("unexpected list output: %q", out)
	}

	out, _, err = runCLI(fc, "add", "--name", "box2", "dev@box")
	if err != nil || !strings.Contains(out, "Added machine box2") {
		t.Fatalf("add: err=%v out=%q", err, out)
	}

	if _, _, err := runCLI(fc, "rename", "box2", "box3"); err != nil {
		t.Fatalf("rename: %v", err)
	}
	if _, _, err := runCLI(fc, "remove", "box3"); err != nil {
		t.Fatalf("remove: %v", err)
	}

	out, _, err = runCLI(fc, "terminals", "--machine", "box")
	if err != nil {
		t.Fatalf("terminals: %v", err)
	}
	if strings.Contains(out, "t1\t") || !strings.Contains(out, "box/t7\t") {
		t.Fatalf("terminals filter failed: %q", out)
	}

	out, _, err = runCLI(fc, "run", "box", "--cwd", "/remote/app", "--", "claude")
	if err != nil || strings.TrimSpace(out) != "box/t8" {
		t.Fatalf("run: err=%v out=%q", err, out)
	}

	if _, _, err := runCLI(fc, "kill", "box/t8"); err != nil {
		t.Fatalf("kill: %v", err)
	}
}

func TestFSAndExec(t *testing.T) {
	fc := newFakeCore(false)
	remoteDir := t.TempDir()
	localDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(remoteDir, "note.txt"), []byte("hello remote"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(remoteDir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}

	out, _, err := runCLI(fc, "fs", "ls", "box", remoteDir)
	if err != nil {
		t.Fatalf("fs ls: %v", err)
	}
	if !strings.Contains(out, "d\tsub\n") || !strings.Contains(out, "f\tnote.txt\n") {
		t.Fatalf("unexpected fs ls output: %q", out)
	}

	out, _, err = runCLI(fc, "fs", "read", "box", filepath.Join(remoteDir, "note.txt"))
	if err != nil || out != "hello remote" {
		t.Fatalf("fs read: err=%v out=%q", err, out)
	}

	dst := filepath.Join(localDir, "fetched.txt")
	if _, _, err := runCLI(fc, "fs", "get", "box", filepath.Join(remoteDir, "note.txt"), dst); err != nil {
		t.Fatalf("fs get: %v", err)
	}
	got, err := os.ReadFile(dst)
	if err != nil || string(got) != "hello remote" {
		t.Fatalf("downloaded file mismatch: err=%v got=%q", err, got)
	}

	if _, _, err := runCLI(fc, "fs", "read", "box", filepath.Join(remoteDir, "note.txt"), "--max-bytes", "3"); err == nil {
		t.Fatal("expected size limit error")
	}

	if _, _, err := runCLI(fc, "fs", "ls", "box", "relative/path"); err == nil {
		t.Fatal("expected absolute path error")
	}

	out, _, err = runCLI(fc, "exec", "box", "echo", "ok-from-exec")
	if err != nil || strings.TrimSpace(out) != "ok-from-exec" {
		t.Fatalf("exec: err=%v out=%q", err, out)
	}
}

func TestEventsFilterByMachine(t *testing.T) {
	fc := newFakeCore(true)
	out, _, err := runCLI(fc, "events", "--machine", "box")
	if err == nil || !strings.Contains(err.Error(), "herdr-core closed the connection") {
		t.Fatalf("expected stream-close error, got %v", err)
	}
	if strings.Contains(out, "t1") || !strings.Contains(out, "terminal.status\tbox/t7\tdone") {
		t.Fatalf("unexpected events output: %q", out)
	}
}

func TestNoFallbackWhenUnavailable(t *testing.T) {
	var out, errBuf bytes.Buffer
	client := &coreClient{socket: "/nonexistent/hc.sock"}
	err := dispatch(client, []string{"fs", "ls", "box", "/tmp"}, &out, &errBuf)
	if err == nil || !strings.Contains(err.Error(), "herdr_unavailable") {
		t.Fatalf("expected explicit herdr_unavailable error, got %v", err)
	}
}
