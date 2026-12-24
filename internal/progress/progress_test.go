package progress

import (
	"bytes"
	"io"
	"math"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestNew(t *testing.T) {
	var buf bytes.Buffer
	b := New(&buf, 100, "test")
	if b == nil {
		t.Fatal("New returned nil")
	}
	if b.Done() != 0 {
		t.Fatalf("expected Done()=0, got %d", b.Done())
	}
	b.Finish()
}

func TestAdd(t *testing.T) {
	var buf bytes.Buffer
	b := New(&buf, 100, "test")
	b.Add(10)
	if b.Done() != 10 {
		t.Fatalf("expected Done()=10, got %d", b.Done())
	}
	b.Add(5)
	if b.Done() != 15 {
		t.Fatalf("expected Done()=15, got %d", b.Done())
	}
	b.Finish()
}

func TestAddCompleted(t *testing.T) {
	var buf bytes.Buffer
	b := New(&buf, 100, "test")
	b.AddCompleted(20)
	if b.Done() != 20 {
		t.Fatalf("expected Done()=20, got %d", b.Done())
	}
	if b.rateBase.Load() != 20 {
		t.Fatalf("expected rateBase=20, got %d", b.rateBase.Load())
	}
	b.Finish()
}

func TestSetDone(t *testing.T) {
	var buf bytes.Buffer
	b := New(&buf, 100, "test")
	b.SetDone(50)
	if b.Done() != 50 {
		t.Fatalf("expected Done()=50, got %d", b.Done())
	}
	if b.rateBase.Load() != 50 {
		t.Fatalf("expected rateBase=50, got %d", b.rateBase.Load())
	}
	b.Finish()
}

func TestSetLabel(t *testing.T) {
	var buf bytes.Buffer
	b := New(&buf, 100, "initial")
	b.SetLabel("updated")
	b.labelMu.RLock()
	label := b.label
	b.labelMu.RUnlock()
	if label != "updated" {
		t.Fatalf("expected label 'updated', got '%s'", label)
	}
	b.Finish()
}

func TestFinishIdempotent(t *testing.T) {
	var buf bytes.Buffer
	b := New(&buf, 100, "test")
	b.Finish()
	b.Finish() // should not panic or block
}

func TestFinishConcurrent(t *testing.T) {
	var buf bytes.Buffer
	b := New(&buf, 100, "test")
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b.Finish()
		}()
	}
	wg.Wait()
}

func TestRenderNonInteractive(t *testing.T) {
	var buf bytes.Buffer
	b := New(&buf, 100, "test")
	b.SetDone(50)
	b.Finish()
	output := buf.String()
	if !strings.Contains(output, "50.00%") {
		t.Fatalf("expected output to contain '50.00%%', got: %s", output)
	}
}

func TestRenderZeroTotal(t *testing.T) {
	var buf bytes.Buffer
	b := New(&buf, 0, "test") // total = 0 -> indeterminate
	b.Add(42)
	b.Finish()
	output := buf.String()
	if !strings.Contains(output, "42 B") {
		t.Fatalf("expected output to contain '42 B', got: %s", output)
	}
}

func TestRenderExceedsTotal(t *testing.T) {
	var buf bytes.Buffer
	b := New(&buf, 100, "test")
	b.SetDone(120)
	b.Finish()
	output := buf.String()
	// should clamp to 100% not show 120%
	if !strings.Contains(output, "100.00%") {
		t.Fatalf("expected output to contain '100.00%%', got: %s", output)
	}
}

func TestLogf(t *testing.T) {
	var buf bytes.Buffer
	b := New(&buf, 100, "test")
	b.Logf("message: %d", 42)
	b.Finish()
	output := buf.String()
	if !strings.Contains(output, "message: 42") {
		t.Fatalf("expected output to contain 'message: 42', got: %s", output)
	}
}

func TestAddConcurrent(t *testing.T) {
	var buf bytes.Buffer
	b := New(&buf, 10000, "test")
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b.Add(1)
		}()
	}
	wg.Wait()
	if b.Done() != 100 {
		t.Fatalf("expected Done()=100, got %d", b.Done())
	}
	b.Finish()
}

func TestFormatBytes(t *testing.T) {
	tests := []struct {
		input    int64
		expected string
	}{
		{0, "0 B"},
		{512, "512 B"},
		{1023, "1023 B"},
		{1024, "1.0 KiB"},
		{1536, "1.5 KiB"},
		{1024 * 1024, "1.0 MiB"},
		{1024 * 1024 * 1024, "1.0 GiB"},
		{1024 * 1024 * 1024 * 1024, "1.0 TiB"},
	}
	for _, tc := range tests {
		got := formatBytes(tc.input)
		if got != tc.expected {
			t.Errorf("formatBytes(%d) = %q, want %q", tc.input, got, tc.expected)
		}
	}
}

