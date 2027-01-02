//go:build !linux && !darwin && !windows && !js

package app

// lockFile does nothing. These systems have no locks here.
func lockFile(string) (func(), error) { return func() {}, nil }

// tryLockFile does nothing either.
func tryLockFile(string) (func(), error) { return func() {}, nil }
