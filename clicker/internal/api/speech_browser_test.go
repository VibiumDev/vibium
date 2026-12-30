package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"github.com/vibium/clicker/internal/speech"
)

// newTestCapture makes a page capture whose clock starts at now, and the
// clock the capture reads chunks' arrival from, at 0 ms. With flush, the
// page's clock is put 10 s ahead so the quiet path passes all audio on at
// once; without it, only arriving chunks move the stream.
func newTestCapture(s *Speech, now float64, flush bool) (*browserCapture, *float64) {
	wall := new(float64)
	c := newBrowserCapture(&browserAudio{s: s}, now, func() float64 { return *wall })
	if flush {
		c.offset += 10000
	}
	s.setPageSink(c)
	return c, wall
}

// sendPageChunk sends a chunk the way the top frame's page script does.
func sendPageChunk(t *testing.T, s *Speech, at float64, tap int, value int16, n int) {
	t.Helper()
	sendFrameChunk(t, s, "realm-top", at, tap, value, n)
}

// sendFrameChunk sends a chunk the way a frame's page script does.
func sendFrameChunk(t *testing.T, s *Speech, realm string, at float64, tap int, value int16, n int) {
	t.Helper()
	pcm := make([]byte, 2*n)
	for i := 0; i < n; i++ {
		pcm[2*i], pcm[2*i+1] = byte(uint16(value)), byte(uint16(value)>>8)
	}
	num := func(v float64) map[string]any { return map[string]any{"type": "number", "value": v} }
	msg, _ := json.Marshal(map[string]any{
		"method": "script.message",
		"params": map[string]any{
			"channel": browserAudioChannel,
			"source":  map[string]any{"realm": realm, "context": "ctx-1"},
			"data": map[string]any{"type": "object", "value": [][]any{
				{"time", num(at)},
				{"data", map[string]any{"type": "string", "value": base64.StdEncoding.EncodeToString(pcm)}},
				{"tap", num(float64(tap))},
			}},
		},
	})
	if !s.pageAudioEvent(string(msg)) {
		t.Fatal("event not taken as page audio")
	}
}

// readStream reads the capture as the engine does, one chunk after the
// other, until it holds ms of audio from the first chunk's time.
func readStream(t *testing.T, c *browserCapture, ms float64) []int16 {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	var start float64
	var out []int16
	for float64(len(out))*1000/speech.Rate < ms {
		chunk, err := c.Next(ctx)
		if err != nil {
			t.Fatalf("Next: %v after %.0f ms of audio", err, float64(len(out))*1000/speech.Rate)
		}
		if out == nil {
			start = chunk.Time
			out = []int16{}
		}
		out = append(out, chunk.Samples...)
	}
	if start != 1000 {
		t.Fatalf("stream starts at %.1f, want 1000", start)
	}
	return out
}

// expectRange checks every sample from ms a to ms b of the stream.
func expectRange(t *testing.T, out []int16, a, b float64, want int16) {
	t.Helper()
	bad, first := 0, -1
	for i := int(a * speech.Rate / 1000); i < int(b*speech.Rate/1000); i++ {
		if out[i] != want {
			if first < 0 {
				first = i
			}
			bad++
		}
	}
	if bad > 0 {
		t.Errorf("%.0f-%.0f ms: %d samples not %d, first at %.1f ms is %d", a, b, bad, want, float64(first)*1000/speech.Rate, out[first])
	}
}

// Two audio contexts play at once. Each tap sends a chunk per 100 ms; the
// second tap's chunks start 5 ms later. The stream holds their sum.
func TestBrowserCaptureMixesTaps(t *testing.T) {
	s := NewSpeech()
	c, _ := newTestCapture(s, 1000, true)
	for k := 0; k < 5; k++ {
		sendPageChunk(t, s, 1000+100*float64(k), 1, 300, 1600)
		sendPageChunk(t, s, 1005+100*float64(k), 2, 1000, 1600)
	}
	out := readStream(t, c, 600)
	expectRange(t, out, 0, 5, 300)
	expectRange(t, out, 5, 500, 1300)
	expectRange(t, out, 500, 505, 1000)
}

