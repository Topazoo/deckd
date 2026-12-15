//go:build darwin && cgo

package render

/*
#cgo LDFLAGS: -framework AppKit
#include <stdlib.h>
void *desk_browser_icon(const char *name, int *size);
*/
import "C"
import "unsafe"

func browserPNG(app string) []byte {
	name := C.CString(app)
	defer C.free(unsafe.Pointer(name))
	var n C.int
	bytes := C.desk_browser_icon(name, &n)
	if bytes == nil {
		return nil
	}
	defer C.free(bytes)
	return C.GoBytes(bytes, n)
}
