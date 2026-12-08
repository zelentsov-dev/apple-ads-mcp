package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"reflect"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func structuredContentTextMiddleware() mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			res, err := next(ctx, method, req)
			if err != nil || method != "tools/call" {
				return res, err
			}
			toolResult, ok := res.(*mcp.CallToolResult)
			if !ok || toolResult == nil || toolResult.StructuredContent == nil || toolResult.NeedsInput() {
				return res, nil
			}
			return appendStructuredContentText(toolResult), nil
		}
	}
}

func appendStructuredContentText(toolResult *mcp.CallToolResult) *mcp.CallToolResult {
	compact, ok := marshalStructuredContentCompact(toolResult.StructuredContent)
	if !ok {
		return toolResult
	}
	structuredVal, ok := decodeSingleJSONValue([]byte(compact))
	if !ok {
		return toolResult
	}
	for _, item := range toolResult.Content {
		tc, ok := item.(*mcp.TextContent)
		if !ok || tc == nil {
			continue
		}
		if strings.TrimSpace(tc.Text) == compact {
			return toolResult
		}
		if textVal, ok := decodeSingleJSONValue([]byte(tc.Text)); ok && reflect.DeepEqual(textVal, structuredVal) {
			return toolResult
		}
	}
	updated := *toolResult
	updated.Content = append(slices.Clone(toolResult.Content), &mcp.TextContent{Text: compact})
	return &updated
}

func marshalStructuredContentCompact(v any) (string, bool) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "", false
	}
	compact := strings.TrimSpace(buf.String())
	if compact == "" || compact == "null" {
		return "", false
	}
	return compact, true
}

func decodeSingleJSONValue(b []byte) (any, bool) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, false
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, false
	}
	return v, true
}