func TestSetLabelVersionIncrement(t *testing.T) {
	var buf bytes.Buffer
	b := New(&buf, 100, "test")
	v0 := b.labelVersion.Load()
	b.SetLabel("new")
	v1 := b.labelVersion.Load()
	if v1 != v0+1 {
		t.Fatalf("expected labelVersion to increment by 1 (%d -> %d)", v0, v1)
	}
	b.Finish()
}

func TestFormatDuration(t *testing.T) {
	tests := []struct {
		d    time.Duration
		want string
	}{
		{-5 * time.Second, "0s"},
		{0, "0s"},
		{9 * time.Second, "9s"},
		{59 * time.Second, "59s"},
		{60 * time.Second, "1m00s"},
		{192 * time.Second, "3m12s"},
		{3600 * time.Second, "1h00m"},
		{3*time.Hour + 24*time.Minute, "3h24m"},
		{26 * time.Hour, "1d02h"},
		{120 * 24 * time.Hour, ">99d"},
	}
	for _, tc := range tests {
		if got := FormatDuration(tc.d); got != tc.want {
			t.Errorf("FormatDuration(%v) = %q, want %q", tc.d, got, tc.want)
		}
	}
}

func TestRateTrackerSlidingWindowAndStall(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	rt := newRateTracker(t0)

	// 1 MiB/s for the first 2 seconds.
	r1, eta1 := rt.update(t0.Add(1*time.Second), 1<<20)
	if math.Abs(r1-float64(1<<20)) > 1 {
		t.Fatalf("expected ~1 MiB/s at t+1s, got %f", r1)
	}
	if math.Abs(eta1-float64(1<<20)) > 1 {
		t.Fatalf("expected ~1 MiB/s eta rate at t+1s, got %f", eta1)
	}
	rt.update(t0.Add(2*time.Second), 2<<20)

	// Speed doubles to 2 MiB/s over t+2s..t+4s.
	rt.update(t0.Add(3*time.Second), 4<<20)
	r2, _ := rt.update(t0.Add(4*time.Second), 6<<20)
	if r2 < float64(1.8*(1<<20)) {
		t.Fatalf("expected recent sliding-window rate near 2 MiB/s, got %f", r2)
	}

	// Stall for 3 seconds (beyond speedWindow=2s): recent speed must drop to 0.
	rt.update(t0.Add(5*time.Second), 6<<20)
	rt.update(t0.Add(6*time.Second), 6<<20)
	rStall, _ := rt.update(t0.Add(7*time.Second), 6<<20)
	if rStall != 0 {
		t.Fatalf("expected 0 rate after stall, got %f", rStall)
	}

	// Rollback (retry from zero) resets cleanly without negative speed.
	rReset, etaReset := rt.update(t0.Add(8*time.Second), 0)
	if rReset != 0 || etaReset != 0 {
		t.Fatalf("expected 0 rates after rollback, got %f / %f", rReset, etaReset)
	}
}

func TestSparklineRendering(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	rt := newRateTracker(t0)

	// Initially idle -> all middle dots.
	if got := rt.sparkline(6); got != "······" {
		t.Fatalf("idle sparkline = %q, want %q", got, "······")
	}

	// Feed rising traffic across 4 half-second steps.
	var total int64
	for i := 1; i <= 4; i++ {
		total += int64(i) * (512 << 10)
		rt.update(t0.Add(time.Duration(i)*sparkStep), total)
	}
	sp := rt.sparkline(6)
	runes := []rune(sp)
	if len(runes) != 6 {
		t.Fatalf("expected sparkline width 6, got %d (%q)", len(runes), sp)
	}
	// First two slots should be idle dots, rightmost should be peak '█'.
	if runes[0] != '·' || runes[1] != '·' {
		t.Fatalf("expected leading idle dots in %q", sp)
	}
	if runes[5] != '█' {
		t.Fatalf("expected peak block at right edge of %q", sp)
	}
}

func TestFormatTimeField(t *testing.T) {
	if got := formatTimeField(50, 100, 10, 5*time.Second, false); got != "ETA 5s" {
		t.Fatalf("got %q, want 'ETA 5s'", got)
	}
	if got := formatTimeField(50, 100, 0, 5*time.Second, false); got != "ETA --" {
		t.Fatalf("got %q, want 'ETA --'", got)
	}
	if got := formatTimeField(100, 100, 10, 5*time.Second, false); got != "ETA 0s" {
		t.Fatalf("got %q, want 'ETA 0s'", got)
	}
	if got := formatTimeField(100, 100, 10, 75*time.Second, true); got != "in 1m15s" {
		t.Fatalf("got %q, want 'in 1m15s'", got)
	}
	if got := formatTimeField(42, 0, 10, 12*time.Second, false); got != "12s" {
		t.Fatalf("got %q, want '12s'", got)
	}
}

