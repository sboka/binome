package ssh

import (
	"io"
	"runtime"
	"strings"
	"testing"
	"time"
)

// deadClient answers a keepalive immediately with an error (connection alive check fails fast).
type deadClient struct{}

func (deadClient) SendRequest(string, bool, []byte) (bool, []byte, error) {
	return false, nil, io.EOF
}

// hungClient never answers until release is closed, simulating a connection that is open
// but wedged (the failure mode that motivated the bounded probe).
type hungClient struct{ release chan struct{} }

func (c hungClient) SendRequest(string, bool, []byte) (bool, []byte, error) {
	<-c.release
	return false, nil, io.EOF
}

// aliveProbeGoroutines counts live goroutines belonging to aliveProbe's closures by
// scanning full goroutine dumps. This is immune to ambient scheduler noise, so it isolates
// leaks from the probe itself rather than from unrelated background work.
func aliveProbeGoroutines() int {
	buf := make([]byte, 1<<20)
	n := runtime.Stack(buf, true)
	count := 0
	for _, block := range strings.Split(string(buf[:n]), "\n\n") {
		if strings.Contains(block, "aliveProbe.func") {
			count++
		}
	}
	return count
}

// settleProbeGoroutines polls until no aliveProbe goroutines remain or the deadline passes,
// returning the residual count (0 means fully drained).
func settleProbeGoroutines(d time.Duration) int {
	deadline := time.Now().Add(d)
	for {
		if n := aliveProbeGoroutines(); n == 0 || time.Now().After(deadline) {
			return n
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestAliveProbeFastNoGoroutineLeak covers the done-wins branch: SendRequest returns before
// the timeout. With unbuffered channels the losing timer goroutine would block forever on
// its send; buffered channels let it exit.
func TestAliveProbeFastNoGoroutineLeak(t *testing.T) {
	const probeTimeout = 15 * time.Millisecond
	const iterations = 200
	for i := 0; i < iterations; i++ {
		if aliveProbe(deadClient{}, probeTimeout) {
			t.Fatalf("iteration %d: dead client should report not-alive", i)
		}
	}
	if leaked := settleProbeGoroutines(2 * time.Second); leaked != 0 {
		t.Fatalf("aliveProbe leaked %d goroutine(s) after %d fast probes", leaked, iterations)
	}
}

// TestAliveProbeHungNoGoroutineLeak covers the timeout-wins branch: SendRequest blocks past
// the probe deadline. After the probe returns the caller no longer reads the done channel,
// so an unbuffered channel would strand the SendRequest goroutine permanently.
func TestAliveProbeHungNoGoroutineLeak(t *testing.T) {
	const probeTimeout = 15 * time.Millisecond
	const probes = 100
	release := make(chan struct{})
	for i := 0; i < probes; i++ {
		if aliveProbe(hungClient{release: release}, probeTimeout) {
			t.Fatalf("probe %d: hung client should report not-alive after timeout", i)
		}
	}
	// Probe already timed out; releasing SendRequest lets the done goroutines send and exit.
	close(release)
	if leaked := settleProbeGoroutines(2 * time.Second); leaked != 0 {
		t.Fatalf("aliveProbe leaked %d goroutine(s) after releasing %d hung probes", leaked, probes)
	}
}
