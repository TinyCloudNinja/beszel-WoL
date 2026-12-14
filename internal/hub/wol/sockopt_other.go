//go:build !unix

package wol

import "syscall"

// setBroadcast is a no-op on platforms without the unix build tag. Windows
// permits broadcast sends on a default UDP socket.
func setBroadcast(_, _ string, _ syscall.RawConn) error {
	return nil
}
