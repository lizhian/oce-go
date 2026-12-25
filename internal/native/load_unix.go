//go:build linux || darwin

package native

import "github.com/ebitengine/purego"

func lookup(path, name string) (uintptr, error) {
	handle, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return 0, err
	}
	return purego.Dlsym(handle, name)
}
