//go:build cgo && twill_dlopen && !windows

package codegen

// The cgo loader, behind a build tag so that the ordinary build keeps needing
// no C compiler (docs/DECISIONS.md entry 7).
//
// It exists so that the compiled path can be tested and measured somewhere
// other than Windows. Without it every test that runs emitted code skips on
// Linux, and CI is Linux.
//
//	go test -tags twill_dlopen ./internal/codegen

/*
#cgo linux LDFLAGS: -ldl
#include <dlfcn.h>
#include <stdlib.h>

typedef void (*twill_fn)(double *);
static void twill_call(void *fn, double *arena) { ((twill_fn)fn)(arena); }
*/
import "C"

import (
	"fmt"
	"unsafe"
)

// entry is a loaded twill_run.
type entry struct {
	lib unsafe.Pointer
	fn  unsafe.Pointer
}

func loadEntry(path string) (*entry, error) {
	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))
	lib := C.dlopen(cpath, C.RTLD_NOW|C.RTLD_LOCAL)
	if lib == nil {
		return nil, fmt.Errorf("codegen: loading %s: %s", path, C.GoString(C.dlerror()))
	}
	name := C.CString("twill_run")
	defer C.free(unsafe.Pointer(name))
	fn := C.dlsym(lib, name)
	if fn == nil {
		C.dlclose(lib)
		return nil, fmt.Errorf("codegen: %s has no twill_run", path)
	}
	return &entry{lib: lib, fn: fn}, nil
}

// call runs the kernel over the arena. The arena holds no Go pointers, so
// handing C its address is within cgo's rules.
func (e *entry) call(arena []float64) error {
	if len(arena) == 0 {
		return nil
	}
	C.twill_call(e.fn, (*C.double)(unsafe.Pointer(&arena[0])))
	return nil
}

func (e *entry) close() { C.dlclose(e.lib) }
