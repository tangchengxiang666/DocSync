package progress

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/mattn/go-isatty"
)

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// Bar renders a lightweight TTY-only animated progress bar to stderr.
// When disabled (non-TTY / CI / pipes), all methods are zero-cost no-ops.
type Bar struct {
	enabled bool
	w       io.Writer
	total   int

	mu      sync.Mutex
	current int
	label   string
	started time.Time
	stopCh  chan struct{}
	doneCh  chan struct{}
	closed  bool
}

// NewStderr creates a progress bar targeting os.Stderr, enabled only on interactive TTYs.
func NewStderr(total int) *Bar {
	isTTY := isatty.IsTerminal(os.Stderr.Fd()) || isatty.IsCygwinTerminal(os.Stderr.Fd())
	return New(os.Stderr, total, isTTY)
}

// New creates a progress bar writing to w when enabled is true.
func New(w io.Writer, total int, enabled bool) *Bar {
	if total <= 0 {
		total = 1
	}
	b := &Bar{
		enabled: enabled && w != nil,
		w:       w,
		total:   total,
		started: time.Now(),
	}
	if b.enabled {
		b.stopCh = make(chan struct{})
		b.doneCh = make(chan struct{})
		go b.loop()
	}
	return b
}

// Step updates the current step index (1-based) and status message.
func (b *Bar) Step(step int, label string) {
	if b == nil || !b.enabled {
		return
	}
	b.mu.Lock()
	if step < 0 {
		step = 0
	}
	if step > b.total {
		step = b.total
	}
	b.current = step
	b.label = label
	b.mu.Unlock()
}

// Done stops the animation loop and clears the progress line cleanly.
func (b *Bar) Done() {
	if b == nil || !b.enabled {
		return
	}
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	b.closed = true
	close(b.stopCh)
	b.mu.Unlock()

	<-b.doneCh
	_, _ = fmt.Fprint(b.w, "\r\033[K")
}

func (b *Bar) loop() {
	defer close(b.doneCh)
	ticker := time.NewTicker(80 * time.Millisecond)
	defer ticker.Stop()
	frame := 0
	for {
		select {
		case <-b.stopCh:
			return
		case <-ticker.C:
			b.render(frame)
			frame = (frame + 1) % len(spinnerFrames)
		}
	}
}

func (b *Bar) render(frame int) {
	b.mu.Lock()
	cur := b.current
	total := b.total
	label := b.label
	elapsed := time.Since(b.started).Seconds()
	b.mu.Unlock()

	const width = 12
	filled := 0
	if total > 0 {
		filled = cur * width / total
	}
	if filled > width {
		filled = width
	}
	bar := strings.Repeat("█", filled) + strings.Repeat("░", width-filled)
	spin := spinnerFrames[frame]
	_, _ = fmt.Fprintf(b.w, "\r\033[K%s [%s] %d/%d %s (%.1fs)", spin, bar, cur, total, label, elapsed)
}
