//go:build !darwin

package main

import (
	"fmt"
	"os"
	"sync/atomic"
)

var shmCount atomic.Int64

// shareMemory hands data to the terminal without sending it through the pipe.
func shareMemory(data []byte) (string, error) {
	name := fmt.Sprintf("/klip-%d-%d", os.Getpid(), shmCount.Add(1))
	if n := shmCount.Load(); n > 64 {
		os.Remove(fmt.Sprintf("/dev/shm/klip-%d-%d", os.Getpid(), n-64))
	}
	return name, os.WriteFile("/dev/shm"+name, data, 0o600)
}

func dropShared() {
	for n := max(1, shmCount.Load()-64); n <= shmCount.Load(); n++ {
		os.Remove(fmt.Sprintf("/dev/shm/klip-%d-%d", os.Getpid(), n))
	}
}
