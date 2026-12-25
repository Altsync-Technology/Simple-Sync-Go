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
	return Run(ctx, cfg, noKeepalive, func(ctx context.Context, client *ssh.Client) error {
		session, err := client.NewSession()
		if err != nil {
			return err
		}
		defer Close(session)
		session.Stdout, session.Stderr = os.Stdout, os.Stderr
		stop := context.AfterFunc(ctx, func() {
			if err := session.Signal(ssh.SIGINT); err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, net.ErrClosed) {
				fmt.Fprintln(os.Stderr, "Interrupting remote command:", err)
			}
		})
		defer stop()
		return session.Run(command)
	})
}

func Disconnected(err error) bool {
	var op *net.OpError
	var dns *net.DNSError
	var missing *ssh.ExitMissingError
	var exit *ssh.ExitError
	var path *os.PathError
	if errors.As(err, &exit) || errors.As(err, &path) {
		return false
	}
	return errors.As(err, &op) || errors.As(err, &dns) || errors.As(err, &missing) ||
		errors.Is(err, os.ErrDeadlineExceeded) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, net.ErrClosed)
}

func Run(ctx context.Context, cfg config.SyncConfig, noKeepalive bool, runFn func(context.Context, *ssh.Client) error) error {
	for {
		client, err := Connect(ctx, cfg, bufio.NewScanner(os.Stdin))
		if err == nil {
			err = runConnected(ctx, client, noKeepalive, runFn)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if noKeepalive || !Disconnected(err) {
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

func runConnected(parent context.Context, client *ssh.Client, noKeepalive bool, runFn func(context.Context, *ssh.Client) error) error {
	defer Close(client)
	ctx, cancel := context.WithCancelCause(parent)
	defer cancel(nil)
	stop := context.AfterFunc(ctx, func() { Close(client) })
	defer stop()
	if !noKeepalive {
		go keepalive(ctx, client, cancel)
	}
	err := runFn(ctx, client)
	// A completed remote command must never be replayed.
	var exit *ssh.ExitError
	if err == nil || errors.As(err, &exit) {
		return err
	}
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	return err
}

func keepalive(ctx context.Context, client *ssh.Client, cancel context.CancelCauseFunc) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			timer := time.AfterFunc(10*time.Second, func() { cancel(fmt.Errorf("SSH keepalive: %w", os.ErrDeadlineExceeded)) })
			_, _, err := client.SendRequest("keepalive@openssh.com", true, nil)
			timer.Stop()
			if err != nil {
				cancel(err)
				return
			}
		}
	}
}
