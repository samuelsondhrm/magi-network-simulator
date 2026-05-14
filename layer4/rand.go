package layer4

// cryptoRead is a thin wrapper around crypto/rand.Read so that tcp_socket.go
// can call it without directly importing crypto/rand in the same file.
// This avoids cluttering the state machine file with OS-level imports.

import "crypto/rand"

func cryptoRead(b []byte) (int, error) {
	return rand.Read(b)
}
