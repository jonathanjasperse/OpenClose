package seal

import (
	"bytes"
	"runtime"
	"testing"
)

func TestSeal(t *testing.T) {
	const kind, name, secret = "OpenClose test", "openclose-test-entry", "MHcCAQEEIFtest+/made-up=="
	t.Cleanup(func() { Forget(kind, name) })
	kept, err := Seal(kind, name, secret)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := Open(kind, name, kept); err != nil || got != secret {
		t.Fatalf("got %q, %v", got, err)
	}
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		if bytes.Contains(kept, []byte(secret)) {
			t.Fatal("the secret can be read in what is stored")
		}
		if _, err := Open(kind, name+"2", kept); err == nil {
			t.Fatal("opened under another name")
		}
	}
	for _, bad := range []string{"", "a\"b", "a\nb", `a\b`} {
		if _, err := Seal(kind, name, bad); err == nil {
			t.Fatalf("sealed %q", bad)
		}
	}
}