// One context: chunks with a few ms of jitter come out end to end,
// unchanged.
func TestBrowserCaptureSingleTapUnchanged(t *testing.T) {
	s := NewSpeech()
	c, _ := newTestCapture(s, 1000, true)
	jitter := []float64{0, 2, -3, 1, 0}
	for k, j := range jitter {
		sendPageChunk(t, s, 1000+100*float64(k)+j, 1, int16(100*(k+1)), 1600)
	}
	out := readStream(t, c, 500)
	for k := range jitter {
		expectRange(t, out, 100*float64(k), 100*float64(k+1), int16(100*(k+1)))
	}
}

// One context: once no other tap can still be starting, its audio is
// passed on without waiting for the quiet path.
func TestBrowserCaptureSingleTapFlowsAfterStart(t *testing.T) {
	s := NewSpeech()
	c, wall := newTestCapture(s, 1000, false)
	for k := 0; k < 20; k++ {
		*wall = 100 * float64(k)
		sendPageChunk(t, s, 1000+100*float64(k), 1, 300, 1600)
	}
	out := readStream(t, c, 2000)
	expectRange(t, out, 0, 2000, 300)
}

// A context at a low sample rate sends several chunks at once, and is
// read before the other tap. The other tap's chunks for those times are
// still mixed in.
func TestBrowserCaptureTapAhead(t *testing.T) {
	s := NewSpeech()
	c, wall := newTestCapture(s, 1000, false)
	for g := 0; g < 10; g++ {
		*wall = 400 * float64(g)
		for _, tap := range []int{1, 2} {
			for k := 4 * g; k < 4*g+4; k++ {
				sendPageChunk(t, s, 1000+100*float64(k), tap, int16(300+700*(tap-1)), 1600)
			}
		}
	}
	out := readStream(t, c, 4000)
	expectRange(t, out, 0, 4000, 1300)
	if n := len(c.chunks); n > 0 {
		t.Errorf("%d chunks not read", n)
	}
}

// A slow tap sends a burst of chunks every 1.3 s, stamped up to 2.6 s
// ahead of a fast tap's. The fast tap is not taken to have stopped.
func TestBrowserCaptureSlowTapDoesNotSilenceOthers(t *testing.T) {
	s := NewSpeech()
	c, wall := newTestCapture(s, 1000, false)
	for k := 0; k < 39; k++ {
		*wall = 100 * float64(k)
		switch {
		case k == 0:
			for j := 0; j < 26; j++ {
				sendPageChunk(t, s, 1000+100*float64(j), 1, 300, 1600)
			}
		case k%13 == 0:
			for j := k + 13; j < k+26; j++ {
				sendPageChunk(t, s, 1000+100*float64(j), 1, 300, 1600)
			}
		}
		sendPageChunk(t, s, 1000+100*float64(k), 2, 1000, 1600)
	}
	out := readStream(t, c, 3900)
	expectRange(t, out, 0, 3900, 1300)
}

// A slow tap sends a burst of chunks every 1.3 s, starting where its
// last one ended, while a fast tap runs ahead. The slow tap is still
// waited for between bursts.
func TestBrowserCaptureSlowTapStaysLive(t *testing.T) {
	s := NewSpeech()
	c, wall := newTestCapture(s, 1000, false)
	for k := 0; k < 40; k++ {
		*wall = 100 * float64(k)
		if k%13 == 0 {
			for j := k; j < k+13; j++ {
				sendPageChunk(t, s, 1000+100*float64(j), 1, 300, 1600)
			}
		}
		sendPageChunk(t, s, 1200+100*float64(k), 2, 1000, 1600)
	}
	out := readStream(t, c, 3800)
	expectRange(t, out, 0, 200, 300)
	expectRange(t, out, 200, 3800, 1300)
}

