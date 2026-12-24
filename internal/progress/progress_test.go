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
	r1, eta1, idle1 := rt.update(t0.Add(1*time.Second), 1<<20)
	if math.Abs(r1-float64(1<<20)) > 1 {
		t.Fatalf("expected ~1 MiB/s at t+1s, got %f", r1)
	}
	if math.Abs(eta1-float64(1<<20)) > 1 {
		t.Fatalf("expected ~1 MiB/s eta rate at t+1s, got %f", eta1)
	}
	if idle1 != 0 {
		t.Fatalf("expected idle=0 when bytes advanced, got %v", idle1)
	}
	rt.update(t0.Add(2*time.Second), 2<<20)

	// Speed doubles to 2 MiB/s over t+2s..t+4s.
	rt.update(t0.Add(3*time.Second), 4<<20)
	r2, _, _ := rt.update(t0.Add(4*time.Second), 6<<20)
	if r2 < float64(1.8*(1<<20)) {
		t.Fatalf("expected recent sliding-window rate near 2 MiB/s, got %f", r2)
	}

	// Stall for 3 seconds (beyond speedWindow=2s): recent speed must drop to 0 and idle=3s.
	rt.update(t0.Add(5*time.Second), 6<<20)
	rt.update(t0.Add(6*time.Second), 6<<20)
	rStall, _, idleStall := rt.update(t0.Add(7*time.Second), 6<<20)
	if rStall != 0 {
		t.Fatalf("expected 0 rate after stall, got %f", rStall)
	}
	if idleStall != 3*time.Second {
		t.Fatalf("expected 3s idle after stall, got %v", idleStall)
	}

	// Rollback (retry from zero) resets cleanly without negative speed.
	rReset, etaReset, idleReset := rt.update(t0.Add(8*time.Second), 0)
	if rReset != 0 || etaReset != 0 || idleReset != 0 {
		t.Fatalf("expected 0 rates/idle after rollback, got %f / %f / %v", rReset, etaReset, idleReset)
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
	if got, _, _ := formatTimeField(50, 100, 10, 10, 5*time.Second, 0, 0, false); got != "ETA 5s" {
		t.Fatalf("got %q, want 'ETA 5s'", got)
	}
	if got, _, _ := formatTimeField(50, 100, 0, 0, 5*time.Second, 1*time.Second, 0, false); got != "ETA --" {
		t.Fatalf("got %q, want 'ETA --'", got)
	}
	if got, stalled, severe := formatTimeField(50, 100, 0, 10, 10*time.Second, 14*time.Second, 60*time.Second, false); got != "stall 14s/1m00s" || !stalled || severe {
		t.Fatalf("got (%q, stalled=%v, severe=%v), want ('stall 14s/1m00s', true, false)", got, stalled, severe)
	}
	if got, stalled, severe := formatTimeField(50, 100, 0, 0, 50*time.Second, 48*time.Second, 60*time.Second, false); got != "stall 48s/1m00s" || !stalled || !severe {
		t.Fatalf("got (%q, stalled=%v, severe=%v), want ('stall 48s/1m00s', true, true)", got, stalled, severe)
	}
	if got, stalled, _ := formatTimeField(50, 100, 0, 0, 10*time.Second, 5*time.Second, 0, false); got != "stall 5s" || !stalled {
		t.Fatalf("got (%q, stalled=%v), want ('stall 5s', true)", got, stalled)
	}
	if got, _, _ := formatTimeField(100, 100, 10, 10, 5*time.Second, 0, 0, false); got != "ETA 0s" {
		t.Fatalf("got %q, want 'ETA 0s'", got)
	}
	if got, _, _ := formatTimeField(100, 100, 10, 10, 75*time.Second, 0, 0, true); got != "in 1m15s" {
		t.Fatalf("got %q, want 'in 1m15s'", got)
	}
	if got, _, _ := formatTimeField(42, 0, 10, 10, 12*time.Second, 0, 0, false); got != "12s" {
		t.Fatalf("got %q, want '12s'", got)
	}
}

