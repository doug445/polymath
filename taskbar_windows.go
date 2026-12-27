package main

import (
	"os"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

var (
	user32                      = syscall.NewLazyDLL("user32.dll")
	enumWindows                 = user32.NewProc("EnumWindows")
	isWindowVisible             = user32.NewProc("IsWindowVisible")
	getWindowThreadProcessID    = user32.NewProc("GetWindowThreadProcessId")
	coInitializeEx              = syscall.NewLazyDLL("ole32.dll").NewProc("CoInitializeEx")
	shGetPropertyStoreForWindow = syscall.NewLazyDLL("shell32.dll").NewProc("SHGetPropertyStoreForWindow")
)

// ownWindow tells the taskbar that the browser window of process pid is
// Polymath. Otherwise pinning it would pin the browser, with an address that
// no longer works the next time. A failure costs only that.
func ownWindow(pid int) {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	runtime.LockOSThread() // for COM; the thread ends with this goroutine
	const apartmentThreaded = 2
	_, _, _ = coInitializeEx.Call(0, apartmentThreaded)

	var found uintptr
	each := syscall.NewCallback(func(h, _ uintptr) uintptr {
		var owner uint32
		_, _, _ = getWindowThreadProcessID.Call(h, uintptr(unsafe.Pointer(&owner)))
		if v, _, _ := isWindowVisible.Call(h); v == 0 || int(owner) != pid {
			return 1 // go on
		}
		found = h
		return 0
	})
	for range 100 {
		if _, _, _ = enumWindows.Call(each, 0); found != 0 {
			nameWindow(found, exe)
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
}

type propertyKey struct {
	set syscall.GUID
	id  uint32
}

// propVariant is a PROPVARIANT that holds a string.
type propVariant struct {
	kind uint16
	_    [3]uint16
	text *uint16
	_    uintptr
}

// propertyStore is the COM interface IPropertyStore.
type propertyStore struct {
	calls *struct{ queryInterface, addRef, release, getCount, getAt, getValue, setValue, commit uintptr }
}

func nameWindow(window uintptr, exe string) {
	iid := syscall.GUID{Data1: 0x886d8eeb, Data2: 0x8cf2, Data3: 0x4446, Data4: [8]byte{0x8d, 0x02, 0xcd, 0xba, 0x1d, 0xbd, 0xcf, 0x99}}
	var store *propertyStore
	if r, _, _ := shGetPropertyStoreForWindow.Call(window, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&store))); r != 0 || store == nil {
		return
	}
	this := uintptr(unsafe.Pointer(store))
	// System.AppUserModel: RelaunchCommand, RelaunchIconResource,
	// RelaunchDisplayNameResource, and last the ID, which puts them to use.
	appUserModel := syscall.GUID{Data1: 0x9f4c2855, Data2: 0x9f79, Data3: 0x4b39, Data4: [8]byte{0xa8, 0xd0, 0xe1, 0xd4, 0x2d, 0xe1, 0xd5, 0xf3}}
	for _, p := range []struct {
		id   uint32
		text string
	}{{2, `"` + exe + `"`}, {3, exe + ",0"}, {4, "Polymath"}, {5, "doug445.Polymath"}} {
		text, err := syscall.UTF16PtrFromString(p.text)
		if err != nil {
			continue
		}
		const isString = 31 // VT_LPWSTR
		key, value := propertyKey{appUserModel, p.id}, propVariant{kind: isString, text: text}
		_, _, _ = syscall.SyscallN(store.calls.setValue, this, uintptr(unsafe.Pointer(&key)), uintptr(unsafe.Pointer(&value)))
	}
	_, _, _ = syscall.SyscallN(store.calls.commit, this)
	_, _, _ = syscall.SyscallN(store.calls.release, this)
}