// Tap ids count from 1 in each frame. Two frames' first taps are two taps.
func TestBrowserCaptureFramesShareTapIDs(t *testing.T) {
	s := NewSpeech()
	c, _ := newTestCapture(s, 1000, true)
	for k := 0; k < 5; k++ {
		sendFrameChunk(t, s, "realm-top", 1000+100*float64(k), 1, 300, 1600)
		sendFrameChunk(t, s, "realm-frame", 1020+100*float64(k), 1, 1000, 1600)
	}
	out := readStream(t, c, 600)
	expectRange(t, out, 0, 20, 300)
	expectRange(t, out, 20, 500, 1300)
	expectRange(t, out, 500, 520, 1000)
}

// A tap whose clock jumps back gives up the overlap with its own audio
// instead of adding to it, all of it when the chunk is wholly behind.
func TestBrowserCaptureTapNeverOverlapsItself(t *testing.T) {
	s := NewSpeech()
	c, _ := newTestCapture(s, 1000, true)
	sendPageChunk(t, s, 1000, 1, 100, 1600)
	sendPageChunk(t, s, 1100, 1, 200, 1600)
	sendPageChunk(t, s, 1160, 1, 400, 1600) // 40 ms back
	sendPageChunk(t, s, 1000, 1, 999, 1600) // 260 ms back
	out := readStream(t, c, 400)
	expectRange(t, out, 0, 100, 100)
	expectRange(t, out, 100, 200, 200)
	expectRange(t, out, 200, 260, 400)
	expectRange(t, out, 260, 400, 0)
}

// Loud taps add up past the 16-bit range and are clipped, not wrapped.
func TestBrowserCaptureClipsTheMix(t *testing.T) {
	s := NewSpeech()
	c, _ := newTestCapture(s, 1000, true)
	sendPageChunk(t, s, 1000, 1, 30000, 1600)
	sendPageChunk(t, s, 1000, 2, 10000, 1600)
	sendPageChunk(t, s, 1100, 1, -30000, 1600)
	sendPageChunk(t, s, 1100, 2, -10000, 1600)
	out := readStream(t, c, 200)
	expectRange(t, out, 0, 100, 32767)
	expectRange(t, out, 100, 200, -32768)
}

// A context that stops sending holds the stream back only until it has
// sent nothing for browserTapIdle.
func TestBrowserCaptureIdleTap(t *testing.T) {
	s := NewSpeech()
	c, wall := newTestCapture(s, 1000, false)
	sendPageChunk(t, s, 1000, 2, 1000, 1600)
	for k := 0; k < 20; k++ {
		*wall = 100 * float64(k)
		sendPageChunk(t, s, 1000+100*float64(k), 1, 300, 1600)
	}
	out := readStream(t, c, 1900)
	expectRange(t, out, 0, 100, 1300)
	expectRange(t, out, 100, 1900, 300)
}

// A tap whose clock jumps back by more than its last chunk sends audio
// that is dropped, and it stops holding the others back once it has sent
// nothing new for browserTapIdle.
func TestBrowserCaptureTapJumpsBack(t *testing.T) {
	s := NewSpeech()
	c, wall := newTestCapture(s, 1000, false)
	for k := 0; k < 40; k++ {
		*wall = 100 * float64(k)
		at := 1000 + 100*float64(k)
		if k >= 10 {
			sendPageChunk(t, s, at-4000, 1, 300, 1600)
		} else {
			sendPageChunk(t, s, at, 1, 300, 1600)
		}
		sendPageChunk(t, s, at, 2, 1000, 1600)
	}
	out := readStream(t, c, 3900)
	expectRange(t, out, 0, 1000, 1300)
	expectRange(t, out, 1000, 3900, 1000)
}

