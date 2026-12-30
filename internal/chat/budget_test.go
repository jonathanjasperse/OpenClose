package chat

import "testing"

// A long conversation doesn't make a slow computer read for a quarter of an
// hour before it answers.
func TestReadingFollowsTheComputersSpeed(t *testing.T) {
	for _, c := range []struct {
		tps         float64
		nCtx        int
		file, notes int
	}{
		{0, 32768, 14745, 18022}, // not measured yet
		{60, 32768, 14700, 9000}, // a processor
		{60, 131072, 14700, 9000},
		{60, 8192, 3686, 4505},
		{10, 131072, 14700, 4000},
		{300, 131072, 54000, 45000},
		{4500, 131072, 58982, 72089}, // a graphics card
	} {
		s := &brain{speeds: &speeds{of: map[string]float64{"": c.tps}}}
		if f, n := s.fileBudget(c.nCtx), s.notesBudget(c.nCtx); f != c.file || n != c.notes {
			t.Errorf("%v tokens a second, %d: files %d, want %d; notes %d, want %d", c.tps, c.nCtx, f, c.file, n, c.notes)
		}
	}
}
