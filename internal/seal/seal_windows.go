//go:build windows

package seal

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows encrypts it with a key that only this user account has.

func blob(b []byte) *windows.DataBlob {
	return &windows.DataBlob{Size: uint32(len(b)), Data: unsafe.SliceData(b)}
}

func taken(d windows.DataBlob) []byte {
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(d.Data)))
	return append([]byte{}, unsafe.Slice(d.Data, d.Size)...)
}

func seal(_, name, secret string) ([]byte, error) {
	var out windows.DataBlob
	// The name is mixed in, so the file can't be changed to another one.
	err := windows.CryptProtectData(blob([]byte(secret)), nil, blob([]byte(name)), 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	if err != nil {
		return nil, err
	}
	return taken(out), nil
}

func open(_, name string, sealed []byte) (string, error) {
	if len(sealed) == 0 {
		return "", errors.New("nothing stored")
	}
	var out windows.DataBlob
	err := windows.CryptUnprotectData(blob(sealed), nil, blob([]byte(name)), 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	if err != nil {
		return "", err
	}
	return string(taken(out)), nil
}

func forget(string, string) {}
