package remote

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"testing"

	"golang.org/x/crypto/ssh"
)

func TestReconnectOnlyOnDisconnect(t *testing.T) {
	for _, err := range []error{
		io.EOF, io.ErrUnexpectedEOF, net.ErrClosed, os.ErrDeadlineExceeded,
		&ssh.ExitMissingError{}, &net.OpError{Op: "dial", Err: errors.New("unreachable")},
	} {
		if !disconnected(fmt.Errorf("SSH: %w", err)) {
			t.Errorf("did not retry %v", err)
		}
	}
	for _, err := range []error{nil, &ssh.ExitError{}, errors.New("host key mismatch"), os.ErrNotExist} {
		if disconnected(err) {
			t.Errorf("unexpected retry for %v", err)
		}
	}
}