func TestFormatLabelAndAdaptiveWidth(t *testing.T) {
	trunc := formatLabel("fetch model-00001-of-00004.safetensors", 20)
	if runeLen(trunc) != 20 || !strings.Contains(trunc, "…") {
		t.Fatalf("unexpected truncated label: %q (len=%d)", trunc, runeLen(trunc))
	}
	for _, cols := range []int{50, 70, 80, 100, 120, 160} {
		line := formatInteractiveLine("fetch model-00001-of-00004.safetensors", 512<<20, 1<<30, 25<<20, 20<<20, 10*time.Second, "▁▂▃▄▅▆▇█", 1, cols, false)
		if runeLen(line) >= cols {
			t.Errorf("cols=%d: rendered line length %d exceeds cols-1: %q", cols, runeLen(line), line)
		}
		if !strings.Contains(line, "ETA ") {
			t.Errorf("cols=%d: expected ETA in line: %q", cols, line)
		}
	}
}

func TestInteractiveMultiBarAndLogf(t *testing.T) {
	var buf bytes.Buffer
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	b := &Bar{
		out:         &buf,
		total:       1000,
		label:       "total 0/2",
		interactive: true,
		stop:        make(chan struct{}),
		stopped:     make(chan struct{}),
		started:     now,
		lastDone:    -1,
		tracker:     newRateTracker(now),
		now:         func() time.Time { return now },
		widthFunc:   func() int { return 110 },
	}

	sub := b.StartSub(500, "fetch weights.safetensors")
	now = now.Add(1 * time.Second)
	b.Add(250)
	sub.Add(250)
	b.render(false)

	out1 := buf.String()
	if b.renderedLines != 2 {
		t.Fatalf("expected renderedLines=2, got %d", b.renderedLines)
	}
	if !strings.Contains(out1, "total 0/2") || !strings.Contains(out1, "fetch weights.safetensors") {
		t.Fatalf("expected both parent and sub labels in output: %q", out1)
	}
	if !strings.Contains(out1, "ETA ") {
		t.Fatalf("expected ETA in interactive multi-bar output: %q", out1)
	}

	// Second render should move cursor up 1 line to overwrite line 1.
	buf.Reset()
	now = now.Add(1 * time.Second)
	b.Add(125)
	sub.Add(125)
	b.render(false)
	if !strings.HasPrefix(buf.String(), "\x1b[1A") {
		t.Fatalf("expected cursor-up ANSI prefix on 2-line redraw, got: %q", buf.String())
	}

	// Logf should clear both lines and reset renderedLines to 0.
	buf.Reset()
	b.Logf("[1/2] fetching weights.safetensors\n")
	if b.renderedLines != 0 {
		t.Fatalf("expected renderedLines=0 after Logf, got %d", b.renderedLines)
	}
	if !strings.Contains(buf.String(), "\x1b[1A") || !strings.Contains(buf.String(), "[1/2] fetching weights.safetensors\n") {
		t.Fatalf("unexpected Logf output: %q", buf.String())
	}

	// Re-render 2 lines, then finish sub-bar -> collapses to 1 line.
	b.render(false)
	buf.Reset()
	sub.Finish()
	if b.renderedLines != 1 {
		t.Fatalf("expected renderedLines=1 after sub.Finish(), got %d", b.renderedLines)
	}
	if !strings.Contains(buf.String(), "\r\x1b[2K\x1b[1A") {
		t.Fatalf("expected sub.Finish() to clear line 2 and move up: %q", buf.String())
	}

	// Final render ends with newline and elapsed time.
	buf.Reset()
	b.Add(625)
	b.render(true)
	if b.renderedLines != 0 || !strings.HasSuffix(buf.String(), "\n") || !strings.Contains(buf.String(), "in 2s") {
		t.Fatalf("unexpected final interactive output: %q", buf.String())
	}
}

func TestProxyReaderWriterAndNilSafety(t *testing.T) {
	// Nil Bar and SubBar must not panic.
	var nilBar *Bar
	var nilSub *SubBar
	nilBar.Add(10)
	nilBar.AddCompleted(10)
	nilBar.SetDone(10)
	nilBar.SetLabel("x")
	nilBar.ClearSub()
	nilBar.Logf("ignored")
	nilBar.Finish()
	nilSub.Add(10)
	nilSub.AddCompleted(10)
	nilSub.SetDone(10)
	nilSub.SetLabel("x")
	nilSub.Finish()

	var out bytes.Buffer
	b := New(&out, 100, "proxy")
	sub := b.StartSub(100, "sub")

	src := strings.NewReader("hello world")
	pr := ProxyReader(src, b, sub)
	var dst bytes.Buffer
	pw := ProxyWriter(&dst, b)
	n, err := io.Copy(pw, pr)
	if err != nil {
		t.Fatalf("io.Copy failed: %v", err)
	}
	if n != 11 || dst.String() != "hello world" {
		t.Fatalf("copied %d bytes (%q), want 11 ('hello world')", n, dst.String())
	}
	if b.Done() != 22 || sub.Done() != 11 {
		t.Fatalf("expected b.Done()=22 sub.Done()=11, got %d / %d", b.Done(), sub.Done())
	}
	sub.Finish()
	b.Finish()
}
