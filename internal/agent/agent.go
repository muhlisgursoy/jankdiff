// Package agent exposes read-only access to one report over MCP stdio.
// Tools accept no paths or URLs and never launch a browser.
package agent

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/muhlisgursoy/jankdiff/internal/model"
	"github.com/muhlisgursoy/jankdiff/internal/report"
)

type moment struct {
	MS int `json:"ms" jsonschema:"Time in milliseconds from the trigger"`
}
type empty struct{}
type evidence struct {
	Pair   model.Pair        `json:"pair"`
	Shifts []model.Shift     `json:"shifts"`
	Frames []model.LongFrame `json:"long_frames"`
}

func Server(r *model.Report, version string) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "jankdiff", Version: version}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "summarize_diff", Description: "Read the verdict, comparison metrics and budget breaches."},
		func(context.Context, *mcp.CallToolRequest, empty) (*mcp.CallToolResult, model.Summary, error) {
			return nil, r.Summary, nil
		})
	mcp.AddTool(server, &mcp.Tool{Name: "inspect_jank", Description: "Get candidate layout sources and script timings within 100 ms of a moment."},
		func(_ context.Context, _ *mcp.CallToolRequest, m moment) (*mcp.CallToolResult, evidence, error) {
			var out evidence
			if m.MS < 0 || m.MS > r.Timeline[len(r.Timeline)-1].T {
				return nil, out, fmt.Errorf("time outside recording")
			}
			out.Pair = report.At(r, m.MS)
			for _, s := range r.Candidate.Shifts {
				if s.T >= m.MS-100 && s.T <= m.MS+100 {
					out.Shifts = append(out.Shifts, s)
				}
			}
			for _, f := range r.Candidate.LongFrames {
				if f.T+int(f.Duration) >= m.MS-100 && f.T <= m.MS+100 {
					out.Frames = append(out.Frames, f)
				}
			}
			return nil, out, nil
		})
	mcp.AddTool(server, &mcp.Tool{Name: "compare_frames", Description: "Return baseline then candidate JPEG at the specified time. Includes screen contents."},
		func(_ context.Context, _ *mcp.CallToolRequest, m moment) (*mcp.CallToolResult, any, error) {
			if m.MS < 0 || m.MS > r.Timeline[len(r.Timeline)-1].T {
				return nil, nil, fmt.Errorf("time outside recording")
			}
			p := report.At(r, m.MS)
			return &mcp.CallToolResult{Content: []mcp.Content{
				&mcp.ImageContent{MIMEType: "image/jpeg", Data: r.Images[p.Base]},
				&mcp.ImageContent{MIMEType: "image/jpeg", Data: r.Images[p.Candidate]},
			}}, nil, nil
		})
	return server
}

func Serve(ctx context.Context, r *model.Report, version string) error {
	return Server(r, version).Run(ctx, &mcp.StdioTransport{})
}
