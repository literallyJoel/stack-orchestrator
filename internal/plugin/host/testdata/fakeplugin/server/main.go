// Command fakeplugin is a plugin server part for the host package's tests. Its
// argument picks how it behaves: ok, crash, wrong-token, old-protocol, wait-handshake, or
// call-core, which calls the core's test.call before it is ready, or
// ask-approval, which asks the core's approvals.request once it is ready and
// logs the answer as "approval answer", or events,
// which sends the events fake.tick and other.tick before each reply. Any mode
// answers fake.echo_tool and any method ending in .Echo, such as fake.Echo or
// an extension point's owner.point.Echo, with its first argument, its gates
// (see gate below), core.swapStrategy.Swap, for which it reports swap.started
// and then swap.beforeSwitch, and stops with the core's error if a report fails,
// and deploy.step.Run, which fails with "not today". fake.Relay(method, args)
// calls the core's method with args and answers with its result, or its error
// with code 1. A second argument is the version it reports, 1.0.0 by default.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"strings"
)

func main() {
	mode := os.Args[1]
	version := "1.0.0"
	if len(os.Args) > 2 {
		version = os.Args[2]
	}
	token, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	sock := os.Getenv("STACK_ORCHESTRATOR_PLUGIN_SOCKET")
	if info, err := os.Stat(sock); err == nil { // #nosec G703 -- The test supervisor names the socket.
		fmt.Printf("socket mode %o\n", info.Mode().Perm())
	}
	if info, err := os.Stat(os.Getenv("STACK_ORCHESTRATOR_PLUGIN_DATA")); err == nil { // #nosec G703 -- The test supervisor names the folder.
		fmt.Printf("data mode %o\n", info.Mode().Perm())
	}
	conn, err := net.Dial("unix", sock) // #nosec G704 -- The test supervisor names the socket.
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	params := map[string]string{"token": strings.TrimSpace(token), "id": "fake", "version": version, "protocol": "0.1.0"}
	if len(os.Args) > 3 {
		params["id"] = os.Args[3]
	}
	switch mode {
	case "wait-handshake":
		gate, err := net.Dial("unix", os.Getenv("FAKE_HANDSHAKE_GATE")) // #nosec G704 -- Local socket created by the test.
		if err != nil {
			panic(err)
		}
		var ready [1]byte
		if _, err := gate.Read(ready[:]); err != nil {
			panic(err)
		}
		_ = gate.Close()
	case "wrong-token":
		params["token"] = strings.Repeat("0", 64)
	case "old-protocol":
		params["protocol"] = "0.0.1"
	}
	enc, dec := json.NewEncoder(conn), json.NewDecoder(conn)
	send := func(msg map[string]any) { _ = enc.Encode(msg) }
	send(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "$/handshake", "params": params})
	var reply struct {
		Error  any
		Result json.RawMessage
	}
	if err := dec.Decode(&reply); err != nil || reply.Error != nil {
		os.Exit(1)
	}
	logRecord("handshake result", reply.Result)
	if mode == "call-core" {
		send(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "test.call"})
		if err := dec.Decode(&reply); err != nil || reply.Error != nil {
			os.Exit(1)
		}
	}
	warn := func(message string) {
		send(map[string]any{"jsonrpc": "2.0", "method": "event", "params": map[string]any{"name": "$/warning", "data": message}})
	}
	if mode == "limited" {
		warn("Waiting for the network")
	}
	send(map[string]any{"jsonrpc": "2.0", "method": "$/ready"})
	if mode == "ask-approval" {
		send(map[string]any{"jsonrpc": "2.0", "id": 3, "method": "approvals.request", "params": []string{"fake.restart", "interrupting", "Restart the stack"}})
	}
	// waiting are what to do when the core answers one of the plugin's own
	// requests, by that request's ID, given its result and its error message
	// or "".
	waiting := map[string]func(result json.RawMessage, errMsg string){}
	nextID := 100
	ask := func(method string, params any, then func(result json.RawMessage, errMsg string)) {
		nextID++
		send(map[string]any{"jsonrpc": "2.0", "id": nextID, "method": method, "params": params})
		waiting[fmt.Sprint(nextID)] = then
	}
	for {
		var req struct {
			ID     json.RawMessage
			Method string
			Params json.RawMessage
			Result json.RawMessage
			Error  *struct{ Message string }
		}
		if dec.Decode(&req) != nil {
			os.Exit(0) // the stream closed
		}
		if req.Method == "" && string(req.ID) == "3" { // the answer to approvals.request
			logRecord("approval answer", req.Result)
			continue
		}
		if req.Method == "event" {
			var event struct {
				Name string
				Data json.RawMessage
			}
			_ = json.Unmarshal(req.Params, &event)
			logRecord(event.Name, event.Data)
			continue
		}
		if req.Method == "" { // the core's reply to the plugin's own request
			if then, ok := waiting[string(req.ID)]; ok {
				delete(waiting, string(req.ID))
				errMsg := ""
				if req.Error != nil {
					errMsg = req.Error.Message
				}
				then(req.Result, errMsg)
			}
			continue
		}
		if req.ID == nil {
			continue // other notifications, such as $/cancelRequest
		}
		if mode == "crash" {
			os.Exit(3) // at the first health check
		}
		if req.Method == "$/stop" {
			fmt.Println(`{"level":"INFO","msg":"stopping","asked":true}`)
		}
		if mode == "limited" && req.Method == "fake.Echo" {
			warn("")
		}
		if mode == "events" {
			send(map[string]any{"jsonrpc": "2.0", "method": "event", "params": map[string]any{"name": "other.tick", "data": 1}})
			send(map[string]any{"jsonrpc": "2.0", "method": "event", "params": map[string]any{"name": "fake.tick", "data": 2}})
		}
		var result any
		var args []json.RawMessage
		_ = json.Unmarshal(req.Params, &args)
		if strings.HasSuffix(req.Method, ".Echo") || req.Method == "fake.echo_tool" {
			result = args[0]
		} else if req.Method == "core.gate.Run" {
			var gr gateRequest
			_ = json.Unmarshal(args[0], &gr)
			if gr.Point == "swap.healthy" {
				continue // never answers, so it times out
			}
			result = gate(gr.Point)
			if gr.Point == "stack.beforeUp" {
				// Its output goes into the job before it answers.
				reply := map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result}
				ask("jobs.log", []string{gr.Job, "checked " + strings.Join(gr.Services, ", ")}, func(json.RawMessage, string) { send(reply) })
				continue
			}
		} else if req.Method == "fake.Relay" {
			id := req.ID
			ask(strings.Trim(string(args[0]), `"`), args[1], func(result json.RawMessage, errMsg string) {
				if errMsg != "" {
					send(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": 1, "message": errMsg}})
					return
				}
				send(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
			})
			continue
		} else if req.Method == "deploy.step.Run" {
			send(map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": map[string]any{"code": 1, "message": "not today"}})
			continue
		} else if req.Method == "core.swapStrategy.Swap" {
			var sr struct{ Job string }
			_ = json.Unmarshal(args[0], &sr)
			id := req.ID
			ask("swap.report", []string{sr.Job, "swap.started"}, func(json.RawMessage, string) {
				ask("swap.report", []string{sr.Job, "swap.beforeSwitch"}, func(_ json.RawMessage, errMsg string) {
					if errMsg != "" {
						send(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": 1, "message": "stopped: " + errMsg}})
						return
					}
					send(map[string]any{"jsonrpc": "2.0", "id": id, "result": nil})
				})
			})
			continue
		}
		send(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
		if req.Method == "$/stop" {
			os.Exit(0)
		}
	}
}

type gateRequest struct {
	Point    string
	Services []string
	Job      string
}

// gate answers a core.gate.Run call: at stack.beforeUp it writes a line into
// the job and ran its steps, at swap.beforeSwitch it refuses, and it allows
// the rest.
func gate(point string) any {
	switch point {
	case "stack.beforeUp":
		return map[string]any{"outcome": "ran"}
	case "swap.beforeSwitch":
		return map[string]any{"outcome": "refused", "reason": "not ready"}
	}
	return map[string]any{"outcome": "allowed"}
}

// logRecord logs a slog JSON record, which the supervisor logs as its own.
func logRecord(msg string, data json.RawMessage) {
	_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"level": "INFO", "msg": msg, "data": string(data)})
}
