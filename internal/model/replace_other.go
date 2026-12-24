//go:build !windows

package model

import "os"

func replaceFile(name, path string) error { return os.Rename(name, path) }
