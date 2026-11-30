package pace

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestSleepStopsWhenCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	for _, d := range []time.Duration{0, time.Hour} {
		if err := Sleep(ctx, d); !errors.Is(err, context.Canceled) {
			t.Errorf("Sleep(%v) = %v, want context.Canceled", d, err)
		}
	}
}

func TestPacerSpacesCalls(t *testing.T) {
	p := Pacer{Interval: 30 * time.Millisecond}

	start := time.Now()
	for range 3 {
		if err := p.Wait(t.Context()); err != nil {
			t.Fatal(err)
		}
	}

	// The first call does not wait, the next two wait an interval each.
	if elapsed := time.Since(start); elapsed < 60*time.Millisecond {
		t.Errorf("three calls took %v, want at least 60ms", elapsed)
	}
}

func TestPacerWithoutInterval(t *testing.T) {
	p := Pacer{Interval: -1}

	start := time.Now()
	for range 3 {
		if err := p.Wait(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if elapsed := time.Since(start); elapsed > 20*time.Millisecond {
		t.Errorf("three calls took %v, want no waiting", elapsed)
	}
}
