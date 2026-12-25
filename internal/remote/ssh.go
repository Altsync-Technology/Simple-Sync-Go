package remote

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/Altsync-Technology/Simple-Sync-Go/internal/config"
	"github.com/Altsync-Technology/Simple-Sync-Go/internal/local"
)

func Connect(ctx context.Context, cfg config.SyncConfig, input *bufio.Scanner) (*ssh.Client, error) {
	verifyHost, err := hostKeyCallback(ctx, cfg.KnownHostsPath, input)
	if err != nil {
		return nil, fmt.Errorf("load known_hosts: %w", err)
	}
	var methods []ssh.AuthMethod
	if cfg.Password != "" {
		methods = append(methods, ssh.Password(cfg.Password))
	}
	if cfg.KeyPath != "" {
		// Read the private key only if password authentication did not succeed.
		methods = append(methods, ssh.PublicKeysCallback(func() ([]ssh.Signer, error) { return loadSigners(cfg) }))
	}
	address := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))
	dialer := net.Dialer{Timeout: 15 * time.Second}
	socket, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { socket.Close() })
	defer stop()
	if err := socket.SetDeadline(time.Now().Add(30 * time.Second)); err != nil {
		return nil, errors.Join(err, socket.Close())
	}
	conn, channels, requests, err := ssh.NewClientConn(socket, address, &ssh.ClientConfig{
		User:            cfg.Username,
		Auth:            methods,
		HostKeyCallback: verifyHost,
	})
	if err != nil {
		return nil, fmt.Errorf("connect to %s: %w", address, err)
	}
	if err := socket.SetDeadline(time.Time{}); err != nil {
		return nil, errors.Join(err, conn.Close())
	}
	return ssh.NewClient(conn, channels, requests), nil
}

func loadSigners(cfg config.SyncConfig) ([]ssh.Signer, error) {
	path, err := local.Path(cfg.KeyPath)
	if err != nil {
		return nil, err
	}
	key, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read private key: %w", err)
	}
	signer, err := ssh.ParsePrivateKey(key)
	var missing *ssh.PassphraseMissingError
	if errors.As(err, &missing) && cfg.Passphrase != "" {
		signer, err = ssh.ParsePrivateKeyWithPassphrase(key, []byte(cfg.Passphrase))
	}
	if err != nil {
		return nil, fmt.Errorf("parse private key %s: %w", path, err)
	}
	return []ssh.Signer{signer}, nil
}

func hostKeyCallback(ctx context.Context, name string, input *bufio.Scanner) (ssh.HostKeyCallback, error) {
	path, err := local.Path(name)
	if err != nil {
		return nil, err
	}
	checkHostFn, err := knownhosts.New(path)
	if errors.Is(err, os.ErrNotExist) {
		checkHostFn, err = knownhosts.New()
	}
	if err != nil {
		return nil, err
	}
	return func(address string, remote net.Addr, key ssh.PublicKey) error {
		err := checkHostFn(address, remote, key)
		var keyErr *knownhosts.KeyError
		if !errors.As(err, &keyErr) {
			return err
		}
		fingerprint := ssh.FingerprintSHA256(key)
		if len(keyErr.Want) > 0 {
			return fmt.Errorf("host key for %s differs from %s, received %s: %w",
				address, path, fingerprint, err)
		}
		question := fmt.Sprintf("Unknown host %s. Save %s key with fingerprint %s?",
			address, key.Type(), fingerprint)
		if err := Confirm(ctx, input, question); err != nil {
			return err
		}
		return appendHostKey(path, address, key)
	}, nil
}

func appendHostKey(path, address string, key ssh.PublicKey) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	// The last existing entry may lack a trailing newline.
	line := knownhosts.Line([]string{address}, key)
	_, err = file.WriteString("\n" + line + "\n")
	return errors.Join(err, file.Close())
}

func Confirm(ctx context.Context, input *bufio.Scanner, question string) error {
	fmt.Fprintf(os.Stderr, "%s (y/n) ", question)
	answer := make(chan bool, 1)
	go func() { answer <- input.Scan() }()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case ok := <-answer:
		if !ok && input.Err() != nil {
			return fmt.Errorf("read confirmation: %w", input.Err())
		}
		if !ok {
			return errors.New("no confirmation received")
		}
	}
	if !strings.EqualFold(strings.TrimSpace(input.Text()), "y") {
		return errors.New("sync cancelled")
	}
	return nil
}
