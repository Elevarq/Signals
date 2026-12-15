//go:build !linux

package export

import "os"

func anonymousHandoff(string) (*os.File, func(string) error, error) {
	return nil, nil, nil
}
