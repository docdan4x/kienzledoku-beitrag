//go:build darwin && cgo

package main

/*
#cgo CFLAGS: -mmacosx-version-min=11.0
#cgo LDFLAGS: -framework Cocoa -mmacosx-version-min=11.0
#include <stdlib.h>
int KDRun(void);
void KDFinish(const char *error);
*/
import "C"
import (
	"io"
	"runtime"
	"unsafe"
)

func init()             { runtime.LockOSThread() }
func desktopMain() bool { return C.KDRun() != 0 }

//export KDLaunch
func KDLaunch(value *C.char) {
	args := []string{"--settings"}
	if value != nil {
		args = []string{C.GoString(value)}
	}
	go func() {
		err := run(systemPath(), args, nil, io.Discard)
		var msg *C.char
		if err != nil {
			msg = C.CString(err.Error())
			defer C.free(unsafe.Pointer(msg))
		}
		C.KDFinish(msg)
	}()
}
