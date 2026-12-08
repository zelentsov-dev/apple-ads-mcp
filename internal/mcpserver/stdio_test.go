package mcpserver

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"reflect"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/zelentsov-dev/apple-ads-mcp/internal/appleads"
	"github.com/zelentsov-dev/apple-ads-mcp/internal/config"
)

func TestRealStdioTransport(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, os.Args[0], "-test.run=TestStdioHelperProcess")
	command.Env = append(os.Environ(), "APPLE_ADS_MCP_STDIO_HELPER=1")
	client := mcp.NewClient(&mcp.Implementation{Name: "stdio-test", Version: "1.0.0"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: command}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "server_info", Arguments: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError || result.StructuredContent == nil {
		t.Fatalf("stdio result=%+v", result)
	}
	if len(result.Content) != 2 {
		t.Fatalf("expected 2 content items over stdio, got %d", len(result.Content))
	}
	fallback, ok := result.Content[1].(*mcp.TextContent)
	if !ok {
		t.Fatalf("expected *mcp.TextContent in content[1], got %T", result.Content[1])
	}
	var decoded any
	if err := json.Unmarshal([]byte(fallback.Text), &decoded); err != nil {
		t.Fatalf("decode content[1] JSON: %v", err)
	}
	if !reflect.DeepEqual(decoded, result.StructuredContent) {
		t.Fatalf("stdio fallback JSON %+v != structuredContent %+v", decoded, result.StructuredContent)
	}
}

func TestStdioHelperProcess(t *testing.T) {
	if os.Getenv("APPLE_ADS_MCP_STDIO_HELPER") != "1" {
		return
	}
	err := RunStdio(context.Background(), appleads.NewManager(config.Config{}, "none"), false)
	if err != nil {
		os.Exit(2)
	}
	os.Exit(0)
}
