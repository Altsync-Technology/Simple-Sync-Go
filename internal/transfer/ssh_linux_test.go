package transfer

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/Altsync-Technology/Simple-Sync-Go/internal/config"
	"github.com/Altsync-Technology/Simple-Sync-Go/internal/remote"
)

// Only a client with the per-test password can run the local receiver.
func testSSH(t *testing.T) config.SyncConfig {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	cfg := config.Default()
	cfg.Host, cfg.Port = "127.0.0.1", listener.Addr().(*net.TCPAddr).Port
	cfg.Username, cfg.Password = "test", rand.Text()
	cfg.KnownHostsPath = "known_hosts"
	line := knownhosts.Line([]string{listener.Addr().String()}, signer.PublicKey())
	if err := os.WriteFile(cfg.KnownHostsPath, []byte(line+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	server := &ssh.ServerConfig{PasswordCallback: func(_ ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
		if string(password) != cfg.Password {
			return nil, errors.New("wrong test password")
		}
		return nil, nil
	}}
	server.AddHostKey(signer)
	go func() {
		for {
			socket, err := listener.Accept()
			if err != nil {
				return
			}
			go serveTestSSH(socket, server)
		}
	}()
	return cfg
}

func serveTestSSH(socket net.Conn, server *ssh.ServerConfig) {
	defer socket.Close()
	conn, channels, requests, err := ssh.NewServerConn(socket, server)
	if err != nil {
		return
	}
	defer conn.Close()
	go ssh.DiscardRequests(requests)
	for incoming := range channels {
		ch, requests, err := incoming.Accept()
		if err != nil {
			return
		}
		req, ok := <-requests
		if !ok {
			ch.Close()
			continue
		}
		var payload struct{ Command string }
		if req.Type != "exec" || ssh.Unmarshal(req.Payload, &payload) != nil {
			req.Reply(false, nil)
			ch.Close()
			continue
		}
		req.Reply(true, nil)
		go ssh.DiscardRequests(requests)
		cmd := exec.Command("/bin/sh", "-c", payload.Command)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = ch, ch, ch.Stderr()
		var status uint32
		if err := cmd.Run(); err != nil {
			status = 1
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				status = uint32(exit.ExitCode())
			}
		}
		ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{status}))
		ch.Close()
	}
}

func TestSSHTransfers(t *testing.T) {
	for _, tool := range []string{"unzip", "tar", "flock", "sha256sum", "find"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("missing " + tool)
		}
	}
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("HOME", root)
	t.Setenv("SHELL", "/bin/sh")
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cfg := testSSH(t)
	target := config.Target{Local: filepath.Join(root, "local"), Remote: filepath.Join(root, "remote folder")}
	cfg.Targets = []config.Target{target}
	if err := os.Mkdir(target.Local, 0700); err != nil {
		t.Fatal(err)
	}
	if err := remote.Execute(ctx, cfg, "mkdir 'remote folder'", true); err != nil {
		t.Fatal(err)
	}
	input := bufio.NewScanner(strings.NewReader(""))
	client, err := remote.Connect(ctx, cfg, input)
	if err != nil {
		t.Fatal(err)
	}
	defer remote.Close(client)
	t.Run("shell", func(t *testing.T) {
		if err := os.WriteFile("commands", []byte("pwd > location\nexit\n"), 0600); err != nil {
			t.Fatal(err)
		}
		commands, err := os.Open("commands")
		if err != nil {
			t.Fatal(err)
		}
		defer commands.Close()
		stdin := os.Stdin
		os.Stdin = commands
		defer func() { os.Stdin = stdin }()
		if err := remote.Shell(client, target.Remote, true); err != nil {
			t.Fatal(err)
		}
		location, err := os.ReadFile(filepath.Join(target.Remote, "location"))
		if err != nil || strings.TrimSpace(string(location)) != target.Remote {
			t.Fatalf("shell directory: %q, %v", location, err)
		}
	})
	if err := remote.CheckServer(client, cfg); err != nil {
		t.Fatal(err)
	}
	if err := CheckLocal(cfg); err != nil {
		t.Fatal(err)
	}
	localFile := filepath.Join(target.Local, "data")
	remoteFile := filepath.Join(target.Remote, "data")
	if err := os.WriteFile(localFile, []byte("one"), 0600); err != nil {
		t.Fatal(err)
	}
	opt := Options{}
	if err := opt.Transfer(ctx, "push", "sync.toml", cfg, input); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(remoteFile); err != nil || string(data) != "one" {
		t.Fatal("push", err)
	}
	if err := remote.History(client, 1); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(".ssync/history.tsv"); err != nil || !strings.Contains(string(data), "success") {
		t.Fatal("history", err)
	}
	w := preparedTarget{target: target, dir: LocalDir{root: target.Local}}
	checkFn := func() error { return w.check(ctx, client, input, nil, &remote.Revision{}) }
	if err := checkFn(); err != nil {
		t.Fatal(err)
	}
	if files, _, err := w.remoteSnapshot(client); err != nil || files != nil {
		t.Fatal("idle poll returned a listing", err)
	}
	if err := os.Rename(target.Remote, "old"); err != nil {
		t.Fatal(err)
	}
	if err := checkFn(); !errors.Is(err, ErrSourceChanged) {
		t.Fatal(err)
	}
	if err := os.Mkdir(target.Remote, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(remoteFile, []byte("two!"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkFn(); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(localFile); err != nil || string(data) != "two!" {
		t.Fatal("pull after recreation", err)
	}
}
