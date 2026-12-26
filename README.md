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

The server needs an SSH shell. Both transfer directions use `flock`. Uploads require `unzip`, `mktemp`, `cat`, `tail`, `rm`, `mkdir`, `wc`, `sha256sum`, and write access to `~/.ssync/uploads` and the target directory. Downloads require `tar` and read access to the remote directory.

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

[tunnels]
mysql = "13306:127.0.0.1:3306"

[[targets]]
local = "./dist"
remote = "/www/abc"
after_push = ""
after_pull = ""
```

Prefer SSH key authentication. The config file stores both `password` and `passphrase` in plain text. If both a password and a key are configured, Simple Sync tries the password first. Verify the host key fingerprint before accepting a new server. Only use config files you trust.

### Select a config file

By default, Simple Sync uses `./sync.toml`. Both `-P` (`--path`) and `-f` (`--file`) accept a file, a directory or a unique TOML filename prefix before or after the command. A directory selects the `sync.toml` inside it. Local relative paths are resolved from the current working directory.

If the directory contains both `pet.toml` and `pig.toml`, `-f p` lists both matches and exits. Use `-f pe` for `pet.toml` or `-f pi` for `pig.toml`. Use a complete filename to create a new config.

```powershell
ssync init -f pet.toml
ssync push -f pe --dry-run
ssync -f ./sync.toml exec logs
```

### Edit a config file

```powershell
ssync config set host new.example.org
ssync config set port 2222 -P pe
ssync config set --help
```

The first command updates `sync.toml`. The second updates `pet.toml` if `pe` uniquely identifies it. Both `config --help` and `config set --help` list the fields and types in `SyncConfig`. Use `set` for strings and integers. Edit `[commands]`, `[tunnels]` and `[[targets]]` directly in TOML.

To migrate a server, preview the matching files, then repeat the command without `--dry-run`.

```powershell
ssync config set host new.example.org --from old.example.org --dry-run
ssync config set host new.example.org --from old.example.org
```

With `--from` and no path, the command checks TOML files in the current directory before writing. It looks for an exact `host` match and a `username`, `known_hosts_path` or remote target (including legacy `to`). A `[commands]` table alone does not identify an SSH profile. Review the preview when other tools use the same field names. Read and parse errors stop the scan before any updates. Each file is replaced atomically. Adding `-P` or `-f` limits the update to one file.

### Transfer directories

```powershell
ssync push
ssync pull --target dist
ssync pull --no-overwrite
ssync push --dry-run
```

Each `[[targets]]` entry pairs a local and remote directory. `push` uploads the local contents and runs `after_push` in the remote directory. `pull` downloads the remote contents and runs `after_pull` in the local directory using `cmd.exe` on Windows or `/bin/sh` on Unix. Commands run after a successful transfer, even when `--no-overwrite` skips files. A failure stops subsequent targets.

By default, both commands process all targets in order, replace matching files, and keep unrelated files. Use `--target` with a unique local directory name or its configured path. Use `--no-overwrite` to keep existing files. Use `--dry-run` to preview the selected directories and commands offline. The preview does not compare individual files.

Uploads stream a ZIP archive over SSH. Simple Sync asks before creating a missing remote directory. The progress percentage tracks the selected source bytes. `Sent` shows the compressed ZIP data sent during this attempt. Sizes use decimal MB (1,000,000 bytes) and comma separators.

Press Ctrl+C to cancel. Run the same `push` or legacy `sync` command again to resume. Each concurrent upload uses a separate locked file under `~/.ssync/uploads` on the server. Simple Sync rebuilds the ZIP stream locally and checks the SHA-256 digest of the saved prefix. If it matches, only the remaining bytes are sent. Otherwise the upload starts over. Completed uploads remove their temporary files. Abandoned partial uploads occupy space until resumed or removed. Only remove partial files when no uploads are running.

`watch --push` can resume a pending batch after reconnecting. Starting a new watch takes a fresh baseline. Use `push` to send existing changes after stopping a watch. Cancellation cannot undo extraction or a hook that has already started.

Downloads stream a tar archive into a temporary directory under the local destination. Existing files are updated only after the remote archive command succeeds. A failure during the final merge or a hook can leave changes in place.

Transfers skip the active config, its private key and known hosts file, and other TOML profiles identified by the fields above. Keep credentials outside transfer directories. Use regular files and directories. Archive links and special files are unsupported. Concurrent readers share a directory lock. Writers hold an exclusive lock through the corresponding hook.

### Watch for changes

```powershell
ssync watch --push
ssync watch --pull --target dist
```

Choose exactly one direction. `--push` watches local files and `--pull` watches remote files. The first scan records the current state. Run `push` or `pull` first if you need an initial copy.

Local monitoring uses filesystem notifications, groups saves after 350 ms of inactivity and rescans every 30 seconds to catch missed events. Remote monitoring checks a digest of the file listing once a second and retrieves the listing only when it changes. The server needs GNU `find`, GNU `tar` and `sha256sum`.

Simple Sync uses file names, modification times, sizes and permissions to detect changes. It transfers new and changed files, runs the corresponding hook and leaves deleted files in place on the destination. It waits for temporarily missing source directories and retries lost SSH connections at two-second intervals. Press Ctrl+C to stop.

### Open a shell or forward a port

```powershell
ssync ssh
ssync ssh --target dist
ssync tunnel 3306
ssync tunnel 13306:3306
ssync tunnel mysql
```

`ssh` starts in the first target's remote directory when available and otherwise opens in the remote home directory. Use `--target` to require a specific target directory.

`tunnel` listens on `127.0.0.1` on your computer. A single port forwards to the same port on the server. Use `local:remote` for different ports or `local:host:remote` for a host reachable from the server. The `mysql` alias above forwards local port 13306 to port 3306 on the server. Press Ctrl+C to close the tunnel.

### Inspect deployments and check the environment

```powershell
ssync history -n 5
ssync doctor
```

`history` shows the latest 20 deployment records for the remote SSH account by default. After each target upload, including `watch --push` and legacy `sync`, Simple Sync appends the UTC time, project directory name, Git branch and commit when available, local user and machine name, destination and result to `~/.ssync/history.tsv` on the server. A logging failure prints a warning and leaves the transfer result unchanged.

`doctor` checks the config, local paths, SSH host key and authentication, remote tools and directory permissions. It reports remote disk usage and whether Docker Compose is available. Docker Compose is optional.

### Run remote commands

```powershell
ssync exec logs
ssync exec logs -P production.toml
ssync exec docker compose logs -- -f worker
ssync exec "cd ~/some && docker compose logs -f"
ssync exec --no-keepalive "cd ~/some && docker compose restart"
```

`exec` looks up the command in `[commands]`. If there is no matching alias, it runs the supplied command in the remote shell. Quote shell expressions so your local shell leaves them intact. Standard output and standard error stream directly to the console.

Place `--` before remote arguments that resemble Simple Sync options. For example, `ssync exec logs -P production.toml` selects a config, while `ssync exec logs -- -P production.toml` passes both arguments to the remote command. A trailing `-f` with no value still works with `docker compose logs -f`.

By default, `exec` sends an SSH keepalive every 10 seconds. If the connection drops or a keepalive goes unanswered for 10 seconds, it retries at fixed 2-second intervals and starts the command again. Press Ctrl+C to stop. A completed command, a remote exit code, an authentication failure, or a host key mismatch stops the session.

Reconnecting can repeat log lines or other effects of the command. Use `--no-keepalive` to disable both keepalives and retries for one-time operations.

### Compatibility

The original C# commands use uppercase `-P` or the bare name `path` to select a config file. Lowercase `-p` sets the SSH port for `init`.

```powershell
ssync init -P pet.toml -h example.org -p 2222
ssync sync -P pet.toml
ssync sync path pet.toml
```

The original `init` options also accept `host` (`-h`), `port` (`-p`), `username` (`-u`), `password` (`-pd`), `keypath` (`-k`), `knownhosts` (`-kh`), and `targets` (`-t`). Use `-?` or `--help` for help with `init`.

`ssync sync` is deprecated and still runs `ssync push`. Existing `from` and `to` settings map to `local` and `remote`. The deprecated `after_sync` command runs only after uploads. Use `after_push` instead. New keys take precedence, including an empty `after_push`. Running `ssync init` adds missing new keys using the corresponding legacy values.

Run `ssync --help` to list commands or `ssync <command> --help` to see command options.
