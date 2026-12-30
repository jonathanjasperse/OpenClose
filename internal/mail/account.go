package mail

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"openclose/internal/paths"
	"openclose/internal/seal"
)

// account is what is kept on disk. The app password is never in it as it is:
// Windows encrypts it for this user, and on a Mac it is in the Keychain.
type account struct {
	Address string `json:"address"`
	Sealed  []byte `json:"sealed,omitempty"`
}

// In the chats folder, so Delete my data removes it with the chats. The
// Keychain needs Disconnect as well.
func file() string { return filepath.Join(paths.ChatsDir(), "gmail.json") }

func read() (account, bool) {
	var a account
	b, err := os.ReadFile(file())
	return a, err == nil && json.Unmarshal(b, &a) == nil && a.Address != ""
}

// Connected is the address mail is sent from, or "".
func Connected() string {
	a, _ := read()
	return a.Address
}

var errKeep = errors.New("The app password couldn't be stored safely on this computer, so Gmail isn't connected. Try again.")

func save(address, password string) error {
	sealed, err := seal.Seal(seal.Gmail, address, password)
	if err != nil {
		return errKeep
	}
	b, err := json.Marshal(account{address, sealed})
	if err == nil {
		err = os.WriteFile(file(), b, 0o600)
	}
	if err != nil {
		seal.Forget(seal.Gmail, address)
		return errKeep
	}
	return nil
}

func load() (address, password string, err error) {
	a, ok := read()
	if !ok {
		return "", "", NotConnected
	}
	if password, err = seal.Open(seal.Gmail, a.Address, a.Sealed); err != nil {
		return "", "", errors.New("Your Gmail app password can't be read any more. Connect Gmail again in Settings, under Agent.")
	}
	return a.Address, password, nil
}

// Disconnect forgets the address and the app password.
func Disconnect() error {
	if a, ok := read(); ok {
		seal.Forget(seal.Gmail, a.Address)
	}
	if err := os.Remove(file()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return errors.New("Couldn't forget your Gmail. Close any program using OpenClose's files and try again.")
	}
	return nil
}
