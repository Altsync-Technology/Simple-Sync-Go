package remote

import (
	"errors"
	"io"
	"strings"

	"golang.org/x/crypto/ssh"
)

func Path(name string) string {
	if name == "~" || strings.HasPrefix(name, "~/") {
		return `"$HOME"` + Quote(name[1:])
	}
	if strings.HasPrefix(name, "-") {
		name = "./" + name
	}
	return Quote(name)
}

func Quote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func CloseSession(session *ssh.Session, err *error) {
	// The peer normally closes the channel before Wait returns.
	if closeErr := session.Close(); !errors.Is(closeErr, io.EOF) {
		*err = errors.Join(*err, closeErr)
	}
}
