# Simple Sync

Simple Sync is a small command-line application that uploads directories to a server over SSH.

## Installation

### Windows (PowerShell)

Install Go 1.25 or later, then clone the repository and build `ssync.exe`.

```powershell
git clone https://github.com/Altsync-Technology/Simple-Sync-Go.git ssync-go
cd ssync-go
go build -trimpath -o .\bin\ssync.exe .
```

Go downloads [Toml Config](https://github.com/Altsync-Technology/Toml-Config-Manager-GO), [Kong](https://github.com/alecthomas/kong), and the SSH library during the build. Add the `bin` directory to your PATH. The executable runs on its own.

The server needs a shell, `unzip`, `flock`, and the standard utilities `mktemp`, `cat`, `tail`, `rm`, and `mkdir`. Your SSH account needs write access to `/tmp` and the target directory.

## Usage

Run the following command in your project directory to create `sync.toml`. If you already have a config file, you can skip this step.

```powershell
ssync init
```

Edit the config file to set the server address and the directories you want to sync.

```toml
host = "example.org"
port = 22
username = "deploy"
password = ""
key_path = "~/.ssh/id_ed25519"
passphrase = ""
known_hosts_path = "~/.ssh/known_hosts"

[[targets]]
from = "./some_folder"
to = "/www/abc"
after_sync = ""
```

Use `password` for password authentication or `key_path` for a private key. Set `passphrase` if the key is encrypted. The config file stores these values in plain text.

Run the following command from the same directory to sync your files.

```powershell
ssync sync
```

Both commands accept `-P` followed by a config file or a directory containing `sync.toml`. Relative paths are resolved from the current working directory. Run `ssync --help` to list commands. Use `ssync init --help` or `ssync sync --help` to see their options.

On the first connection, verify the host key fingerprint before entering `y`. Simple Sync also asks before creating a missing target directory.

Add a `[[targets]]` section for each directory. Simple Sync processes them in order and runs each `after_sync` command in the remote directory after extraction. A failure stops the remaining targets. Only use config files you trust.

Simple Sync streams a ZIP archive over SSH without creating a local ZIP file. It skips the active config file, private key and known hosts file. Symbolic links and special files are unsupported.

Concurrent uploads use separate temporary files on the server. Each process locks the target directory while extracting files and running its command. Files with matching names are overwritten. Other files are left in place. Changes already made are kept if extraction or the command fails.
