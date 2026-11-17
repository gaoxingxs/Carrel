//go:build !windows

package main

import "errors"

func rawConsole() (func(), error) {
	return nil, errors.New("the raw console fixture is Windows-only")
}
