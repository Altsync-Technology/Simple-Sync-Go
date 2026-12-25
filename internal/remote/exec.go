package remote

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Altsync-Technology/Simple-Sync-Go/internal/config"
)

func Execute(ctx context.Context, cfg config.SyncConfig, command string, noKeepalive bool) error {
	input := bufio.NewScanner(os.Stdin)
	for {
		err := execute(ctx, cfg, input, command, noKeepalive)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if noKeepalive || !disconnected(err) {
			return err
		}
		fmt.Fprintf(os.Stderr, "SSH connection lost (%v). Reconnecting in 2 seconds...\n", err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

func disconnected(err error) bool {
	var network net.Error
	var missing *ssh.ExitMissingError
	return errors.As(err, &network) || errors.As(err, &missing) ||
		errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, net.ErrClosed)
}

func execute(ctx context.Context, cfg config.SyncConfig, input *bufio.Scanner, command string, noKeepalive bool) error {
	client, err := Connect(ctx, cfg, input)
	if err != nil {
		return err
	}
	// A cleanup error must never replay a command that already returned an exit status.
	defer client.Close()
	stop := context.AfterFunc(ctx, func() { client.Close() })
	defer stop()
	session, err := client.NewSession()
	if err != nil {
		return err
	}
	stop()
	session.Stdout, session.Stderr = os.Stdout, os.Stderr
	done := make(chan error, 1)
	go func() { done <- session.Run(command) }()
	var ticks <-chan time.Time
	if !noKeepalive {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		ticks = ticker.C
	}
	var reply chan error
	for {
		select {
		case err := <-done:
			return err
		case <-ctx.Done():
			time.AfterFunc(time.Second, func() { client.Close() })
			return errors.Join(ctx.Err(), session.Signal(ssh.SIGINT))
		case <-ticks:
			if reply != nil {
				return fmt.Errorf("SSH keepalive: %w", os.ErrDeadlineExceeded)
			}
			reply = make(chan error, 1)
			go func(ch chan error) {
				_, _, err := client.SendRequest("keepalive@openssh.com", true, nil)
				ch <- err
			}(reply)
		case err := <-reply:
			if err != nil {
				return err
			}
			reply = nil
		}
	}
}
