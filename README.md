# Simple Sync

Simple Sync is a command-line application that uploads and downloads directories and runs remote commands over SSH.

## Installation

### Windows (PowerShell)

Install Go 1.25 or later, then clone the repository and build `ssync.exe`.

```powershell
git clone https://github.com/Altsync-Technology/Simple-Sync-Go.git ssync-go
cd ssync-go
go build -trimpath -o .\bin\ssync.exe ./cmd/ssync
```

Go downloads the dependencies during the build. Add the `bin` directory to your PATH. The executable runs on its own.

The server needs an SSH shell. Both transfer directions use `flock`. Uploads require `unzip`, `mktemp`, `cat`, `tail`, `rm`, `mkdir`, and write access to `/tmp` and the target directory. Downloads require `tar` and read access to the remote directory.

## Usage

Run the following command in your project directory to create `sync.toml`. Running it again fills in missing settings without replacing existing values, including empty strings. It preserves comments and custom keys. Formatting may change when settings are added.

```powershell
ssync init
```

Edit the config file to set the server address and the directories you want to sync.

```toml
host = "example.org"
port = 22
username = "deploy"
password = "" # Prefer SSH keys. Avoid storing a password in plain text.
key_path = "~/.ssh/id_ed25519"
passphrase = ""
known_hosts_path = "~/.ssh/known_hosts"

[commands]
logs = "cd ~/some && docker compose logs -f"

[[targets]]
local = "./dist"
remote = "/www/abc"
after_push = ""
after_pull = ""
```

Prefer SSH key authentication. The config file stores both `password` and `passphrase` in plain text. If both a password and a key are configured, Simple Sync tries the password first. Verify the host key fingerprint before accepting a new server. Only use config files you trust.

### Select a config file

Use `-P` or `--path` with a file or directory. A directory selects the `sync.toml` inside it. Local relative paths are resolved from the current working directory. Use `-f` or `--file` before or after the command to specify a path or a unique TOML filename prefix.

If the directory contains both `pet.toml` and `pig.toml`, `-f p` lists both matches and exits. Use `-f pe` for `pet.toml` or `-f pi` for `pig.toml`. Use a complete filename to create a new config.

```powershell
ssync init -f pet.toml
ssync push -f pe --dry-run
ssync -f ./sync.toml exec logs
```

### Transfer directories

```powershell
ssync push
ssync pull --target dist
ssync pull --no-overwrite
ssync push --dry-run
```

Each `[[targets]]` entry pairs a local and remote directory. `push` uploads the local contents and runs `after_push` in the remote directory. `pull` downloads the remote contents and runs `after_pull` in the local directory using `cmd.exe` on Windows or `/bin/sh` on Unix. Commands run after a successful transfer, even when `--no-overwrite` skips files. A failure stops subsequent targets.

By default, both commands process all targets in order, replace matching files, and keep unrelated files. Use `--target` with a unique local directory name or its configured path. Use `--no-overwrite` to keep existing files. Use `--dry-run` to preview the selected directories and commands offline. The preview does not compare individual files.

Uploads stream a ZIP archive over SSH and use separate temporary files on the server. Simple Sync asks before creating a missing remote directory. Downloads stream a tar archive into a temporary directory under the local destination. Existing files are updated only after the remote archive command succeeds. A failure during the final merge or a hook can leave changes in place.

Transfers skip the active local config file, private key, and known hosts file. Use regular files and directories. Archive links and special files are unsupported. Concurrent readers share a directory lock. Writers hold an exclusive lock through the corresponding hook.

### Run remote commands

```powershell
ssync exec logs
ssync exec "cd ~/some && docker compose logs -f"
ssync exec --no-keepalive "cd ~/some && docker compose restart"
```

`exec` looks up the command in `[commands]`. If there is no matching alias, it runs the supplied command in the remote shell. Quote shell expressions so your local shell leaves them intact. Standard output and standard error stream directly to the console.

By default, `exec` sends an SSH keepalive every 10 seconds. If the connection drops or a keepalive goes unanswered for 10 seconds, it retries at fixed 2-second intervals and starts the command again. Press Ctrl+C to stop. A completed command, a remote exit code, an authentication failure, or a host key mismatch stops the session.

Reconnecting can repeat log lines or other effects of the command. Use `--no-keepalive` to disable both keepalives and retries for one-time operations.

### Compatibility

The original C# commands use uppercase `-P` or the bare name `path` to select a config file. Lowercase `-p` sets the SSH port for `init`. The newer `-f` option also supports filename prefixes.

```powershell
ssync init -P pet.toml -h example.org -p 2222
ssync sync -P pet.toml
ssync sync path pet.toml
```

The original `init` options also accept `host` (`-h`), `port` (`-p`), `username` (`-u`), `password` (`-pd`), `keypath` (`-k`), `knownhosts` (`-kh`), and `targets` (`-t`). Use `-?` or `--help` for help with `init`.

`ssync sync` is deprecated and still runs `ssync push`. Existing `from` and `to` settings map to `local` and `remote`. The deprecated `after_sync` command runs only after uploads. Use `after_push` instead. New keys take precedence, including an empty `after_push`. Running `ssync init` adds missing new keys using the corresponding legacy values.

Run `ssync --help` to list commands or `ssync <command> --help` to see command options.
