package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/muhlisgursoy/jankdiff/internal/model"
)

func TestMCP(t *testing.T) {
	r := &model.Report{Version: model.Version, Timeline: []model.Pair{{T: 0}, {T: 90}}, Images: [][]byte{{1, 2}}, Summary: model.Summary{Verdict: "pass", Findings: []model.Finding{}}}
	path := filepath.Join(t.TempDir(), "report.json")
	if err := model.Write(path, r); err != nil {
		t.Fatal(err)
	}
	server := Server(path, "test")
	ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	a, b := mcp.NewInMemoryTransports()
	ss, err := server.Connect(ctx, a, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := client.Connect(ctx, b, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	tools, err := cs.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 3 {
		t.Fatalf("bad tools %v %v", tools, err)
	}
	for _, name := range []string{"compare_frames", "inspect_jank", "summarize_diff"} {
		args := map[string]int{}
		if name != "summarize_diff" {
			args["ms"] = 40
		}
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil || res.IsError {
			t.Fatalf("%s: %+v %v", name, res, err)
		}
		if name == "compare_frames" && len(res.Content) != 2 {
			t.Fatalf("missing pair: %v", res)
		}
	}
	r.Summary.Verdict = "fail"
	if err := model.Write(path, r); err != nil {
		t.Fatal(err)
	}
	request := &mcp.CallToolParams{Name: "summarize_diff", Arguments: map[string]any{}}
	result, err := cs.CallTool(ctx, request)
	if err != nil || result.IsError || !strings.Contains(result.Content[0].(*mcp.TextContent).Text, "fail") {
		t.Fatalf("stale or missing result: %v %v", result, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	result, err = cs.CallTool(ctx, request)
	if err != nil || !result.IsError {
		t.Fatalf("expected tool error on missing report, got %v %v", result, err)
	}
}
