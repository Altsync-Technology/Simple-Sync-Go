package main

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func connect(config SyncConfig, input *bufio.Scanner) (*ssh.Client, error) {
	verifyHost, err := hostKeyCallback(config.KnownHostsPath, input)
	if err != nil {
		return nil, fmt.Errorf("load known_hosts: %w", err)
	}
	var methods []ssh.AuthMethod
	if config.Password != "" {
		methods = append(methods, ssh.Password(config.Password))
	}
	if config.KeyPath != "" {
		// Read the private key only if password authentication did not succeed.
		methods = append(methods, ssh.PublicKeysCallback(config.loadSigners))
	}
	address := net.JoinHostPort(config.Host, strconv.Itoa(config.Port))
	client, err := ssh.Dial("tcp", address, &ssh.ClientConfig{
		User:            config.Username,
		Auth:            methods,
		HostKeyCallback: verifyHost,
		Timeout:         15 * time.Second,
	})
	if err != nil {
		return nil, fmt.Errorf("connect to %s: %w", address, err)
	}
	return client, nil
}

func (config SyncConfig) loadSigners() ([]ssh.Signer, error) {
	path, err := localPath(config.KeyPath)
	if err != nil {
		return nil, err
	}
	key, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read private key: %w", err)
	}
	signer, err := ssh.ParsePrivateKey(key)
	var missing *ssh.PassphraseMissingError
	if errors.As(err, &missing) && config.Passphrase != "" {
		signer, err = ssh.ParsePrivateKeyWithPassphrase(key, []byte(config.Passphrase))
	}
	if err != nil {
		return nil, fmt.Errorf("parse private key %s: %w", path, err)
	}
	return []ssh.Signer{signer}, nil
}

func hostKeyCallback(name string, input *bufio.Scanner) (ssh.HostKeyCallback, error) {
	path, err := localPath(name)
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
		if err := confirm(input, question); err != nil {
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