func TestWideTerminalPreservesLongLabelAndAlignsBars(t *testing.T) {
	s1 := lineSpec{
		label: "[2/10] total 3/12", done: 1200 << 20, total: 2600 << 20,
		rate: 18 << 20, etaRate: 18 << 20, elapsed: 40 * time.Second,
	}
	longLabel := "fetch model-00001-of-00004.safetensors"
	s2 := lineSpec{
		label: longLabel, done: 310 << 20, total: 500 << 20,
		rate: 22 << 20, etaRate: 22 << 20, elapsed: 14 * time.Second,
		connBadge: "4/4c", spark: "▁▂▃▄▅▆▇█",
	}
	l1, l2 := formatTwoInteractiveLines(s1, s2, 140)
	if !strings.Contains(l2, longLabel) {
		t.Fatalf("expected long label %q to stay untruncated on 140-col terminal, got: %q", longLabel, l2)
	}
	if strings.Contains(l2, "…") {
		t.Fatalf("unexpected truncation ellipsis on wide terminal: %q", l2)
	}
	idx1 := strings.Index(l1, " [")
	idx2 := strings.Index(l2, " [")
	if idx1 <= 0 || idx1 != idx2 {
		t.Fatalf("expected aligned '[' columns between line1 (%d) and line2 (%d):\n%s\n%s", idx1, idx2, l1, l2)
	}
	if runeLen(l1) >= 140 || runeLen(l2) >= 140 {
		t.Fatalf("lines exceeded terminal width: %d / %d", runeLen(l1), runeLen(l2))
	}
}

func TestSegmentedProgressBar(t *testing.T) {
	segs := []segSnapshot{
		{done: 100, total: 100}, // complete
		{done: 50, total: 100},  // half
		{done: 10, total: 100},  // partial cell
		{done: 0, total: 100},   // empty
	}
	bar := renderBarCells(160, 400, segs, 19) // 4*4 + 3 separators = 19
	if runeLen(bar) != 19 {
		t.Fatalf("segmented bar width = %d, want 19 (%q)", runeLen(bar), bar)
	}
	if strings.Count(bar, "│") != 3 {
		t.Fatalf("expected 3 segment separators in %q", bar)
	}
	parts := strings.Split(bar, "│")
	if parts[0] != "████" || parts[1] != "██░░" || !strings.Contains(parts[2], "▒") || parts[3] != "░░░░" {
		t.Fatalf("unexpected segment fill: %#v", parts)
	}

	// Narrow bar falls back cleanly without panicking or exceeding width.
	narrow := renderBarCells(160, 400, segs, 6)
	if runeLen(narrow) != 6 {
		t.Fatalf("narrow fallback bar width = %d, want 6 (%q)", runeLen(narrow), narrow)
	}
}

func TestColorAndOSCTitle(t *testing.T) {
	var buf bytes.Buffer
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	b := &Bar{
		out:          &buf,
		total:        1000,
		label:        "total 0/1",
		interactive:  true,
		color:        true,
		titleEnabled: true,
		stop:         make(chan struct{}),
		stopped:      make(chan struct{}),
		started:      now,
		lastDone:     -1,
		tracker:      newRateTracker(now),
		now:          func() time.Time { return now },
		widthFunc:    func() int { return 120 },
	}
	sub := b.StartSub(1000, "fetch weights.safetensors")
	sub.SetConnTotal(4)
	sub.AddActiveConn(2)
	sub.AddRetryingConn(1)
	sub.SetStallTimeout(60 * time.Second)
	sub.InitSegments([]int64{250, 250, 250, 250}, []int64{250, 125, 0, 0})

	now = now.Add(1 * time.Second)
	b.Add(375)
	sub.Add(375)
	b.render(false)
	out := buf.String()
	if !strings.Contains(out, "\x1b]0;hftools ") || !strings.Contains(out, "\x07") {
		t.Fatalf("expected OSC title update in output: %q", out)
	}
	if !strings.Contains(out, ansiYellow+"2/4c ↻1"+ansiReset) {
		t.Fatalf("expected yellow retrying badge in output: %q", out)
	}
	if !strings.Contains(out, "│") {
		t.Fatalf("expected segmented bar in output: %q", out)
	}

	// Final render must reset OSC title with "\x1b]0;\x07".
	buf.Reset()
	sub.Finish()
	now = now.Add(2 * time.Second)
	b.Add(625)
	b.render(true)
	if !strings.Contains(buf.String(), "\x1b]0;\x07") {
		t.Fatalf("expected OSC title reset on final render: %q", buf.String())
	}
}

