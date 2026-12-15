package main

import (
	"fmt"
	"os"
	"sync"
	"unsafe"

	"golang.org/x/sys/unix"
)

var shm struct {
	sync.Mutex
	n     int
	names []string
}

// shareMemory hands data to the terminal without sending it through the pipe.
// The terminal removes the object once it has read it.
func shareMemory(data []byte) (string, error) {
	shm.Lock()
	defer shm.Unlock()
	shm.n++
	name := fmt.Sprintf("/klip-%d-%d", os.Getpid(), shm.n)
	p, _ := unix.BytePtrFromString(name)
	fd, _, e := unix.Syscall(unix.SYS_SHM_OPEN, uintptr(unsafe.Pointer(p)), unix.O_RDWR|unix.O_CREAT|unix.O_EXCL, 0o600)
	if e != 0 {
		return "", e
	}
	defer unix.Close(int(fd))
	if err := unix.Ftruncate(int(fd), int64(len(data))); err != nil {
		unlinkShared(name)
		return "", err
	}
	m, err := unix.Mmap(int(fd), 0, len(data), unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED)
	if err != nil {
		unlinkShared(name)
		return "", err
	}
	copy(m, data)
	unix.Munmap(m)
	shm.names = append(shm.names, name)
	if len(shm.names) > 64 { // in case a terminal does not clean up
		unlinkShared(shm.names[0])
		shm.names = shm.names[1:]
	}
	return name, nil
}

func unlinkShared(name string) {
	p, _ := unix.BytePtrFromString(name)
	unix.Syscall(unix.SYS_SHM_UNLINK, uintptr(unsafe.Pointer(p)), 0, 0)
}

func dropShared() {
	shm.Lock()
	defer shm.Unlock()
	for _, n := range shm.names {
		unlinkShared(n)
	}
	shm.names = nil
}
