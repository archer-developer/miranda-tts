package pcmtrim

import (
	"encoding/binary"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// samples encodes values as 16-bit little-endian PCM.
func samples(values ...int16) []byte {
	out := make([]byte, len(values)*bytesPerSample)
	for i, v := range values {
		binary.LittleEndian.PutUint16(out[i*bytesPerSample:], uint16(v))
	}
	return out
}

// repeat returns n samples of value v.
func repeat(v int16, n int) []byte {
	values := make([]int16, n)
	for i := range values {
		values[i] = v
	}
	return samples(values...)
}

func concat(parts ...[]byte) []byte {
	var out []byte
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

const samplesPerMS = 24

func TestTail_CutsQuietNoiseAfterSpeechToFadedRemainder(t *testing.T) {
	speech := repeat(10000, 100*samplesPerMS)
	noise := repeat(40, 300*samplesPerMS) // Gemini's typical tail level

	out := Tail(concat(speech, noise))

	require.Len(t, out, len(speech)+tailKeepBytes)
	assert.Equal(t, speech, out[:len(speech)], "speech is untouched")
	last := int16(binary.LittleEndian.Uint16(out[len(out)-bytesPerSample:]))
	assert.Equal(t, int16(0), last, "the kept tail fades to zero")
}

func TestTail_KeepsShortTailWhole(t *testing.T) {
	speech := repeat(10000, 10)
	noise := repeat(40, 5)

	out := Tail(concat(speech, noise))

	assert.Len(t, out, len(speech)+len(noise))
}

func TestTail_KeepsQuietPauseBetweenWords(t *testing.T) {
	pause := repeat(20, 400*samplesPerMS)
	in := concat(repeat(10000, 100), pause, repeat(-10000, 100))

	assert.Equal(t, in, Tail(append([]byte(nil), in...)))
}

func TestTail_NegativeSamplesCountAsLoud(t *testing.T) {
	in := samples(0, -5000)

	assert.Equal(t, samples(0, -5000), Tail(in))
}

func TestTail_AllQuietClipShrinksToFadeWindow(t *testing.T) {
	out := Tail(repeat(30, 1000*samplesPerMS))

	assert.Len(t, out, tailKeepBytes)
}

func TestTrimmer_EmitsSpeechImmediatelyAndHoldsOnlyQuietRun(t *testing.T) {
	var tr Trimmer

	got := tr.Write(concat(repeat(10000, 4), repeat(10, 3)))
	assert.Equal(t, repeat(10000, 4), got, "speech is not delayed")

	got = tr.Write(repeat(10, 2))
	assert.Empty(t, got, "a quiet piece is held back")

	got = tr.Write(repeat(10000, 1))
	assert.Equal(t, concat(repeat(10, 5), repeat(10000, 1)), got, "the pause is released once speech resumes")
}

func TestTrimmer_HandlesSamplesSplitAcrossPieces(t *testing.T) {
	var tr Trimmer
	loud := samples(10000)

	assert.Empty(t, tr.Write(loud[:1]))
	assert.Equal(t, loud, tr.Write(loud[1:]))
}

func TestTrimmer_FlushDropsTrailingOddByte(t *testing.T) {
	var tr Trimmer
	tr.Write(concat(samples(10000), samples(10), []byte{1}))

	assert.Equal(t, samples(0), tr.Flush(), "one quiet sample fades to zero; the half sample is dropped")
}

func TestTrimmer_EarlierOutputSurvivesLaterWrites(t *testing.T) {
	var tr Trimmer
	first := tr.Write(concat(repeat(10000, 2), repeat(10, 2)))
	want := append([]byte(nil), first...)

	tr.Write(repeat(-10000, 50))

	assert.Equal(t, want, first)
}
