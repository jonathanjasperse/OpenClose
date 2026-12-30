//go:build darwin

package seal

import (
	"errors"
	"os/exec"
	"strings"
)

// The Mac's Keychain keeps it, through the security program that comes with
// macOS. The secret goes in on its input, where other programs can't see it.

func seal(kind, name, secret string) ([]byte, error) {
	cmd := exec.Command("/usr/bin/security", "-i")
	cmd.Stdin = strings.NewReader(`add-generic-password -U -a "` + name + `" -s "` + kind + `" -w "` + secret + "\"\n")
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	// -i hides whether the command itself worked.
	if kept, err := open(kind, name, nil); err != nil || kept != secret {
		return nil, errors.New("the Keychain didn't keep it")
	}
	return nil, nil
}

func open(kind, name string, _ []byte) (string, error) {
	out, err := exec.Command("/usr/bin/security", "find-generic-password", "-a", name, "-s", kind, "-w").Output()
	return strings.TrimSpace(string(out)), err
}

func forget(kind, name string) {
	_ = exec.Command("/usr/bin/security", "delete-generic-password", "-a", name, "-s", kind).Run()
}
