//go:build darwin && !ios

package apple

import (
	"errors"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/audiosession"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

type pcmHardwareProperty struct {
	selector, scope, element uint32
}

var pcmDefaultDevice = pcmHardwareProperty{0x644f7574, 0x676c6f62, 0} // 'dOut', 'glob', main element

var pcmDevice struct {
	add, remove func(uint32, *pcmHardwareProperty, uintptr, uintptr) int32
	get         func(uint32, *pcmHardwareProperty, uint32, uintptr, *uint32, unsafe.Pointer) int32
	changed     uintptr
}

var loadPCMDevice = sync.OnceFunc(func() {
	lib := load("/System/Library/Frameworks/CoreAudio.framework/CoreAudio")
	purego.RegisterLibFunc(&pcmDevice.add, lib, "AudioObjectAddPropertyListener")
	purego.RegisterLibFunc(&pcmDevice.remove, lib, "AudioObjectRemovePropertyListener")
	purego.RegisterLibFunc(&pcmDevice.get, lib, "AudioObjectGetPropertyData")
	pcmDevice.changed = purego.NewCallback(func(_, _ uint32, _ *pcmHardwareProperty, id uintptr) int32 {
		if stream, ok := pcmStreams.Load(id); ok {
			go stream.(*audioOutput).deviceChanged()
		}
		return 0
	})
})

var errPCMRoute = errors.New("nsgo: audio: the output device changed")

func (o *audioOutput) watchRoute() func() {
	loadPCMDevice()
	const systemObject = 1
	status := pcmDevice.add(systemObject, &pcmDefaultDevice, pcmDevice.changed, o.id)
	o.reportRoute()
	if status != 0 {
		return nil
	}
	return func() { pcmDevice.remove(systemObject, &pcmDefaultDevice, pcmDevice.changed, o.id) }
}

func (o *audioOutput) deviceChanged() {
	o.reportRoute()
	o.interrupt(errPCMRoute)
}

func (o *audioOutput) reportRoute() {
	if o.conf.Route == nil {
		return
	}
	var device uint32
	size := uint32(unsafe.Sizeof(device))
	if pcmDevice.get(1, &pcmDefaultDevice, 0, 0, &size, unsafe.Pointer(&device)) != 0 || device == 0 {
		return
	}
	var route driver.AudioOutputRoute
	withPool(func() {
		route.ID = pcmDeviceString(device, 0x75696420)   // 'uid '
		route.Name = pcmDeviceString(device, 0x6c6e616d) // 'lnam'
	})
	if route.ID != "" {
		o.conf.Route(route)
	}
}

func pcmDeviceString(device, selector uint32) string {
	prop := pcmHardwareProperty{selector, pcmDefaultDevice.scope, pcmDefaultDevice.element}
	var value uintptr
	size := uint32(unsafe.Sizeof(value))
	if pcmDevice.get(device, &prop, 0, 0, &size, unsafe.Pointer(&value)) != 0 || value == 0 {
		return ""
	}
	defer Release(value)
	return GoString(objc.ID(value))
}

func (o *audioOutput) holdSession() (func(), error) {
	// The HAL buffer size is a device-wide setting. Use what this device is using.
	return audiosession.Hold(audiosession.Ambient)
}
