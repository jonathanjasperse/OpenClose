package coding

import "testing"

// What an action in a plugin's window changed is put plainly.
func TestChangedValuesAreDescribed(t *testing.T) {
	before := []string{"Threshold\t0.0", "Out Ceiling\t0.0", "Wet\t100"}
	for _, c := range []struct {
		after []string
		want  string
	}{
		{[]string{"Threshold\t-12.1", "Out Ceiling\t0.0", "Wet\t100"}, " The plugin's parameters changed: Threshold 0.0 → -12.1."},
		{[]string{"Threshold\t-12.1", "Out Ceiling\t-3.0", "Wet\t100"}, " The plugin's parameters changed: Threshold 0.0 → -12.1, Out Ceiling 0.0 → -3.0."},
		{before, " None of the plugin's parameters changed."},
		{nil, ""},
		{[]string{"Threshold\t0.0"}, ""},
	} {
		if got := changedValues(before, c.after); got != c.want {
			t.Errorf("%q: got %q, want %q", c.after, got, c.want)
		}
	}
	var many, moved []string
	for i := 0; i < 10; i++ {
		many = append(many, "P\t0")
		moved = append(moved, "P\t1")
	}
	if got := changedValues(many, moved); got != " The plugin's parameters changed: P 0 → 1, P 0 → 1, P 0 → 1, P 0 → 1, P 0 → 1, P 0 → 1, P 0 → 1, P 0 → 1, and 2 more." {
		t.Error(got)
	}
}