func TestRetryHistoryAndTimeSinceFailure(t *testing.T) {
	var buf bytes.Buffer
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	b := &Bar{
		out:         &buf,
		total:       1000,
		label:       "total 0/2",
		interactive: true,
		color:       true,
		stop:        make(chan struct{}),
		stopped:     make(chan struct{}),
		started:     now,
		lastDone:    -1,
		tracker:     newRateTracker(now),
		now:         func() time.Time { return now },
		widthFunc:   func() int { return 150 },
	}
	sub := b.StartSub(500, "fetch shard.safetensors")
	sub.SetConnTotal(4)
	sub.AddActiveConn(3)
	sub.AddRetryingConn(1)

	// Record 3 retries at t=10s.
	now = now.Add(10 * time.Second)
	for i := 0; i < 3; i++ {
		b.RecordRetry()
		sub.RecordRetry()
	}

	// 8 seconds later: overall shows "retried 3 (8s ago)" in yellow; sub shows "3/4c ↻1/3 (8s)" in yellow.
	now = now.Add(8 * time.Second)
	b.Add(200)
	sub.Add(200)
	b.render(false)
	out := buf.String()
	if !strings.Contains(out, ansiYellow+"retried 3 (8s ago)"+ansiReset) {
		t.Fatalf("expected yellow overall retry history in output: %q", out)
	}
	if !strings.Contains(out, ansiYellow+"3/4c ↻1/3 (8s)"+ansiReset) {
		t.Fatalf("expected yellow file retry badge '3/4c ↻1/3 (8s)' in output: %q", out)
	}

	// 2 minutes later after recovery (retrying back to 0): badges turn dim and show elapsed time since last failure.
	buf.Reset()
	sub.AddRetryingConn(-1)
	sub.AddActiveConn(1)
	now = now.Add(2 * time.Minute)
	b.Add(100)
	sub.Add(100)
	b.render(false)
	out2 := buf.String()
	if !strings.Contains(out2, ansiDim+"retried 3 (2m08s ago)"+ansiReset) {
		t.Fatalf("expected dim recovered overall retry badge in output: %q", out2)
	}
	if !strings.Contains(out2, ansiDim+"4/4c ↻3 (2m08s)"+ansiReset) {
		t.Fatalf("expected dim recovered file retry badge in output: %q", out2)
	}
}

func TestFormatLabelAndAdaptiveWidth(t *testing.T) {
	trunc := formatLabel("fetch model-00001-of-00004.safetensors", 20)
	if runeLen(trunc) != 20 || !strings.Contains(trunc, "…") {
		t.Fatalf("unexpected truncated label: %q (len=%d)", trunc, runeLen(trunc))
	}
	for _, cols := range []int{50, 70, 80, 100, 120, 160} {
		line := formatInteractiveLine("fetch model-00001-of-00004.safetensors", 512<<20, 1<<30, 25<<20, 20<<20, 10*time.Second, "3/4c ↻1", "▁▂▃▄▅▆▇█", 1, cols, false)
		if runeLen(line) >= cols {
			t.Errorf("cols=%d: rendered line length %d exceeds cols-1: %q", cols, runeLen(line), line)
		}
		if !strings.Contains(line, "ETA ") {
			t.Errorf("cols=%d: expected ETA in line: %q", cols, line)
		}
		if cols >= 100 && !strings.Contains(line, "3/4c ↻1") {
			t.Errorf("cols=%d: expected connection badge in line: %q", cols, line)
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
	sub.SetConnTotal(4)
	sub.AddActiveConn(4)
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
	if !strings.Contains(out1, "4/4c") {
		t.Fatalf("expected active connection badge '4/4c' in output: %q", out1)
	}
	if !strings.Contains(out1, "ETA ") {
		t.Fatalf("expected ETA in interactive multi-bar output: %q", out1)
	}

	// Second render should move cursor up 1 line to overwrite line 1 and reflect
	// dynamic session changes (2 active, 1 retrying).
	buf.Reset()
	sub.AddActiveConn(-2)
	sub.AddRetryingConn(1)
	now = now.Add(1 * time.Second)
	b.Add(125)
	sub.Add(125)
	b.render(false)
	if !strings.HasPrefix(buf.String(), "\x1b[1A") {
		t.Fatalf("expected cursor-up ANSI prefix on 2-line redraw, got: %q", buf.String())
	}
	if !strings.Contains(buf.String(), "2/4c ↻1") {
		t.Fatalf("expected retrying badge '2/4c ↻1' in redraw: %q", buf.String())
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
	nilBar.SetConnTotal(4)
	nilBar.AddActiveConn(1)
	nilBar.AddRetryingConn(1)
	nilBar.RecordRetry()
	nilBar.InitSegments([]int64{10, 10}, []int64{5, 0})
	nilBar.SetSegmentDone(0, 10)
	nilBar.SetStallTimeout(time.Second)
	nilBar.ClearSub()
	nilBar.Logf("ignored")
	nilBar.Finish()
	nilSub.Add(10)
	nilSub.AddCompleted(10)
	nilSub.SetDone(10)
	nilSub.SetLabel("x")
	nilSub.SetConnTotal(4)
	nilSub.AddActiveConn(1)
	nilSub.AddRetryingConn(1)
	nilSub.RecordRetry()
	nilSub.InitSegments([]int64{10, 10}, []int64{5, 0})
	nilSub.SetSegmentDone(0, 10)
	nilSub.SetStallTimeout(time.Second)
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
