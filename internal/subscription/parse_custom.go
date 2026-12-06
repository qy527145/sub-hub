package subscription

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/dop251/goja"
)

const maxAdapterScript = 256 << 10

// ParseCustomScript runs a user-provided JavaScript adapter. Scripts only see
// the response body and a few pure helpers; goja exposes no filesystem or
// network APIs. The contract is:
//
//	function parse(ctx) {
//	  return [{ type: "ss", name: "x", server: "1.2.3.4", port: 443, cipher: "aes-128-gcm", password: "..." }];
//	}
//
// Returning { nodes: [...] } or assigning a global `nodes` also works.
func ParseCustomScript(script string, in ParseInput) ([]Node, error) {
	if len(script) > maxAdapterScript {
		return nil, fmt.Errorf("adapter script too large (max %d KB)", maxAdapterScript>>10)
	}
	vm := goja.New()
	vm.SetFieldNameMapper(goja.UncapFieldNameMapper())

	var logs []string
	console := vm.NewObject()
	console.Set("log", func(call goja.FunctionCall) goja.Value {
		parts := make([]string, 0, len(call.Arguments))
		for _, a := range call.Arguments {
			parts = append(parts, a.String())
		}
		logs = append(logs, strings.Join(parts, " "))
		return goja.Undefined()
	})
	vm.Set("console", console)
	vm.Set("b64decode", func(s string) string {
		b, err := decodeBase64(s)
		if err != nil {
			return ""
		}
		return string(b)
	})
	vm.Set("b64encode", func(s string) string { return encodeBase64([]byte(s)) })
	vm.Set("lines", func(s string) []string {
		return strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	})

	ctx := map[string]any{
		"body":        string(cleanBody(in.Body)),
		"contentType": in.ContentType,
		"url":         in.URL,
		"headers":     in.Headers,
	}
	vm.Set("ctx", ctx)

	timer := time.AfterFunc(4*time.Second, func() {
		vm.Interrupt("adapter execution timed out after 4s")
	})
	defer timer.Stop()

	var result goja.Value
	var runErr error
	func() {
		defer func() {
			if r := recover(); r != nil {
				runErr = fmt.Errorf("adapter panic: %v", r)
			}
		}()
		_, runErr = vm.RunString(script)
		if runErr != nil {
			return
		}
		if fnVal := vm.Get("parse"); fnVal != nil {
			if fn, ok := goja.AssertFunction(fnVal); ok {
				result, runErr = fn(goja.Undefined(), vm.ToValue(ctx))
				return
			}
		}
		result = vm.Get("nodes")
		if result == nil || goja.IsUndefined(result) {
			result = vm.Get("result")
		}
	}()
	vm.ClearInterrupt()
	if runErr != nil {
		if len(logs) > 0 {
			return nil, fmt.Errorf("adapter error: %w (logs: %s)", runErr, strings.Join(logs, " | "))
		}
		return nil, fmt.Errorf("adapter error: %w", runErr)
	}
	if result == nil || goja.IsUndefined(result) || goja.IsNull(result) {
		return nil, fmt.Errorf("adapter returned no nodes (define parse(ctx) or global nodes)")
	}

	exported := result.Export()
	raw, err := json.Marshal(exported)
	if err != nil {
		return nil, fmt.Errorf("adapter result cannot be serialized: %w", err)
	}
	nodes, err := decodeCustomNodes(raw)
	if err != nil {
		return nil, err
	}
	if len(nodes) == 0 {
		return nil, fmt.Errorf("adapter returned zero nodes")
	}
	nodes, err = normalizeNodes(nodes, "custom")
	if err != nil {
		return nil, err
	}
	return nodes, nil
}

func decodeCustomNodes(raw []byte) ([]Node, error) {
	trimmed := strings.TrimSpace(string(raw))
	// A script may return a JSON string instead of an object.
	if strings.HasPrefix(trimmed, `"`) {
		var inner string
		if err := json.Unmarshal(raw, &inner); err != nil {
			return nil, fmt.Errorf("invalid adapter result: %w", err)
		}
		return decodeCustomNodes([]byte(inner))
	}
	if strings.HasPrefix(trimmed, "[") {
		var nodes []Node
		if err := json.Unmarshal(raw, &nodes); err != nil {
			return nil, fmt.Errorf("adapter must return nodes with type/server/port: %w", err)
		}
		return nodes, nil
	}
	var wrapper struct {
		Nodes   []Node `json:"nodes"`
		Proxies []Node `json:"proxies"`
		Error   string `json:"error"`
	}
	if err := json.Unmarshal(raw, &wrapper); err != nil {
		return nil, fmt.Errorf("invalid adapter result: %w", err)
	}
	if wrapper.Error != "" {
		return nil, fmt.Errorf("adapter reported error: %s", wrapper.Error)
	}
	if len(wrapper.Nodes) > 0 {
		return wrapper.Nodes, nil
	}
	return wrapper.Proxies, nil
}
