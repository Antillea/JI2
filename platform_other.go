//go:build !linux

package main

import (
	"errors"
	"net"
)

var errUnsupported = errors.New("mtun: this feature requires linux")

func openTun(name string, mtu int, addr string) (int, error) { return -1, errUnsupported }
func tunWait(fd int, timeoutMs int) (bool, error)            { return false, errUnsupported }
func tunRead(fd int, p []byte) (int, error)                  { return 0, errUnsupported }
func tunWrite(fd int, p []byte) error                        { return errUnsupported }
func dialUDP(server string, mark int) (*net.UDPConn, error)  { return nil, errUnsupported }
