// Package pcmtrim removes the quiet tail Gemini leaves after the last word.
//
// Every Gemini clip ends with roughly 250–300 ms of very low-level noise
// (RMS around 10–40 out of 32767, i.e. −60…−70 dBFS) rather than digital
// silence. A desktop player renders that as nothing, but the Yandex Station
// boosts quiet passages enough to turn it into an audible hiss at the end of
// every utterance. Cutting the clip shortly after the last loud sample, with
// a short fade so the cut itself does not click, removes it.
//
// Input is 16-bit signed little-endian mono PCM (see internal/audiocache).
package pcmtrim

import (
	"encoding/binary"

	"github.com/archer-developer/miranda-tts/internal/audiocache"
)

const (
	// loudThreshold is the absolute sample value that counts as speech.
	// Gemini's tail noise peaks well below it (~−50 dBFS at most); decaying
	// speech crosses it until its last few milliseconds, which the fade
	// window below covers.
	loudThreshold = 400 // ≈ −38 dBFS

	// tailKeepMS is how much audio is kept after the last loud sample, faded
	// linearly to zero, so soft word endings are not clipped and the cut does
	// not click.
	tailKeepMS = 50

	bytesPerSample = audiocache.PCMBitsPerSample / 8
	tailKeepBytes  = audiocache.PCMSampleRate * tailKeepMS / 1000 * bytesPerSample
)

// Trimmer trims the quiet tail of a PCM stream without delaying speech: Write
// returns everything up to the most recent loud sample immediately and holds
// back only the quiet run after it. If more speech follows, that run (a pause
// between words) is released with it; if the stream ends instead, Flush
// returns just a short faded remainder of it.
//
// The zero value is ready to use. A Trimmer is not safe for concurrent use.
type Trimmer struct {
	// pending is the audio after the last loud sample seen so far, including
	// a trailing odd byte when a piece split a sample in two.
	pending []byte
}

// Write feeds p and returns the bytes that can be played now. The returned
// slice is only valid until the next call.
func (t *Trimmer) Write(p []byte) []byte {
	t.pending = append(t.pending, p...)
	end := lastLoudEnd(t.pending)
	if end == 0 {
		return nil
	}
	out := t.pending[:end:end]
	// Copy the held-back rest so the next append cannot overwrite out.
	t.pending = append([]byte(nil), t.pending[end:]...)
	return out
}

// Flush ends the stream and returns what is kept of the held-back quiet run:
// at most tailKeepMS of it, faded to zero, whole samples only.
func (t *Trimmer) Flush() []byte {
	n := min(len(t.pending), tailKeepBytes)
	n -= n % bytesPerSample
	out := t.pending[:n]
	t.pending = nil
	fadeOut(out)
	return out
}

// Tail trims a complete clip in one go; it is Write followed by Flush.
func Tail(pcm []byte) []byte {
	var t Trimmer
	head := t.Write(pcm)
	return append(head, t.Flush()...)
}

// lastLoudEnd returns the byte offset just past the last loud sample in pcm,
// or 0 if there is none. Only whole samples are inspected.
func lastLoudEnd(pcm []byte) int {
	for i := len(pcm) - len(pcm)%bytesPerSample - bytesPerSample; i >= 0; i -= bytesPerSample {
		v := int16(binary.LittleEndian.Uint16(pcm[i:]))
		if v > loudThreshold || v < -loudThreshold {
			return i + bytesPerSample
		}
	}
	return 0
}

// fadeOut scales pcm in place by a linear ramp from 1 down to 0.
func fadeOut(pcm []byte) {
	samples := len(pcm) / bytesPerSample
	for i := range samples {
		v := int16(binary.LittleEndian.Uint16(pcm[i*bytesPerSample:]))
		v = int16(int(v) * (samples - 1 - i) / samples)
		binary.LittleEndian.PutUint16(pcm[i*bytesPerSample:], uint16(v))
	}
}
