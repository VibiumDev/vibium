package api

import (
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// stampHarness runs the page's audio script in Node against a fake audio
// context and drives its tap with the given leads (playbackTime minus
// currentTime, in seconds), one per audio quantum. It prints the times the
// script stamps on its chunks, relative to the context clock's zero.
const stampHarness = `
globalThis.window = globalThis;
if (!globalThis.navigator) globalThis.navigator = {};
class AudioNode { connect() {} disconnect() {} }
globalThis.AudioNode = AudioNode;
globalThis.HTMLMediaElement = class { play() {} };
const T0 = 5000; // page-clock time of context time 0, in ms past timeOrigin
class Ctx {
  constructor() { this.currentTime = 1; this.sampleRate = 48000; this.destination = this.node(); }
  node() { const n = new AudioNode(); n.context = this; n.gain = { value: 1 }; return n; }
  createScriptProcessor() { return this.tap = this.node(); }
  createGain() { return this.node(); }
  getOutputTimestamp() { return { contextTime: this.currentTime, performanceTime: T0 + this.currentTime * 1000 }; }
}
globalThis.AudioContext = Ctx;
const times = [];
SCRIPT(m => times.push(m.time - performance.timeOrigin - T0));
const ctx = new Ctx();
ctx.node().connect(ctx.destination);
const leads = JSON.parse(process.argv[2]);
const captureFrom = Number(process.argv[3]);
const q = 4096 / ctx.sampleRate;
const input = { numberOfChannels: 1, getChannelData: () => new Float32Array(4096) };
for (const [i, lead] of leads.entries()) {
  window.__vibiumAudio.capturing = i >= captureFrom;
  ctx.tap.onaudioprocess({ playbackTime: ctx.currentTime + lead, inputBuffer: input });
  ctx.currentTime += q;
}
console.log(JSON.stringify(times));
`

func runStampHarness(t *testing.T, leads []float64, captureFrom int) []float64 {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not found")
	}
	js := filepath.Join(t.TempDir(), "stamp.js")
	src := strings.Replace(stampHarness, "SCRIPT", "("+browserAudioScript+")", 1)
	if err := os.WriteFile(js, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	arg, _ := json.Marshal(leads)
	out, err := exec.Command(node, js, string(arg), strconv.Itoa(captureFrom)).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	var times []float64
	if err := json.Unmarshal(out, &times); err != nil {
		t.Fatalf("output %q: %v", out, err)
	}
	return times
}

// Chunks are 100 ms of audio, so their stamps must be 100 ms apart.
func checkSteps(t *testing.T, times []float64) {
	t.Helper()
	if len(times) < 10 {
		t.Fatalf("only %d chunks", len(times))
	}
	for i := 1; i < len(times); i++ {
		if d := times[i] - times[i-1]; math.Abs(d-100) > 0.5 {
			t.Errorf("chunk %d stamped %.1f ms after chunk %d, want 100", i, d, i-1)
		}
	}
}

// Chrome: playbackTime is a steady one buffer ahead of currentTime, or more
// where output latency is higher. The first chunk is stamped where its
// audio is heard.
func TestBrowserTapStampSteadyLead(t *testing.T) {
	q := 4096.0 / 48000
	for _, lead := range []float64{q, 2 * q} {
		leads := make([]float64, 30)
		for i := range leads {
			leads[i] = lead
		}
		times := runStampHarness(t, leads, 0)
		checkSteps(t, times)
		if want := (1 + lead) * 1000; math.Abs(times[0]-want) > 0.5 {
			t.Errorf("lead %.1f ms: first chunk stamped %.1f ms, want %.1f", lead*1000, times[0], want)
		}
	}
}

// Firefox: after the main thread stalls, playbackTime stays ahead of
// currentTime by about the stall. The stamps must not jump with it.
func TestBrowserTapStampAfterStall(t *testing.T) {
	leads := make([]float64, 30)
	for i := 10; i < len(leads); i++ {
		leads[i] = 0.45
	}
	times := runStampHarness(t, leads, 0)
	checkSteps(t, times)
	if want := 1000.0; math.Abs(times[0]-want) > 0.5 {
		t.Errorf("first chunk stamped %.1f ms, want %.1f", times[0], want)
	}
}

// A stall between two listens must not move the next one's stamps.
func TestBrowserTapStampStallBeforeCapture(t *testing.T) {
	q := 4096.0 / 48000
	leads := make([]float64, 30)
	for i := 5; i < len(leads); i++ {
		leads[i] = 0.45
	}
	times := runStampHarness(t, leads, 10)
	checkSteps(t, times)
	if want := (1 + 10*q) * 1000; math.Abs(times[0]-want) > 0.5 {
		t.Errorf("first chunk stamped %.1f ms, want %.1f", times[0], want)
	}
}

// The smallest lead seen is used, not the first.
func TestBrowserTapStampLeadSettlesLower(t *testing.T) {
	q := 4096.0 / 48000
	leads := make([]float64, 30)
	for i := range leads {
		switch {
		case i < 5:
			leads[i] = 0.09
		case i < 15:
			leads[i] = 0.08
		default:
			leads[i] = 0.5
		}
	}
	times := runStampHarness(t, leads, 10)
	checkSteps(t, times)
	if want := (1 + 10*q + 0.08) * 1000; math.Abs(times[0]-want) > 0.5 {
		t.Errorf("first chunk stamped %.1f ms, want %.1f", times[0], want)
	}
}

// A callback that sees the clock past its playbackTime must not move any
// later stamp, on an engine with no idle lead or with one.
func TestBrowserTapStampNegativeLead(t *testing.T) {
	q := 4096.0 / 48000
	for _, lead := range []float64{0, q} {
		leads := make([]float64, 30)
		for i := range leads {
			leads[i] = lead
		}
		leads[3] = -0.01
		times := runStampHarness(t, leads, 5)
		checkSteps(t, times)
		if want := (1 + 5*q + lead) * 1000; math.Abs(times[0]-want) > 0.5 {
			t.Errorf("lead %.1f ms: first chunk stamped %.1f ms, want %.1f", lead*1000, times[0], want)
		}
	}
}

// With no usable reading yet, chunks are stamped by the context clock.
func TestBrowserTapStampOnlyNegativeLeads(t *testing.T) {
	leads := make([]float64, 30)
	for i := range leads {
		leads[i] = -0.01
	}
	times := runStampHarness(t, leads, 0)
	checkSteps(t, times)
	if want := 1000.0; math.Abs(times[0]-want) > 0.5 {
		t.Errorf("first chunk stamped %.1f ms, want %.1f", times[0], want)
	}
}
