package remote

import (
	"cmp"
	"errors"
	"os"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/term"
)

func Shell(client *ssh.Client, dir string, required bool) (err error) {
	session, err := client.NewSession()
	if err != nil {
		return err
	}
	defer CloseSession(session, &err)
	session.Stdin, session.Stdout, session.Stderr = os.Stdin, os.Stdout, os.Stderr
	input, output := int(os.Stdin.Fd()), int(os.Stdout.Fd())
	if term.IsTerminal(input) && term.IsTerminal(output) {
		width, height, sizeErr := term.GetSize(output)
		if sizeErr != nil {
			return sizeErr
		}
		if err := session.RequestPty(cmp.Or(os.Getenv("TERM"), "xterm-256color"), height, width, ssh.TerminalModes{}); err != nil {
			return err
		}
		state, rawErr := term.MakeRaw(input)
		if rawErr != nil {
			return rawErr
		}
		defer func() { err = errors.Join(err, term.Restore(input, state)) }()
		done := make(chan struct{})
		defer close(done)
		go resize(session, output, width, height, done)
	}
	if dir == "" {
		if err := session.Shell(); err != nil {
			return err
		}
		return session.Wait()
	}
	cd := "CDPATH='' cd " + Path(dir)
	if !required {
		cd = "test -d " + Path(dir) + " && " + cd + " || cd"
	}
	return session.Run(cd + ` && exec "${SHELL:-/bin/sh}"`)
}

func resize(session *ssh.Session, fd, width, height int, done <-chan struct{}) {
	ticker := time.NewTicker(300 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return
		case <-ticker.C:
			w, h, err := term.GetSize(fd)
			if err == nil && (w != width || h != height) {
				if err := session.WindowChange(h, w); err != nil {
					return
				}
				width, height = w, h
			}
		}
	}
}
