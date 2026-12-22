//go:build windows

package hardware

import (
	"encoding/binary"
	"testing"
)

// core is one entry of Windows' list of processor cores, graded by speed.
func core(grade byte) []byte {
	b := make([]byte, 48)
	binary.LittleEndian.PutUint32(b[4:], uint32(len(b)))
	b[9] = grade
	return b
}

func TestCoresInCountsTheFastKind(t *testing.T) {
	var same, mixed []byte
	for range 12 {
		same = append(same, core(0)...)
	}
	for range 8 { // slow cores can come first or last
		mixed = append(mixed, core(0)...)
	}
	for range 6 {
		mixed = append(mixed, core(1)...)
	}
	for _, c := range []struct {
		name        string
		list        []byte
		cores, fast int
	}{
		{"one kind", same, 12, 12},
		{"6 fast and 8 slow", mixed, 14, 6},
		{"nothing", nil, 0, 0},
		{"cut short", same[:60], 1, 1},
		{"an entry with no length", make([]byte, 48), 0, 0},
	} {
		if cores, fast := coresIn(c.list); cores != c.cores || fast != c.fast {
			t.Errorf("%s: got %d cores, %d fast; want %d and %d", c.name, cores, fast, c.cores, c.fast)
		}
	}
}

func TestProcessorCoresAgreesWithThisComputer(t *testing.T) {
	cores, fast := processorCores()
	if cores <= 0 || fast <= 0 || fast > cores {
		t.Fatalf("got %d cores, %d fast", cores, fast)
	}
	if slow := physicalCores(); slow > 0 && slow != cores {
		t.Errorf("counted %d cores, but Windows' own tools say %d", cores, slow)
	}
	t.Logf("%d cores, %d of them fast", cores, fast)
}
