package gifstream

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"testing"
)

func TestEncodeWritesBeforeRequestingNextFrame(t *testing.T) {
	var output bytes.Buffer
	previous := 0
	palette := color.Palette{color.Black, color.White}
	err := Encode(&output, image.Pt(2, 2), 3, func(i int) (*image.Paletted, error) {
		if i > 0 && output.Len() <= previous {
			t.Fatal("encoder retained the previous frame instead of writing it")
		}
		previous = output.Len()
		frame := image.NewPaletted(image.Rect(0, 0, 2, 2), palette)
		frame.SetColorIndex(i%2, i/2, 1)
		return frame, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := gif.DecodeAll(bytes.NewReader(output.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if len(decoded.Image) != 3 || decoded.LoopCount != -1 {
		t.Fatal("wrong frame count or looping")
	}
	for i, frame := range decoded.Image {
		if decoded.Delay[i] != 100 || frame.ColorIndexAt(i%2, i/2) != 1 {
			t.Fatalf("frame %d lost pixels or timing", i)
		}
	}
}

type failedWriter struct{ err error }

func (w failedWriter) Write([]byte) (int, error) { return 0, w.err }

func TestEncodeStopsOnErrors(t *testing.T) {
	sentinel := errors.New("stopped")
	calls := 0
	frame := image.NewPaletted(image.Rect(0, 0, 2, 2), color.Palette{color.Black, color.White})
	err := Encode(failedWriter{sentinel}, image.Pt(2, 2), 3, func(int) (*image.Paletted, error) {
		calls++
		return frame, nil
	})
	if !errors.Is(err, sentinel) || calls != 1 {
		t.Fatalf("output error: %v, rendered %d frames", err, calls)
	}
	calls = 0
	var output bytes.Buffer
	err = Encode(&output, image.Pt(2, 2), 3, func(i int) (*image.Paletted, error) {
		calls++
		if i == 1 {
			return nil, sentinel
		}
		return frame, nil
	})
	if !errors.Is(err, sentinel) || calls != 2 {
		t.Fatalf("render error: %v, rendered %d frames", err, calls)
	}
}
