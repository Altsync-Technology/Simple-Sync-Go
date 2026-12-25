package remote

import (
	"bytes"
	"cmp"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"golang.org/x/crypto/ssh"
)

func gitValue(args ...string) string {
	out, err := exec.Command("git", args...).Output()
	if err != nil {
		return "-"
	}
	return cmp.Or(strings.TrimSpace(string(out)), "-")
}

type Revision struct{ Branch, Commit string }

func CurrentRevision() Revision {
	return Revision{Branch: gitValue("branch", "--show-current"), Commit: gitValue("rev-parse", "--short", "HEAD")}
}

func (revision Revision) RecordPush(client *ssh.Client, destination string, result error) error {
	project, err := os.Getwd()
	if err != nil {
		return err
	}
	host, err := os.Hostname()
	if err != nil {
		return err
	}
	status := "success"
	if result != nil {
		status = "failed"
	}
	user := cmp.Or(os.Getenv("USERNAME"), os.Getenv("USER"), "-")
	fields := []string{time.Now().UTC().Format(time.RFC3339), filepath.Base(project),
		revision.Branch, revision.Commit,
		user + "@" + host, destination, status}
	// Select - keep each record on a single TSV line.
	for i, field := range fields {
		fields[i] = strings.Map(func(r rune) rune {
			if r < 32 || r == 127 {
				return ' '
			}
			return r
		}, field)
	}
	session, err := client.NewSession()
	if err != nil {
		return err
	}
	defer Close(session)
	session.Stdin = strings.NewReader(strings.Join(fields, "\t") + "\n")
	return session.Run(`umask 077; mkdir -p "$HOME/.ssync" && exec 9>>"$HOME/.ssync/history.tsv" && flock -x 9 && cat >&9`)
}

func History(client *ssh.Client, limit int) error {
	session, err := client.NewSession()
	if err != nil {
		return err
	}
	defer Close(session)
	out, err := session.Output(fmt.Sprintf(`file="$HOME/.ssync/history.tsv"; if test -f "$file"; then flock -s "$file" tail -n %d "$file"; fi`, limit))
	if err != nil {
		return err
	}
	if len(out) == 0 {
		fmt.Println("No deployment history.")
		return nil
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "TIME (UTC)\tPROJECT\tBRANCH\tCOMMIT\tSOURCE\tDESTINATION\tRESULT")
	rows := bytes.Split(bytes.TrimSpace(out), []byte("\n"))
	for i := len(rows) - 1; i >= 0; i-- {
		fmt.Fprintln(w, string(rows[i]))
	}
	return w.Flush()
}
