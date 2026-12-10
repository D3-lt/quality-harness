package corpus

import (
	"errors"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

// A reader opened without FILE_SHARE_DELETE can keep an atomic rename from
// succeeding until it closes. Keep the old contents visible while waiting.
func replaceFile(from, to string) error {
	deadline := time.Now().Add(time.Second)
	for {
		err := os.Rename(from, to)
		if (!errors.Is(err, windows.ERROR_SHARING_VIOLATION) && !errors.Is(err, windows.ERROR_ACCESS_DENIED)) || time.Now().After(deadline) {
			return err
		}
		time.Sleep(5 * time.Millisecond)
	}
}
