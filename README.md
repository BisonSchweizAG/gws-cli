<div align="center">
  <img src="icon/icon.svg" alt="GWS Icon" width="100"/>
</div>

# gws - Google Cloud Workstation CLI

A command-line tool to manage Google Cloud Workstations.

## Description

`gws` is a utility to simplify the management of Google Cloud Workstations. It provides commands to start, stop, and
connect to your workstation, as well as manage your configuration.

## Installation

You can install `gws` by downloading a binary from
the [latest release](https://github.com/BisonSchweizAG/gws-cli/releases/latest) or via Go using `go install`:

```bash
go install github.com/bisonschweizag/gws-cli@latest
```

### Verifying release artifacts

Release archives are published with [SLSA build provenance](https://slsa.dev/) attestations. Verify a downloaded
archive with the [GitHub CLI](https://cli.github.com/):

```bash
gh attestation verify gws_<version>_<os>_<arch>.tar.gz --repo BisonSchweizAG/gws-cli
```

The `checksums.txt` file is additionally signed with [cosign](https://github.com/sigstore/cosign) (keyless):

```bash
cosign verify-blob checksums.txt \
  --bundle checksums.txt.sigstore.json \
  --certificate-identity-regexp '^https://github.com/BisonSchweizAG/gws-cli/' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

## Usage

### Global Flags

Every command supports these global flags:

| Flag       | Description                                                           |
|------------|-----------------------------------------------------------------------|
| `--config` | Path to the configuration file (default: `~/.config/gws/config.yaml`) |
| `--ctx`    | The context to use instead of the current one                         |

### Commands

#### `gws setup`

Create or update `config.yaml` by running an interactive setup wizard.

```bash
gws setup
```

#### `gws start [context]`

Start the workstation for the given or current context.

```bash
gws start
gws start my-workstation
gws start --boost my-boost-config
```

| Flag      | Description                    |
|-----------|--------------------------------|
| `--boost` | The boost config to run        |

#### `gws stop [context]`

Stop the workstation for the given or current context.

```bash
gws stop
gws stop my-workstation
gws stop --all
```

| Flag    | Description            |
|---------|------------------------|
| `--all` | Stop all workstations  |

#### `gws restart [context]`

Restart the workstation for the given or current context.

```bash
gws restart
gws restart my-workstation
gws restart --boost my-boost-config
```

| Flag      | Description                    |
|-----------|--------------------------------|
| `--boost` | The boost config to run        |

#### `gws status`

List all configured workstations with their current state. Alias: `st`.

```bash
gws status
gws status -o wide
gws status -o detail
```

| Flag           | Description                          |
|----------------|--------------------------------------|
| `-o, --output` | Output format: `wide` or `detail` |

#### `gws list`

List all cloud workstations in the current context. Aliases: `ls`, `ps`.

```bash
gws list
gws list -o wide
gws list -s name
gws list -f john
gws list -r
gws ps
```

| Flag            | Description                                                                                            |
|-----------------|--------------------------------------------------------------------------------------------------------|
| `-o, --output`  | Output format: `wide`                                                                                  |
| `-s, --sort`    | Sort by column: `name`, `user`, `project`, `config`, `state`, `last-started` (default: `last-started`) |
| `-f, --filter`  | Filter workstations by name or user (case-insensitive)                                                 |
| `-r, --running` | Show only running workstations (automatic when using `ps` alias)                                       |

#### `gws tunnel [context]`

Create an SSH tunnel to the workstation.

```bash
gws tunnel
gws tunnel my-workstation
gws tunnel -p 2222
gws tunnel --restart
gws tunnel --boost my-boost-config
```

| Flag                    | Description                                                       |
|-------------------------|-------------------------------------------------------------------|
| `-p, --local-host-port` | The local host port to open (default is the port from the config) |
| `--check-token`         | Enable periodic token check (default: `true`)                     |
| `--restart`             | Restart the workstation before opening the tunnel                 |
| `--boost`               | The boost config to run                                           |

#### `gws jetbrains-gateway`

Apply the `jetbrainsGateway` settings from the config without opening a tunnel. It sets `downloadDestination`
(Windows only), sets the latest installed JetBrains Gateway version to No proxy (unless `skipNoProxyCheck` is `true`),
and logs the result of each task. Use `--all` to process every installed version instead of only the latest, or `--check`
to report mismatches without modifying proxy settings or the Windows registry.

```bash
gws jetbrains-gateway
gws jetbrains-gateway --all
gws jetbrains-gateway --check
```

| Flag      | Description                                                          |
|-----------|----------------------------------------------------------------------|
| `--all`   | Check or update all installed JetBrains Gateway versions             |
| `--check` | Only check settings; do not modify proxy settings or registry values |

#### `gws launch [context]`

Open the default web URL of the cloud workstation in your browser.

```bash
gws launch
gws launch my-workstation
gws launch -p 8080
```

| Flag         | Description                                 |
|--------------|---------------------------------------------|
| `-p, --port` | The workstation port to use (default: `80`) |

#### `gws dashboard [context]`

Open the Google Cloud workstations dashboard of the context's project in your browser.

```bash
gws dashboard
gws dashboard my-workstation
gws dashboard --ctx my-workstation
```

#### `gws up`

Upload files and directories to the workstation as defined in the context configuration.

```bash
gws up
gws up my-workstation
```

#### `gws down`

Download files and directories from the workstation as defined in the context configuration.

```bash
gws down
gws down my-workstation
```

#### `gws ctx [context]`

Switch the current context. If no context is provided, an interactive selection is shown.

```bash
gws ctx
gws ctx my-workstation
gws ctx --current
```

| Flag        | Description                       |
|-------------|-----------------------------------|
| `--current` | Print the current active context  |

#### `gws scripts win-reconnect-ssh [context]`

Generate a Windows SSH reconnect script.

```bash
gws scripts win-reconnect-ssh
gws scripts win-reconnect-ssh -s
gws scripts win-reconnect-ssh -o ./reconnect.bat
gws scripts win-reconnect-ssh -s -c
```

With `-c` the script connects with `ssh <host>`, so port, user, key and forwarding come from the ssh config entry
generated by [`gws scripts ssh-config`](#gws-scripts-ssh-config-context). The known hosts file is still passed with
`-o UserKnownHostsFile`, since Windows OpenSSH ignores it in the ssh config. `-n` selects a host other than the context
name, e.g. the one passed to `ssh-config -n`.

| Flag                   | Description                                                                                                        |
|------------------------|--------------------------------------------------------------------------------------------------------------------|
| `-o, --output`         | Output file (default: stdout)                                                                                      |
| `-s, --save`           | Save the script to the default config location                                                                     |
| `-x, --forward-x11`    | Enable trusted X11 forwarding (`ssh -Y`), see [X11 forwarding](#x11-forwarding)                                    |
| `-c, --use-ssh-config` | Run `ssh <host>` with the host of the [ssh config](#gws-scripts-ssh-config-context) instead of user, host and port |
| `-n, --name`           | ssh config host used with `-c` (default: context name)                                                             |

#### `gws scripts bash-reconnect-ssh [context]`

Generate a Bash SSH reconnect script.

```bash
gws scripts bash-reconnect-ssh
gws scripts bash-reconnect-ssh -s
gws scripts bash-reconnect-ssh -o ./reconnect.sh
gws scripts bash-reconnect-ssh -s -c
```

With `-c` and `-n` the script works as described for [`win-reconnect-ssh`](#gws-scripts-win-reconnect-ssh-context).

| Flag                   | Description                                                                                                        |
|------------------------|--------------------------------------------------------------------------------------------------------------------|
| `-o, --output`         | Output file (default: stdout)                                                                                      |
| `-s, --save`           | Save the script to the default config location                                                                     |
| `-x, --forward-x11`    | Enable trusted X11 forwarding (`ssh -Y`), see [X11 forwarding](#x11-forwarding)                                    |
| `-c, --use-ssh-config` | Run `ssh <host>` with the host of the [ssh config](#gws-scripts-ssh-config-context) instead of user, host and port |
| `-n, --name`           | ssh config host used with `-c` (default: context name)                                                             |

#### `gws scripts ssh-config [context]`

Generate an SSH config entry for the current workstation, or the selected context.

```bash
gws scripts ssh-config
gws scripts ssh-config -gws scripts ssh-config -o ~/.ssh/config.d/gws-my-context
gws scripts ssh-config -s --update-ssh-config
```

| Flag                  | Description                                                    |
|-----------------------|----------------------------------------------------------------|
| `-o, --output`        | Output file (default: stdout)                                   |
| `-s, --save`          | Save the snippet to `~/.ssh/config.d`                           |
| `-u, --update-ssh-config` | Add `Include config.d/*` to `~/.ssh/config` if it is missing |
| `-a, --forward-agent` | Add `ForwardAgent yes` to the generated snippet                 |
| `-x, --forward-x11`   | Add `ForwardX11 yes` and `ForwardX11Trusted yes` to the generated snippet |
| `-n, --name`          | Host name of the generated snippet (default: context name)      |

The generated snippet is written to stdout by default. With `-s` the file is saved as `gws-<context>` in
`~/.ssh/config.d`. Files created with `-o` or `-s` use permissions `0600`.

For snippets in `~/.ssh/config.d` to be picked up by `ssh`, the main `~/.ssh/config` must include that directory. The
command never changes `~/.ssh/config` on its own: if the include is missing, a warning is printed. Use
`--update-ssh-config` to prepend `Include config.d/*` to `~/.ssh/config`. An already present include of a `config.d`
directory is left untouched.

#### X11 forwarding

With `-x, --forward-x11` GUI apps started on the workstation open as windows on your machine. This needs:

- **On the workstation:** `X11Forwarding yes` in `/etc/ssh/sshd_config` and `xauth` installed.
- **On Linux:** a running X server or XWayland session, which desktop sessions already provide.
- **On macOS:** [XQuartz](https://www.xquartz.org/).
- **On Windows:** an X server such as [VcXsrv](https://github.com/marchaesen/vcxsrv) or X410 listening on
  `localhost:0`, see [VcXsrv on Windows](#vcxsrv-on-windows). The Windows reconnect script sets
  `DISPLAY=localhost:0.0` if it is unset. With the ssh config snippet, set it yourself once:
  `setx DISPLAY localhost:0.0`.
- **From WSL:** WSLg already provides an X server, so run `ssh` from inside WSL. To reach a tunnel started by
  `gws.exe` on Windows, enable mirrored networking (`networkingMode=mirrored` in `.wslconfig`) or run `gws` inside WSL.

X11 needs many round trips through the tunnel, so heavy apps (browsers, Electron, IDEs) can
feel slow. For those, a remote desktop such as Xpra or VNC over a forwarded port works better.

##### VcXsrv on Windows

Install VcXsrv with winget, or download the installer from the
[releases page](https://github.com/marchaesen/vcxsrv/releases):

```shell
winget install marha.VcXsrv
```

Start it before you connect:

```shell
"C:\Program Files\VcXsrv\vcxsrv.exe" :0 -multiwindow -ac
```

| Argument       | Description                                                                         |
|----------------|-------------------------------------------------------------------------------------|
| `:0`           | Display number 0, matching `DISPLAY=localhost:0.0`                                  |
| `-multiwindow` | Show each remote window as its own Windows window instead of one big root window    |
| `-ac`          | Disable access control, so the X server accepts connections without an xauth cookie |

`-ac` is required: Windows OpenSSH has no `xauth`, so it forwards a fake cookie (`ssh -v` shows
`No xauth data; using fake authentication data for X11 forwarding`), which VcXsrv rejects unless access control is
off. With `-ac`, any program that can reach the X server can draw windows and read your keystrokes there. ssh connects
over `localhost`, so deny the Windows Firewall prompt on first start to keep the X server unreachable from the network.

The XLaunch wizard sets the same options: choose *Multiple windows*, display number `0`, and tick
*Disable access control*.

To start VcXsrv at login, press `Win+R`, open `shell:startup` and create a shortcut there with the command above as
its target. VcXsrv then runs in the tray.

Check the setup: connect with `ssh -Y` or the generated config, then run `echo $DISPLAY` on the workstation; it prints
`localhost:10.0` or a higher display number. `xeyes` (package `x11-apps`) should open a window on Windows.

#### `gws login`

Authenticate with Google Cloud using a simple text-based flow. This command prints an authorization URL to the terminal and waits for you to paste the authorization code. It does not require a browser or TUI, making it suitable for Termux and other headless environments.

```bash
gws login
```

#### `gws logout`

Log out and remove the stored Google access token.

```bash
gws logout
```

#### `gws update`

Update `gws` to the latest release from GitHub.

```bash
gws update
gws update --check
gws update --force
```

| Flag      | Description                                                                 |
|-----------|-----------------------------------------------------------------------------|
| `--check` | Only check whether a newer version is available                             |
| `--force` | Install the latest release even if it is not newer (or this is a dev build) |

## Configuration

`gws` is configured using a YAML file (default: `~/.config/gws/config.yaml`). You can use the `gws setup` command to
create an initial configuration.

The configuration file can contain multiple contexts. Each context defines the connection details for a specific
workstation.

### `config.yaml` example

```yaml
currentContext: my-workstation
contexts:
  my-workstation:
    host: localhost
    port: 2222
    user: user
    icon: 🏠
    privateKeyFile: /path/to/your/private/key
    knownHostsFile: /path/to/your/known_hosts
    postConnectCommand: # open 'GWS' profile in a new Windows Terminal Tab
      - 'wt'
      - '--window=0'
      - '--profile=GWS'
    gcloud:
      project: my-project
      account: user@example.com
      region: a-region
      cluster: my-cluster
      config: my-workstation-config
      name: my-workstation
    dirs:
      - path: /home/user/.ssh
        permissions: "0700"
    files:
      - sourcePath: /path/to/your/file
        path: /home/user/file
        permissions: "0644"
        direction: up
chromeBrowser:
  executablePath: C:\Program Files\Google\Chrome\Application\chrome.exe
  profileDirectory: Profile X
jetbrainsGateway:
  downloadDestination: C:\workspace\Jetbrains-Programs\JetBrainsClientDist
  skipNoProxyCheck: false
  checkAllNoProxyVersions: false
```

### Configuration Options

- `currentContext`: The name of the currently active context.
- `contexts`: A map of contexts.
    - `<context-name>`:
        - `host`: The hostname or IP address of the workstation.
        - `port`: The port to connect to.
        - `user`: The username to use for the SSH connection.
        - `icon`: Optional emoji displayed before the context name in the TUI and status output.
        - `privateKeyFile`: The path to the private key for the SSH connection.
        - `knownHostsFile`: The path to the known hosts file for the SSH connection.
        - `postConnectCommand`: Optional command and arguments to start after the tunnel is opened. The first item is
          the executable, and the remaining items are passed as arguments.
        - `gcloud`: The Google Cloud configuration.
            - `project`: The Google Cloud project.
            - `account`: The Google Cloud account (email, optional).
            - `region`: The Google Cloud region.
            - `cluster`: The Google Cloud cluster.
            - `config`: The workstation configuration.
            - `name`: The name of the workstation.
        - `dirs`: A list of directories to create on the workstation.
            - `path`: The path of the directory.
            - `permissions`: The permissions of the directory.
        - `files`: A list of files to upload to the workstation.
            - `sourcePath`: The path of the local file.
            - `path`: The path of the remote file.
            - `permissions`: The permissions of the remote file.
            - `direction`: The direction (up / down) the file is copied.
        - `stopWorkstationOnExitTunnel`: If set to `true`, stops the cloud workstation when the SSH tunnel exits.
- `sshTimeoutSeconds`: Optional SSH connection timeout in seconds (default: `30`).
- `startTimeoutSeconds`: Optional workstation start timeout in seconds (default: `300`).
- `chromeBrowser`: Optional Chrome browser configuration.
    - `executablePath`: The path to the Chrome executable.
    - `profileDirectory`: The Chrome profile directory to use. (check profile dir by opening `chrome://version` in
      chrome)
- `jetbrainsGateway`: Optional JetBrains Gateway configuration.
    - `downloadDestination`: Optional directory where JetBrains programs are downloaded.
    - `skipNoProxyCheck`: Optional, default `false`. By default `gws tunnel` checks that the latest installed
      JetBrains Gateway version is set to No proxy and prints a prominent warning if it is not (it does not change the
      settings). `gws jetbrains-gateway` sets Gateway to No proxy and backs up existing proxy settings to
      `proxy.settings.xml.bak`; restart Gateway for the change to take effect. Set to `true` to disable both the check
      and the fix.
    - `checkAllNoProxyVersions`: Optional, default `false`. By default, only the latest installed JetBrains Gateway
      version is checked and set to No proxy. Set to `true` to check and set all installed versions.

## Setup in JetBrains Gateway

1. Create a new SSH Connection  
   ![Gateway Homescreen](docs/gateway-ssh-new-home.png "Gateway Homescreen")

2. Configure the SSH Connection

- Username: `user`
- Host: `localhost`
- Port: port configured for your gws context

![Gateway SSH Connection](docs/gateway-ssh-new-connection.png "Gateway SSH Connection")

## Integrate into Windows Terminal

1. Generate an SSH Start Script for Windows

The generated script automatically reconnects to the Workstation if the tunnel is re-opened.

```text
# dry run
gws scripts win-reconnect-ssh

# save the file to %HOME%\.config\gws\win-reconnect-ssh.bat
gws scripts win-reconnect-ssh -s
```

This saves a cmd file in `%HOME%\.config\gws\`.

2. Create a new Profile in Windows Terminal, giving it a name and select the cmd file as executable.
   ![New Windows Terminal Profile](docs/windows-terminal-profile.png "New Windows Terminal Profile")

3. Configure the new profile in the postConnectCommand of your context in `%HOME%\.config\gws\config.yaml`.

```yaml
contexts:
  my-workstation:
    postConnectCommand: # open 'GWS PROD' profile in a new Windows Terminal Tab
      - 'wt'
      - '--window=0'
      - '--profile=GWS PROD'
```

## Windows SmartScreen

On some systems, Windows SmartScreen may block the execution of the gws.exe. To allow the gws to run, verify you have
downloaded it from this repository and verify the file is signed by gws certificate `gws-cli.bison-group.com`.

![SmartScreen Lock](docs/windows-smart-screen.png "SmartScreen Lock")

If this is the case, right-click on the gws.exe file and select `Properties` / `Eigenschaften`.

In the `Properties` / `Eigenschaften` dialog, click on the `Unblock` / `Zulassen` button.

![Unblock](docs/windows-properties.png "Unblock")

## MacOS Binary Unlock

On some systems, MacOS may block the execution of the gws binary. To allow the gws to run, verify you have
downloaded it from this repository. Then you open a terminal and execute the following command, where ```gws``` is the full path to gws binary :

```sudo xattr -d com.apple.quarantine gws```