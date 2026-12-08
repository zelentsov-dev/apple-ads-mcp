package mcpserver

import (
	"context"
	"encoding/json"
	"io"
	"reflect"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/zelentsov-dev/apple-ads-mcp/internal/appleads"
	"github.com/zelentsov-dev/apple-ads-mcp/internal/config"
)

func TestStructuredContentTextMiddlewareAppendsFallbackJSON(t *testing.T) {
	ctx := context.Background()
	server := New(appleads.NewManager(config.Config{}, "none"), false, io.Discard)
	session := connectTestServer(t, server)

	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "server_info", Arguments: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError || result.StructuredContent == nil {
		t.Fatalf("unexpected server_info result: %+v", result)
	}
	if len(result.Content) != 2 {
		t.Fatalf("expected 2 content blocks (summary + JSON fallback), got %d", len(result.Content))
	}
	summary, ok := result.Content[0].(*mcp.TextContent)
	if !ok || summary.Text != "Apple Ads MCP is ready" {
		t.Fatalf("unexpected summary content[0]: %+v", result.Content[0])
	}
	fallback, ok := result.Content[1].(*mcp.TextContent)
	if !ok {
		t.Fatalf("expected *mcp.TextContent in content[1], got %T", result.Content[1])
	}
	if strings.Contains(fallback.Text, "\n") {
		t.Fatalf("fallback JSON must be compact single-line: %q", fallback.Text)
	}

	var decodedText any
	if err := json.Unmarshal([]byte(fallback.Text), &decodedText); err != nil {
		t.Fatalf("fallback text is not valid JSON: %v", err)
	}
	if !reflect.DeepEqual(decodedText, result.StructuredContent) {
		t.Fatalf("fallback JSON %+v != structuredContent %+v", decodedText, result.StructuredContent)
	}
}

func TestStructuredContentTextMiddlewareSkipsDuplicateJSON(t *testing.T) {
	ctx := context.Background()
	server := mcp.NewServer(&mcp.Implementation{Name: "dedup-test", Version: "1.0.0"}, nil)
	server.AddReceivingMiddleware(structuredContentTextMiddleware())

	server.AddTool(&mcp.Tool{
		Name:        "pre_mirrored",
		Description: "Returns matching JSON in content with different key order and whitespace",
		InputSchema: map[string]any{"type": "object"},
	}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{
			Content: []mcp.Content{
				&mcp.TextContent{Text: "Human summary"},
				&mcp.TextContent{Text: "{\n  \"b\": \"a < b & c\",\n  \"a\": 1\n}"},
			},
			StructuredContent: map[string]any{"a": 1, "b": "a < b & c"},
		}, nil
	})

	server.AddTool(&mcp.Tool{
		Name:        "no_escape_html",
		Description: "Returns structuredContent with HTML characters",
		InputSchema: map[string]any{"type": "object"},
	}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{
			Content:           []mcp.Content{&mcp.TextContent{Text: "ok"}},
			StructuredContent: map[string]any{"expr": "x < y & z > 0"},
		}, nil
	})

	server.AddTool(&mcp.Tool{
		Name:        "null_structured",
		Description: "Returns nil structuredContent",
		InputSchema: map[string]any{"type": "object"},
	}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{
			Content:           []mcp.Content{&mcp.TextContent{Text: "only summary"}},
			StructuredContent: nil,
		}, nil
	})

	session := connectTestServer(t, server)

	mirrored, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "pre_mirrored", Arguments: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	if len(mirrored.Content) != 2 {
		t.Fatalf("expected no duplicate content block, got %d", len(mirrored.Content))
	}

	unescaped, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "no_escape_html", Arguments: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	if len(unescaped.Content) != 2 {
		t.Fatalf("expected 2 content blocks, got %d", len(unescaped.Content))
	}
	fallback := unescaped.Content[1].(*mcp.TextContent)
	if fallback.Text != `{"expr":"x < y & z > 0"}` {
		t.Fatalf("unexpected HTML-escaped or non-compact fallback: %q", fallback.Text)
	}

	plain, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "null_structured", Arguments: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	if len(plain.Content) != 1 {
		t.Fatalf("expected 1 content block when structuredContent is nil, got %d", len(plain.Content))
	}
}

func TestStructuredContentTextMiddlewareIgnoresNonToolCallsAndErrors(t *testing.T) {
	mw := structuredContentTextMiddleware()

	// Non-tools/call result passes through untouched.
	nonToolResult := &mcp.CallToolResult{
		Content:           []mcp.Content{&mcp.TextContent{Text: "ok"}},
		StructuredContent: map[string]any{"k": "v"},
	}
	got, err := mw(func(context.Context, string, mcp.Request) (mcp.Result, error) {
		return nonToolResult, nil
	})(context.Background(), "resources/read", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.(*mcp.CallToolResult).Content) != 1 {
		t.Fatalf("expected non-tools/call result untouched")
	}

	// Empty / null json.RawMessage structuredContent passes through untouched.
	for _, raw := range []json.RawMessage{json.RawMessage("null"), json.RawMessage("   ")} {
		res := &mcp.CallToolResult{
			Content:           []mcp.Content{&mcp.TextContent{Text: "ok"}},
			StructuredContent: raw,
		}
		got, err := mw(func(context.Context, string, mcp.Request) (mcp.Result, error) {
			return res, nil
		})(context.Background(), "tools/call", nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.(*mcp.CallToolResult).Content) != 1 {
			t.Fatalf("expected %q structuredContent untouched", string(raw))
		}
	}

	// Partial failure text (summary + error) gets full structuredContent fallback when structuredContent carries extra fields (e.g. receipt).
	partialRes := &mcp.CallToolResult{
		IsError: true,
		Content: []mcp.Content{
			&mcp.TextContent{Text: `{"summary":"Write outcome is unknown","error":{"type":"ambiguous_write","code":"AMBIGUOUS"}}`},
		},
		StructuredContent: map[string]any{
			"summary": "Write outcome is unknown",
			"receipt": map[string]any{"status": "unknown"},
			"error":   map[string]any{"type": "ambiguous_write", "code": "AMBIGUOUS"},
		},
	}
	gotPartial, err := mw(func(context.Context, string, mcp.Request) (mcp.Result, error) {
		return partialRes, nil
	})(context.Background(), "tools/call", nil)
	if err != nil {
		t.Fatal(err)
	}
	partialToolRes := gotPartial.(*mcp.CallToolResult)
	if len(partialToolRes.Content) != 2 {
		t.Fatalf("expected 2 content items when structuredContent carries extra receipt field, got %d", len(partialToolRes.Content))
	}
}
