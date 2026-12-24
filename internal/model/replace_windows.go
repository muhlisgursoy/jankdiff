package model

import (
	"errors"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

// Windows may deny replacement while a reader holds the destination open.
// Keep the completed temp file intact and cap the wait at about one second.
func replaceFile(name, path string) error {
	for attempt := 0; ; attempt++ {
		err := os.Rename(name, path)
		if attempt >= 10 || (!errors.Is(err, windows.ERROR_SHARING_VIOLATION) && !errors.Is(err, windows.ERROR_ACCESS_DENIED)) {
			return err
		}
		time.Sleep(min(5*time.Millisecond<<attempt, 160*time.Millisecond))
	}
}
