package remote

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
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

// A cleanup error must not make a completed remote command run again.
func Close(conn io.Closer) {
	err := conn.Close()
	if err == nil || errors.Is(err, net.ErrClosed) || errors.Is(err, io.EOF) {
		return
	}
	fmt.Fprintln(os.Stderr, "Closing SSH connection or channel:", err)
}
