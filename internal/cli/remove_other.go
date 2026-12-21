//go:build !windows

package cli

import "os"

func removeInstalledBinary(path string) error { return os.Remove(path) }
