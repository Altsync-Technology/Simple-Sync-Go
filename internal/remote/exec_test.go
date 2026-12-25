package remote

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"syscall"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func TestReconnectOnlyOnDisconnect(t *testing.T) {
	for _, err := range []error{
		io.EOF, io.ErrUnexpectedEOF, net.ErrClosed, os.ErrDeadlineExceeded,
		&ssh.ExitMissingError{}, &net.OpError{Op: "dial", Err: errors.New("unreachable")},
	} {
		if !Disconnected(fmt.Errorf("SSH: %w", err)) {
			t.Errorf("did not retry %v", err)
		}
	}
	for _, err := range []error{nil, &ssh.ExitError{}, errors.New("host key mismatch"), os.ErrNotExist, &os.PathError{Op: "open", Path: "key", Err: syscall.ENOENT}} {
		if Disconnected(err) {
			t.Errorf("unexpected retry for %v", err)
		}
	}
}

func TestCancelConfirmation(t *testing.T) {
	r, w := io.Pipe()
	defer w.Close()
	defer r.Close()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- Confirm(ctx, bufio.NewScanner(r), "Continue?") }()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancelled confirmation blocked")
	}
}
