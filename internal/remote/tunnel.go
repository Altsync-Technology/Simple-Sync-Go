package remote

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"

	"golang.org/x/crypto/ssh"
)

type Tunnel struct {
	Local  string
	Remote string
}

func ParseTunnel(spec string) (Tunnel, error) {
	local, destination, hasDestination := strings.Cut(spec, ":")
	if !hasDestination {
		destination = local
	}
	host, port := "127.0.0.1", destination
	if strings.Contains(destination, ":") {
		var err error
		host, port, err = net.SplitHostPort(destination)
		if err != nil || host == "" {
			return Tunnel{}, errors.New("expected local:host:remote or a configured tunnel alias")
		}
	}
	for _, value := range []string{local, port} {
		n, err := strconv.ParseUint(value, 10, 16)
		if err != nil || n == 0 {
			return Tunnel{}, fmt.Errorf("unknown tunnel or invalid port %q", value)
		}
	}
	return Tunnel{Local: net.JoinHostPort("127.0.0.1", local), Remote: net.JoinHostPort(host, port)}, nil
}

func (t Tunnel) Run(client *ssh.Client) error {
	listener, err := net.Listen("tcp4", t.Local)
	if err != nil {
		return err
	}
	defer listener.Close()
	go func() {
		if err := client.Wait(); err != nil && !errors.Is(err, net.ErrClosed) && !errors.Is(err, io.EOF) {
			fmt.Fprintln(os.Stderr, "Tunnel connection:", err)
		}
		if err := listener.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			fmt.Fprintln(os.Stderr, "Tunnel listener:", err)
		}
	}()
	fmt.Printf("Forwarding %s to %s over SSH. Press Ctrl+C to stop.\n", t.Local, t.Remote)
	for {
		conn, err := listener.Accept()
		if err != nil {
			return err
		}
		go t.forward(client, conn)
	}
}

func (t Tunnel) forward(client *ssh.Client, conn net.Conn) {
	defer conn.Close()
	dest, err := client.Dial("tcp", t.Remote)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Tunnel:", err)
		return
	}
	defer dest.Close()
	if err := forwardTCP(conn, dest); err != nil {
		fmt.Fprintln(os.Stderr, "Tunnel transfer:", err)
	}
}

func forwardTCP(conn, dest net.Conn) error {
	done := make(chan error, 2)
	copyFn := func(dst, src net.Conn) {
		_, err := io.Copy(dst, src)
		if writer, ok := dst.(interface{ CloseWrite() error }); ok && err == nil {
			err = writer.CloseWrite()
		}
		done <- err
	}
	go copyFn(dest, conn)
	go copyFn(conn, dest)
	for range 2 {
		err := <-done
		if err == nil {
			continue
		}
		if errors.Is(err, net.ErrClosed) || errors.Is(err, io.EOF) {
			return nil
		}
		return err
	}
	return nil
}