// A context that starts after the stream passed its first chunk's time,
// as one stamped two buffers behind another does, is not lost: its audio
// starts where the stream is.
func TestBrowserCaptureLateTapStartsAtTheStream(t *testing.T) {
	s := NewSpeech()
	c, wall := newTestCapture(s, 1000, false)
	for k := 0; k < 30; k++ {
		*wall = 100 * float64(k)
		sendPageChunk(t, s, 1000+100*float64(k), 1, 300, 1600)
		if k >= 20 {
			sendPageChunk(t, s, 1000+100*float64(k)-330, 2, 1000, 1600)
		}
	}
	out := readStream(t, c, 2900)
	expectRange(t, out, 0, 2100, 300)
	expectRange(t, out, 2100, 2900, 1300)
}

// A context that pauses longer than browserTapIdle and then sends a chunk
// stamped before the pause comes back at its own times.
func TestBrowserCaptureTapResumesAtItsTimes(t *testing.T) {
	s := NewSpeech()
	c, wall := newTestCapture(s, 1000, false)
	for k := 0; k < 40; k++ {
		*wall = 100 * float64(k)
		at := 1000 + 100*float64(k)
		switch {
		case k < 10:
			sendPageChunk(t, s, at, 1, 300, 1600)
		case k == 30:
			sendPageChunk(t, s, 3200, 1, 300, 1600) // stamped behind the stream
		case k > 30:
			sendPageChunk(t, s, at, 1, 300, 1600)
		}
		sendPageChunk(t, s, at, 2, 1000, 1600)
	}
	out := readStream(t, c, 3900)
	expectRange(t, out, 0, 1000, 1300)
	expectRange(t, out, 1000, 3100, 1000)
	expectRange(t, out, 3100, 3900, 1300)
}

// One context: a first chunk stamped before the capture opened is cut at
// the start, not moved.
func TestBrowserCaptureFirstChunkBeforeOpenIsCut(t *testing.T) {
	s := NewSpeech()
	c, wall := newTestCapture(s, 1000, false)
	for k := 0; k < 20; k++ {
		*wall = 100 * float64(k)
		sendPageChunk(t, s, 960+100*float64(k), 1, int16(100*(k+1)), 1600)
	}
	out := readStream(t, c, 1900)
	expectRange(t, out, 0, 60, 100)
	expectRange(t, out, 60, 160, 200)
}

// A context that starts ahead of the stream keeps its times.
func TestBrowserCaptureTapAheadOfTheStreamKeepsItsTimes(t *testing.T) {
	s := NewSpeech()
	c, wall := newTestCapture(s, 1000, false)
	for k := 0; k < 30; k++ {
		*wall = 100 * float64(k)
		sendPageChunk(t, s, 1000+100*float64(k), 1, 300, 1600)
		if k >= 20 {
			sendPageChunk(t, s, 1300+100*float64(k), 2, 1000, 1600)
		}
	}
	out := readStream(t, c, 2900)
	expectRange(t, out, 0, 2300, 300)
	expectRange(t, out, 2300, 2900, 1300)
}

// A context first heard more than browserTapShift late is not moved, so
// while another context keeps the stream ahead of it, all of its audio is
// dropped, as before.
func TestBrowserCaptureVeryLateTapKeepsItsTimes(t *testing.T) {
	s := NewSpeech()
	c, wall := newTestCapture(s, 1000, false)
	for k := 0; k < 40; k++ {
		*wall = 100 * float64(k)
		sendPageChunk(t, s, 1000+100*float64(k), 1, 300, 1600)
		if k >= 20 {
			sendPageChunk(t, s, 1000+100*float64(k)-1500, 2, 1000, 1600)
		}
	}
	out := readStream(t, c, 3900)
	expectRange(t, out, 0, 3900, 300)
}

// With no tap left to wait for, the mix is passed on as it stands.
func TestBrowserCaptureSentWithNoTapAhead(t *testing.T) {
	c, _ := newTestCapture(NewSpeech(), 1000, false)
	c.next = 1500
	c.taps = map[pageTap]tapEnd{{"realm-top", 1}: {end: 1100, seen: 2000}}
	if got := c.sent(2000); got != 1500 {
		t.Fatalf("sent = %v, want 1500", got)
	}
}
