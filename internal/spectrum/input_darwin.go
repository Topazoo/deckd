//go:build darwin && cgo

package spectrum

/*
#cgo LDFLAGS: -framework Foundation -framework AVFoundation -framework AudioToolbox -framework CoreAudio
#include <stdbool.h>
typedef struct spectrum_input spectrum_input;
const char *spectrum_permission(bool prompt);
spectrum_input *spectrum_open(int rate, int size);
bool spectrum_start(spectrum_input *in);
void spectrum_device(char *name, int length);
bool spectrum_read(spectrum_input *in, float *samples);
void spectrum_close(spectrum_input *in);
*/
import "C"
import "unsafe"

type macInput struct{ queue *C.spectrum_input }

func newInput() input { return &macInput{} }

func (*macInput) permission(prompt bool) string {
	return C.GoString(C.spectrum_permission(C.bool(prompt)))
}

func (m *macInput) open(stop <-chan struct{}) bool {
	m.queue = C.spectrum_open(sampleRate, size)
	if m.queue == nil {
		return false
	}
	// Queue setup may take time. Recheck cancellation before the first sample.
	select {
	case <-stop:
	default:
		if C.spectrum_start(m.queue) {
			return true
		}
	}
	m.close()
	return false
}

func (*macInput) device() string {
	var name [512]C.char
	C.spectrum_device(&name[0], C.int(len(name)))
	if name[0] == 0 {
		return "Default input"
	}
	return C.GoString(&name[0])
}

func (m *macInput) read(samples *[size]float32) bool {
	return bool(C.spectrum_read(m.queue, (*C.float)(unsafe.Pointer(&samples[0]))))
}

func (m *macInput) close() {
	C.spectrum_close(m.queue)
	m.queue = nil
}
