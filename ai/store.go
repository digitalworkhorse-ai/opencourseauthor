package ai

import (
	"errors"
	"strconv"

	"github.com/zalando/go-keyring"
)

// Store keeps secrets.
type Store interface {
	Get(name string) (string, error) // "" if there is none
	Set(name, secret string) error   // "" deletes it
}

// Keychain is the password store of the computer.
type Keychain struct{}

const (
	service = "OpenCourseAuthor"
	// Windows takes 2560 bytes for one entry, macOS a little more. Sign-ins
	// are longer, so they are cut into parts.
	partSize = 1200
	maxParts = 40
)

func part(name string, i int) string {
	if i == 0 {
		return name
	}
	return name + "." + strconv.Itoa(i)
}

// Get implements Store.
func (Keychain) Get(name string) (string, error) {
	secret := ""
	for i := range maxParts {
		text, err := keyring.Get(service, part(name, i))
		if errors.Is(err, keyring.ErrNotFound) {
			break
		}
		if err != nil {
			return "", err
		}
		secret += text
		if len(text) < partSize {
			break
		}
	}
	return secret, nil
}

// Set implements Store.
func (Keychain) Set(name, secret string) error {
	if len(secret) >= partSize*maxParts {
		return errors.New("secret is too long")
	}
	i := 0
	for ; secret != ""; i++ {
		text := secret[:min(partSize, len(secret))]
		secret = secret[len(text):]
		if err := keyring.Set(service, part(name, i), text); err != nil {
			return err
		}
	}
	for ; i < maxParts; i++ {
		err := keyring.Delete(service, part(name, i))
		if errors.Is(err, keyring.ErrNotFound) {
			break
		}
		if err != nil {
			return err
		}
	}
	return nil
}
