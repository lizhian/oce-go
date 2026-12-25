// Package testutil provides process isolation for native integration tests.
package testutil

import (
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"testing"
)

// NativeDir runs each Windows test in a child. Windows keeps loaded DLLs
// locked until process exit, so the parent must own the temporary directory.
func NativeDir(t *testing.T) string {
	t.Helper()
	if runtime.GOOS != "windows" {
		return t.TempDir()
	}
	if dir := os.Getenv("OCE_TEST_DLL_DIR"); dir != "" {
		return dir
	}
	cmd := exec.Command(os.Args[0], "-test.run=^"+regexp.QuoteMeta(t.Name())+"$", "-test.v")
	cmd.Env = append(os.Environ(), "OCE_TEST_DLL_DIR="+t.TempDir())
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("native process: %v\n%s", err, output)
	}
	return ""
}
