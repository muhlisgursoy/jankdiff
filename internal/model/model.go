// Package model defines the on-disk capture and report formats.
// All event and frame times are milliseconds relative to the trigger.
package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const Version = "1.0"

type Frame struct {
	T    int    `json:"t_ms"`
	Data []byte `json:"jpeg"`
}

type Shift struct {
	T       int      `json:"t_ms"`
	Value   float64  `json:"value"`
	Sources []Source `json:"sources"`
}

type Source struct {
	Selector string `json:"selector"`
	Before   [4]int `json:"before"`
	After    [4]int `json:"after"`
}

type Script struct {
	URL      string  `json:"source_url"`
	Function string  `json:"function_name"`
	Invoker  string  `json:"invoker"`
	Position int     `json:"char_position"`
	Duration float64 `json:"duration_ms"`
	Layout   float64 `json:"forced_layout_ms"`
}

type LongFrame struct {
	T        int      `json:"t_ms"`
	Duration float64  `json:"duration_ms"`
	Blocked  float64  `json:"blocking_ms"`
	Scripts  []Script `json:"scripts"`
}

type Animation struct {
	T        int    `json:"t_ms"`
	Name     string `json:"name"`
	Selector string `json:"selector"`
}

type Trace struct {
	URL        string      `json:"url"`
	Browser    string      `json:"browser"`
	Width      int         `json:"width"`
	Height     int         `json:"height"`
	Trigger    string      `json:"trigger"`
	Duration   int         `json:"duration_ms"`
	Shifts     []Shift     `json:"shifts"`
	LongFrames []LongFrame `json:"long_frames"`
	Animations []Animation `json:"animations"`
}

type Capture struct {
	Version string  `json:"schema_version"`
	Trace   Trace   `json:"trace"`
	Frames  []Frame `json:"frames"`
}

type Budget struct {
	CLS       float64  `json:"max_cls_delta"`
	LoAF      float64  `json:"max_loaf_ms"`
	LoAFDelta *float64 `json:"max_loaf_delta_ms,omitempty"`
	Pixels    float64  `json:"max_changed_pct"`
	Flickers  int      `json:"max_extra_flickers"`
}

func DefaultBudget() Budget { return Budget{CLS: .03, LoAF: 80, Pixels: 4, Flickers: 0} }
func (b Budget) Validate() error {
	if (b.LoAFDelta != nil && *b.LoAFDelta < 0) || b.CLS < 0 || b.LoAF < 0 || b.Pixels < 0 || b.Pixels > 100 || b.Flickers < 0 {
		return errors.New("invalid budgets: use non-negative limits and 0–100 for max_changed_pct")
	}
	return nil
}

// FrameLimit allows opt-in baseline headroom while retaining an absolute
// floor for fast pages with no recorded long frames.
func (b Budget) FrameLimit(base float64) float64 {
	if b.LoAFDelta == nil {
		return b.LoAF
	}
	return max(b.LoAF, base+*b.LoAFDelta)
}

type Pair struct {
	T         int     `json:"t_ms"`
	Base      int     `json:"base"`
	Candidate int     `json:"candidate"`
	Pixels    float64 `json:"changed_pct"`
}

type Finding struct {
	Type   string         `json:"type"`
	T      int            `json:"t_ms"`
	End    int            `json:"end_ms,omitempty"`
	Value  float64        `json:"value"`
	Detail string         `json:"detail,omitempty"`
	Visual *FindingVisual `json:"visual,omitempty"`
}

type FindingVisual struct {
	Start int     `json:"start_ms"`
	End   int     `json:"end_ms"`
	Peak  float64 `json:"peak_pct"`
}

type Metrics struct {
	CLS      float64 `json:"cls"`
	LoAF     float64 `json:"loaf_ms"`
	Flickers int     `json:"flickers"`
}

type Summary struct {
	Verdict   string    `json:"verdict"`
	Base      Metrics   `json:"base"`
	Candidate Metrics   `json:"candidate"`
	Peak      float64   `json:"peak_pct"`
	Final     float64   `json:"final_pct"`
	Findings  []Finding `json:"findings"`
}

type Report struct {
	Version   string   `json:"schema_version"`
	Title     string   `json:"title"`
	Base      Trace    `json:"base"`
	Candidate Trace    `json:"candidate"`
	Budget    Budget   `json:"budget"`
	Summary   Summary  `json:"summary"`
	Timeline  []Pair   `json:"timeline"`
	Images    [][]byte `json:"images"`
}

func Read(path string, dst any) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > 160<<20 {
		return fmt.Errorf("%s: expected a regular JSON file up to 160 MiB", path)
	}
	dec := json.NewDecoder(f)
	dec.DisallowUnknownFields()
	if err = dec.Decode(dst); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if dec.Decode(new(any)) != io.EOF {
		return fmt.Errorf("%s: trailing JSON", path)
	}
	return nil
}

func Write(path string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return WriteFile(path, b)
}

// WriteFile publishes a complete file at once. A reviewer reading during a
// comparison can finish the previous version without seeing half-written JSON.
func WriteFile(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".jankdiff-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	_, writeErr := f.Write(data)
	if err := f.Close(); err != nil {
		return err
	}
	if writeErr != nil {
		return writeErr
	}
	return replaceFile(name, path)
}
