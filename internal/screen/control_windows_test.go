//go:build windows

package screen

import (
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestInputIsLaidOutForWindows(t *testing.T) {
	if s := unsafe.Sizeof(input{}); s != 40 {
		t.Fatal("INPUT is 40 bytes, not", s)
	}
	if unsafe.Sizeof(mouseInput{}) > 32 || unsafe.Sizeof(keyInput{}) > 32 {
		t.Fatal("too big for INPUT")
	}
}

// Windows turns the place back into a pixel by rounding down. It has to be
// the one that was touched, also on a display left of or above the main one.
func TestSpotsLandOnTheirPixel(t *testing.T) {
	all := rect{-1920, -300, 3840, 2160}
	for _, box := range []rect{{0, 0, 3840, 2160}, {-1920, -300, 0, 780}} {
		for i := 0.0; i <= 1; i += 1.0 / 977 {
			px, py, nx, ny := spot(box, all, i, 1-i)
			if px < box.Left || px >= box.Right || py < box.Top || py >= box.Bottom {
				t.Fatal("off the display", px, py)
			}
			x := int32(int64(nx)*int64(all.Right-all.Left)>>16) + all.Left
			y := int32(int64(ny)*int64(all.Bottom-all.Top)>>16) + all.Top
			if x != px || y != py || nx > 65535 || ny > 65535 {
				t.Fatal(px, py, "became", x, y)
			}
		}
	}
}

func events(in []input) (out []keyInput) {
	for _, i := range in {
		out = append(out, *(*keyInput)(unsafe.Pointer(&i.Data)))
	}
	return
}

func TestTyping(t *testing.T) {
	got := events(typed("é\n\x07😀"))
	want := []keyInput{{Scan: 0xE9, Flags: 4}, {Scan: 0xE9, Flags: 6}, {Key: 13}, {Key: 13, Flags: 2},
		{Scan: 0xD83D, Flags: 4}, {Scan: 0xD83D, Flags: 6}, {Scan: 0xDE00, Flags: 4}, {Scan: 0xDE00, Flags: 6}}
	if len(got) != len(want) {
		t.Fatal(got)
	}
	for i := range want {
		if got[i].Key != want[i].Key || got[i].Flags != want[i].Flags || want[i].Key == 0 && got[i].Scan != want[i].Scan {
			t.Fatal(i, got[i], want[i])
		}
	}
	in, err := pressed("ArrowLeft", []string{"Control", "Shift"})
	k := events(in)
	if err != nil || len(k) != 6 || k[0].Key != 0x11 || k[2].Key != 0x25 || k[2].Flags != extended || k[5].Key != 0x11 || k[5].Flags != keyUp {
		t.Fatal(k, err)
	}
	for _, bad := range []string{"Power", "😀"} {
		if _, err := pressed(bad, nil); err != errKey {
			t.Error(bad, err)
		}
	}
	if _, err := pressed("a", []string{"Hyper"}); err != errKey {
		t.Error(err)
	}
}

func TestOwnWindowsAreNotAbove(t *testing.T) {
	if r := rights(windows.GetCurrentProcessToken()); r < 0x1000 {
		t.Fatalf("integrity %#x", r)
	}
	if above(0) {
		t.Fatal("no window")
	}
}
