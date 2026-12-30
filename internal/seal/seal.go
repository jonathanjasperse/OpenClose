// Package seal keeps small secrets, like the Gmail app password and the key of
// the phone's connection, so that only this user on this computer can read
// them. Windows encrypts them and the caller stores what comes back; a Mac
// keeps them in the Keychain and there is nothing to store.
//
// kind says what the secret is, and is what the Mac's Keychain shows. name says
// which one: opening needs the same name, so a sealed secret can't be moved to
// another one. None of the three may hold a quote, a backslash or a new line,
// because the Mac's security program reads them from one line.
package seal

import (
	"errors"
	"strings"
)

const (
	Gmail  = "OpenClose Gmail"
	Phone  = "OpenClose phone"
	Remote = "OpenClose AI service" // the key of an online service or the user's own server
)

func Seal(kind, name, secret string) ([]byte, error) {
	if secret == "" || strings.ContainsAny(kind+name+secret, "\"\\\r\n") {
		return nil, errors.New("this can't be sealed")
	}
	return seal(kind, name, secret)
}

func Open(kind, name string, sealed []byte) (string, error) {
	secret, err := open(kind, name, sealed)
	if err == nil && secret == "" {
		err = errors.New("nothing stored")
	}
	return secret, err
}

// Forget removes what the Mac's Keychain holds. Elsewhere the caller's file is
// all there is.
func Forget(kind, name string) { forget(kind, name) }
