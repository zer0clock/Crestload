package scenario

import (
	"errors"
	"os"
)

func osReadFile(path string) ([]byte, error) { return os.ReadFile(path) }

func errorsAs(err error, target any) bool { return errors.As(err, target) }
