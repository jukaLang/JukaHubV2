# JukaHub Security

This document describes the security features implemented in JukaHub, including encryption, key management, input validation, and best practices for deployment.

## Reporting a vulnerability

**Do not open a public issue for a security problem.** Use GitHub's private
vulnerability reporting: open
[Security → Report a vulnerability](https://github.com/jukaLang/JukaHubV2/security/advisories/new)
on this repository. Include what you did, what happened, the version
(`JukaHub -v` in the header, or the release tag), and — if possible — a minimal
config or patch that reproduces it.

You will get an acknowledgement and a triage decision (affected: yes/no, plan)
before anything is fixed publicly, and credit in the release notes unless you
prefer to stay anonymous.

## Overview

JukaHub implements several security measures to protect sensitive credentials stored in configuration files and to harden runtime behavior:

- **AES-256-GCM encryption** for API keys and tokens stored in `jukaconfig.json` and the other JSON stores
- **A device-bound key by default**: Windows DPAPI on a PC, and a random `0600` key file under `.userdata/jukahub` on the Smart Pro (mixed with the machine id), created on first run
- **Per-value salts and unique ciphertexts** for the enhanced encryption format (same plaintext encrypts differently each time)
- **Optional custom encryption keys and salt** via `JUKAHUB_CRYPTO_KEY` and `JUKAHUB_CRYPTO_SALT` for scripted installs
- **Key derivation** for custom environment-variable keys using an HKDF-like HMAC-SHA256 expansion, instead of naive padding/truncation
- **Key versioning** for rotation and copy detection (`ENC:<keyID>/<hex ciphertext>`)
- **Encrypted data verification** without exposing plaintext (`VerifyEncryptedData`)
- **Automatic detection** of plaintext secrets with startup warnings (`ConfigValidator.SecurityCheck`)
- **Input validation and sanitization** for custom config strings (`ValidateCustomString` / `SanitizeCustomString`)
- **Secure memory handling** (best-effort key zeroization on exit via the `Cleanup` deferred-cleanup list)
- **Log sanitization** so URLs and query parameters containing tokens are not emitted in logs
- **A curated download allowlist** for every helper and toolbox tool, with stable-name asset matching and no shell on run (see [Toolbox and helper-tool downloads](#toolbox-and-helper-tool-downloads))
- **An in-app posture view** (Tools → Security & trust) that reports plaintext secrets, the storage key in use, package state, open LAN servers and the browser session without leaving the device

## Encryption Architecture

### Supported Encrypted Fields

The following configuration fields should be encrypted:

| Field | Description | Encrypted By Default |
|-------|-------------|---------------------|
| `discord_token` | Discord bot or OAuth token | Yes |
| `groq_api_key` | Groq AI API key | Yes |
| `google_api_key` | Google YouTube API key | Yes |
| `openai_api_key` | OpenAI API key | Yes |
| `anthropic_api_key` | Anthropic API key | Yes |
| `qwen_api_key` | Qwen (DashScope) API key | Yes |
| `openrouter_api_key` | OpenRouter API key | Yes |
| `deepseek_api_key` | DeepSeek API key | Yes |
| `mistral_api_key` | Mistral API key | Yes |
| `perchance_api_key` | Perchance browser user key | Yes |
| `retroachievements.apiKey` | RetroAchievements Web API key | Yes |
| Mail/calendar passwords and tokens | `mailcal.json` | Yes |
| Steam, Plex, Navidrome, NAS, WebDAV, Home Assistant and itch.io credentials | their JSON stores | Yes |

The startup migration seals plaintext values whose names are credentials and
re-encrypts anything left under the old built-in key. A value from another
device is not opened: the affected field is cleared and a notice says which
secret to enter again.

### Encryption Format

Encrypted values use the format: `ENC:<keyID>/<hex-encoded ciphertext>`

Example (illustrative only — replace with your own value):
```
"groq_api_key": "ENC:device-1a2b3c4d/00112233445566778899aabbccddeeff..."
```

The `keyID` prefix enables future key rotation support. Legacy format `ENC:<hex>` is also supported for backward compatibility.

The enhanced format uses per-value random nonces, so identical plaintext values produce different ciphertexts even under the same device key.

### Authentication wrapper

For additional defense-in-depth, an HMAC-verified wrapper is available:

```
"ENC:AUTH:<keyID>/<hex>:<hmac hex>"
```

This lets the player detect tampering with the encrypted blob itself, not just GCM authentication.

### Setting a secret from the command line

The player can encrypt a value with exactly the key it will use at runtime, so
the result can be prepared on a PC and copied to the handheld:

```bash
# Reads the token from stdin so it never lands in shell history.
./JukaHub -set-secret discord_token

# Verify every encrypted value in the config (never prints plaintext).
./JukaHub -check-secrets
```

`-set-secret discord_token` writes `channel_profile.token`;
`-set-secret discord_channel` writes the (unencrypted) channel id; any other
name is stored under `variables`. Use `-config <file>` to target a config other
than `jukaconfig.json` in the current directory. If `JUKAHUB_CRYPTO_KEY` or
`JUKAHUB_CRYPTO_SALT` are set, they must be set the same way when the player
runs, or the value will not decrypt.

The device key is created on first use. A config prepared with `-set-secret` on
one device therefore does **not** open on another unless both devices run with
the same `JUKAHUB_CRYPTO_KEY`; the other device clears the unreadable secret and
asks for it. Run `-set-secret` on the device that will use the value, or copy
the key store with the config when that is deliberate (and keep it private).

## Encryption Key Management

### The Device Key (Default)

No environment variable is needed. On first use JukaHub creates a random
32-byte key and stores it where the platform protects it:

- **Windows**: `%APPDATA%\JukaHub\secret.key`, sealed with DPAPI (the same user
  on the same machine can unseal it; a copied file on another PC cannot).
- **Linux/TrimUI**: `.userdata/jukahub/secret.key` on the card, mode `0600`.
  The application's normal `Apps/JukaHub` folder is not used: `.userdata` is
  hidden from the Files screen and the file servers. The raw key is mixed with
  `/etc/machine-id`, so copying the card to another unit changes the AES key.

On a desktop Linux the file lives in `$XDG_CONFIG_HOME/JukaHub/secret.key`
(or `~/.config/JukaHub/secret.key`). `JUKAHUB_SECRET_KEY_FILE` names an explicit
key file for scripted installs and tests; it is not needed for normal use.

### Setting a Custom Encryption Key

For reproducible deployments, set the `JUKAHUB_CRYPTO_KEY` environment variable:

```bash
# Generate a strong random 32-byte key (64 hex characters)
export JUKAHUB_CRYPTO_KEY="$(openssl rand -hex 32)"

# Or on Windows (PowerShell)
$env:JUKAHUB_CRYPTO_KEY = [System.Convert]::ToHex([System.Security.Cryptography.RandomNumberGenerator]::GetBytes(32))
```If you pass a 64-character hex value, the player uses it directly as the AES-256 key. If you pass a shorter or non-hex value, the player derives a 32-byte key from it with an HKDF-like HMAC-SHA256 expansion and the configured salt. An environment key takes precedence over the device store and is never written to it.

### Key Salt

You can also set `JUKAHUB_CRYPTO_SALT`. If unset, the player uses a built-in salt. For production, set a strong random salt the same way you set the key.

### Key ID recorded in the config

With the device key, the ID is `device-<8 hex of sha256(key)>` (a fingerprint, never key bytes). When a custom environment key is used, it is `env-<8 hex of sha256(key)>` or `env-derived` (values written before 2026-11-17 carry the key's first 8 hex characters until they are saved again). The built-in fallback uses `default-v3-enhanced`. The ID is embedded in every encrypted value so a copied config can name the device that wrote it and be asked for its secrets again.

### Key Requirements

- **Length**: Exactly 32 bytes (256 bits for AES-256)
- **Format**: Hex-encoded (64 characters) preferred for direct use; otherwise the value is treated as a passphrase and derived
- **Storage**: The device key is stored in the platform keystore/key file described above; a custom key is stored securely (environment variable, secrets manager, CI secret store, etc.)

### Built-in Fallback (Not Recommended for Production)

The old built-in derived key remains only as a migration path and as an
availability fallback when the device key store cannot be created (a read-only
card, or a Windows profile that refuses DPAPI). It is **NOT secure** because its
derivation secret is compiled into the binary and is the same on every install.

When the fallback is active, a warning is logged at startup and
`ConfigValidator.SecurityCheck` reports it. Values written with it are re-sealed
with the device key on the next successful start.

## Encryption Functions

### Go API

```go
import "player" // or your package path

// Encrypt a plaintext value (random nonce per call)
encrypted, err := EncryptString("my-secret-api-key")
// Result: "ENC:device-1a2b3c4d/a1b2c3d4..."

// Encrypt with audit logging (recommended for config fields)
encrypted, err := EncryptAPIToken("my-key", "groq_api_key")

// Decrypt an encrypted value
decrypted, err := DecryptString(encrypted)
// Result: "my-secret-api-key"

// Decrypt with audit logging
decrypted, err := DecryptAPIToken(encrypted, "groq_api_key")

// Verify encrypted data without exposing plaintext
valid := VerifyEncryptedData(encrypted)
```

### Encryption Details

- **Algorithm**: AES-256-GCM (authenticated encryption)
- **Nonce**: Random 12 bytes per encryption (cryptographically secure RNG)
- **Key derivation**: HKDF-like HMAC-SHA256 expansion from the configured secret and salt
- **Output**: Hex-encoded nonce + ciphertext with key ID prefix

## Security Validation

JukaHub includes a `ConfigValidator.SecurityCheck()` method that scans for potential security issues:

```go
validator := NewConfigValidator()
warnings := validator.SecurityCheck(config)
for _, warning := range warnings {
    log.Printf("Security Warning: %s", warning)
}
```

### Detected Issues

The security check warns about:

1. **Plaintext secrets**: API keys stored without encryption
2. **User Discord tokens**: Using user token type instead of bot tokens
3. **Default encryption key**: Using the compiled-in default instead of a custom key

### Input validation and sanitization

`ConfigValidator` also exposes helpers for user-supplied config strings:

- `ValidateCustomString(value, fieldName)` returns warnings for suspicious patterns (injection-like sequences, path traversal, embedded secrets, control characters).
- `SanitizeCustomString(value)` returns a safer version for logging/display.

Use these before rendering user content, building shell commands, or logging config values.

## Secure Memory Handling

JukaHub implements best-effort secure memory handling:

- Encryption keys are zeroized on program exit via the `Cleanup` deferred-cleanup list
- Decrypted values are eligible for garbage collection after use
- Note: Go's garbage collector may create copies, so this is not a guarantee

For high-security scenarios, consider:

- Using a secrets manager instead of config files
- Running with minimal privileges
- Using OS-level memory locking where available

## Best Practices

### Development

1. **Never commit secrets to version control**
   - Add `jukaconfig.json` to `.gitignore` if it contains real secrets
   - Use placeholder values in committed configs

2. **Use a throwaway device key for testing**
   - A development checkout can create its own device key on first run
   - Delete `%APPDATA%\JukaHub\secret.key` (or the card's
     `.userdata/jukahub/secret.key`) to start fresh; the old values then need
     entering again
   - Don't deploy with the built-in fallback active

3. **Rotate keys periodically**
   - Generate a new key with `openssl rand -hex 32`
   - Generate a matching salt with `openssl rand -hex 32`
   - Re-encrypt all secrets with the new key/salt
   - Update the environment variables

### Production Deployment

1. **Set a strong encryption key**
   ```bash
   export JUKAHUB_CRYPTO_KEY="your-64-char-hex-key-here"
   export JUKAHUB_CRYPTO_SALT="your-64-char-hex-salt-here"
   ```

2. **Encrypt all API keys before deploying**
   - Use the encryption functions to encrypt keys
   - Store only encrypted values in config files

3. **Restrict config file permissions**
   ```bash
   chmod 600 jukaconfig.json
   ```

4. **Use environment-specific configs**
   - Different keys (and salts) for dev/staging/production
   - Never copy production configs to development

5. **Monitor security warnings**
   - Check logs for security warnings at startup
   - Address plaintext secret warnings promptly

### Discord Integration

When configuring Discord:

1. **Use bot tokens when possible**
   - Bot tokens are scoped to the bot's permissions
   - User tokens may have broader access

2. **Store tokens encrypted**
   - If your deployment stores config values with the built-in encryption helpers, keep those values encrypted
   - Verify any stored secret you care about is not left as plaintext in config
   - Rotate any token that has ever been committed: the default key is built
     into the binary, so a ciphertext in a public repository is as good as
     plaintext. Use `-set-secret` with a fresh token and never commit the result
     if it points at your own bot.

3. **Limit bot permissions**
   - Only grant necessary permissions
   - Use the principle of least privilege

### Transport and network security

- Outbound HTTP requests use HTTPS only for configured endpoints (GitHub API, update checks, tool downloads).
- GitHub API calls set a descriptive `User-Agent`, the `Accept` header for the intended API version, and respect `429`/`Retry-After` rate limiting.
- Updates and package archives are checksum-verified against signed metadata before use (see Patch, below).

### FTP server

**Tools → Network tools → FTP server** is for a quick copy at home. It is
opt-in, plaintext, and narrowed to what a copy needs (`ftp_server.go`):

- **Authentication** — the account `juka` with a 16-character password from
  `crypto/rand`, new on every start, shown on the device only and never
  published as a custom variable or logged; compared through a salted
  HMAC-SHA256 digest in constant time. There is no anonymous login. A wrong
  password waits two seconds for its answer, the third closes the connection,
  and ten from one address within ten minutes lock that address out for ten
  minutes. A connection that has not signed in is dropped a minute after it
  connected, however many commands it sends; lockouts are cleared when the
  server starts again with a new password.
- **What it shares** — `/` is a read-only list of the card's user folders
  (`Roms`, `BIOS`, `Saves`, `States`, `Screenshots`, `Imgs`, media folders,
  `Downloads`) plus JukaHub's downloads and `PhoneDrop` (uploads from the
  phone companion); on a computer, the `shared` folder next to the app.
  `Apps` (JukaHub and its data), `Emus`, `RetroArch`, `PortMaster` and
  `System` hold programs the device runs and are never shared, and inside the
  shares `Roms/Ports` (PortMaster scripts the Ports panel runs) and the
  folders of game profiles are read-only over FTP — change them over SFTP.
  Each share is opened as an `os.Root`, so `..`, absolute paths and symlinks
  cannot leave it; top-level folders that are symlinks are skipped.
- **Data connections** — passive only (no `PORT`, so no FTP bounce), and a
  data connection is accepted only from the control connection's address.
  Stopping the server also closes transfers in flight and passive ports still
  waiting for a connection.
- **Plaintext** — the password and files cross the network unencrypted; the
  panel says to use SFTP on a network the user does not trust.

### SSH/SFTP server

The Tools panel can start an SSH server that exposes files over SFTP. It is
opt-in and stops when the app closes. It shares the SD card on the handheld
and the home folder on a computer; the whole Linux file system only behind the
**Share whole system…** switch on its panel (two presses, this run only) or
`ssh_full_root` / `JUKAHUB_SSH_FULL_ROOT=1`. Its security model:

- **Authentication** — one account, `juka`, with a 16-character password
  generated from `crypto/rand` on every start and shown only on the device. It
  is never published as a custom variable (which would persist it in
  `jukauser.json`) and never logged. Optional OpenSSH public keys are read from
  `ssh_authorized_keys` in the app data folder. `MaxAuthTries` is 3 and at most
  4 connections are open at once, so online guessing is not practical.
- **SFTP only** — the server accepts the `sftp` subsystem and refuses shell,
  exec, pty, environment, agent-forwarding and global requests. Port forwarding
  and tunnels are therefore unavailable, even for an authenticated client.
- **Path confinement** — client paths are POSIX paths rooted at `/`; each
  component is joined to the local root and `..` is removed before the join.
  Symlinks are resolved and must still point inside the root, so a link planted
  on the SD card cannot expose `/etc/shadow`. Writes through dangling links are
  refused, and creating hard or symbolic links over SFTP is rejected.
- **Host key** — an Ed25519 host key is generated on first start and stored as
  `ssh_host_ed25519_key` (mode `0600`) in the app data folder. The SHA256
  fingerprint is shown in the terminal (`ssh status`), so a client warning can
  be verified and a changed host key noticed.
- **Least privilege** — the server runs as the JukaHub process user, not root.
  Set `JUKAHUB_SSH_READONLY=1` (or `ssh_readonly` in the config) to refuse all
  writes, and `JUKAHUB_SSH_ROOT` to expose one folder of your choice.

As with FTP, the server is meant for a trusted home network. A leaked password
is valid until the server is restarted; restart it from Tools to rotate.

Both servers switch themselves off (`fileserver_guard.go`) after 15 minutes
without a file operation — keepalives (FTP `NOOP`, `PWD`, `TYPE`, `SYST`,
`FEAT` and the like) do not count — and when the device's address or Wi-Fi
network changes or it loses its address (seen on two checks 15 seconds apart),
with a toast that says why; if that check itself fails, both servers stop. The Network tools
page lists every connected client, since when, and what it is transferring.

### Live Builder (the web builder's receiver)

The web builder pushes designs to a running JukaHub over HTTP on port 8422
(`livebuilder.go`). It is off on the handheld until **Settings → Network →
Live Builder** turns it on, and it switches itself off after 30 minutes
without a paired request. On a PC it is on by default but listens on that
computer only (`127.0.0.1` and `[::1]`), where the builder usually runs;
`JUKAHUB_LIVE_LAN=1` or the `liveBuilderLAN` setting opens it to the network.
`JUKAHUB_LIVE_BUILDER=0` or `1` overrides the switch. Its security model:

- **Pairing code** — six digits from `crypto/rand` (never the code it
  replaces, and never the one early builds published in the repository: a
  code file holding it is replaced at start), stored in
  `.livebuilder-code` (mode `0600`, git-ignored, written without a `.bak`)
  and shown on the device's own screen only: the Settings row and the toast
  when the switch is turned on (the automatic start-up toast says where to
  find it, not what it is). It is never on the status page, in a log, in the
  notification history or in a diagnostics bundle. It travels in the
  `X-Live-Builder-Code` header only; a `?code=` in the URL is ignored, and
  the builder never sends a saved code to an address that a link supplied.
  **New pairing code** in Settings replaces it at once.
- **Guessing** — five wrong codes within a minute lock the sender out for
  five minutes (HTTP 429 with `Retry-After`; the code is not even compared),
  counted per IPv4 address and per IPv6 /64. Twenty wrong codes from anyone
  pause pairing for a minute and replace the code, so a guess that was
  getting close starts again. The check, the comparison and the count happen
  under one lock, and a request without a code is not counted.
- **Browsers** — only the builder's origins get CORS answers:
  `https://generate.jukalang.com`, a copy served from `localhost`,
  `127.0.0.1` or `[::1]` on any port, and the origins listed in
  `JUKAHUB_LIVE_ORIGINS`; any other `Origin` is refused with 403. A request
  must name the device by an IP address, `localhost`, a `.local` name or its
  own host name, which defeats DNS rebinding. The status page cannot be
  framed and carries nothing private.
- **What a push may not hide** — a design with two keys that differ only in
  letter case (`trigger` and `Trigger`) is refused with 422: the player reads
  either spelling, so the checks could see one design and the device another.
  Every check runs on the exact bytes that will be saved.
- **Designs that do more** — a push is held, not applied, when it can do
  something the device's design cannot: run a program (`external_app`), a
  Terminal or emulator command (`terminal_run`, `emulator_run`), a yt-dlp
  command line (`yt_search`) or a plugin action; start the FTP or SFTP server;
  bind a text field, switch or text browser to a protected setting, switch
  one from a button or set one outright (commands, tokens, keys, passwords
  and passphrases, credentials, private keys, auth and bearer settings,
  cookies, the chat account, `ssh_full_root`, `tools_path`, autostart, the
  receiver itself, every name the settings export treats as a secret, and
  the settings that say where the smart-home tokens and passwords go:
  `ha_url`, `ha_insecure`, `mqtt_host`, `mqtt_port`, `pihole_url`,
  `router_host`, and the DNS choice that says where every name is looked
  up: `dnsMode`, `dnsServers` — names are compared the way the player
  compares them, and
  any name with a non-ASCII letter counts as protected); change where tools
  run, where the file browser starts or the chat channel; or load anything
  from a network share (`\\host\share`, `//host`, `\??\UNC\host\share`,
  `file:`), which on Windows would send the user's login hash to that host.
  It waits in `jukaconfig.json.pending` while the device asks its owner. The
  card says first to apply it only if the owner made it, then shows up to two
  reasons that fit whole; **Everything it can do** is always offered and
  pages through every reason whole, with control and direction-changing
  characters made visible. **Keep the current design** is focused and
  presses within a second of the card appearing are ignored. Only **Apply
  this design** writes it, after backing up the current one, and only if the
  file still has the SHA-256 that was checked. While a design waits, every
  other push gets 409; only the same design sent again, byte for byte as it
  was sent, hears that it still waits. What the device's design can already
  do is not asked about again, so re-pushing an approved design goes
  straight through. A waiting design is deleted the next time the receiver
  starts.
- **Secrets stay on the device** — a pull replaces the values of protected
  settings, anything stored encrypted (`ENC:`) and the chat token with
  `<kept on device>`; a push puts the device's own value back wherever that
  placeholder returns (and drops it where the device has none), so pulling and
  pushing never reveals, wipes or changes a secret. What the answer to a push
  says — the reasons a held design waits for, the validator's advice — is
  worked out from the design as it was sent, placeholders and all, against
  the device's design as a pull shows it, so it never quotes a value kept on
  the device; only the owner's card on the device shows the real values.

## Patch / signed repositories

The Patch tool uses an Ed25519-signed repository index. The verification public key is embedded in the player (`patch_signed.go`), and every package archive is SHA-256-verified against the signed index before install. HTTPS alone is never treated as authenticity.

The signing private key lives only in the offline repository tooling:

```
PATCH_SIGN_KEY=<hex private key> go run ./tools/build-patch-repo --src ./patch-packages --out ./patch-repo
```

## Toolbox and helper-tool downloads

JukaHub fetches two kinds of files itself: the helper tools it needs to play
media (`yt-dlp`, `ffmpeg`, `ffprobe`) and the tools a user installs
from **Tools → Toolbox** (`jq`, `rclone`, `ripgrep`, `fd`, `pandoc`, `age`,
`yq`, `fzf`, `bat`, `zoxide`, `croc`, `qrcp`, `kopia`, and the scanners
`naabu`, `httpx`, `dnsx`).

**What bounds a download**

- **An allowlist, in code.** A URL only ever comes from the latest release of a
  repo listed in `allowedToolRepos` (`player/tools.go`). There is no free-text
  repo name and no URL field anywhere in the UI: adding a tool is a code change
  that gets reviewed like any other.
- **A catalog, for the toolbox.** `player/toolbox.go` names every installable
  tool and the exact asset patterns for each platform. An id that is not in the
  catalog cannot be installed, and a platform with no pattern is refused with a
  message instead of a download that can never work.
- **Stable-name matching.** Asset names are matched on platform and archive
  tokens, never on a version. Checksum, signature and release-note side-cars
  (`.sha256`, `.sig`, `.asc`, `.txt`, `.json`) are never picked, so a token match
  cannot hand the downloader a hash file by mistake.
- **The same streamer as everything else.** Downloads are HTTPS, capped at
  512 MB, refused below 4 KB (a truncated file), staged inside the tools folder
  (never `/tmp`, which is a small tmpfs on the handheld), and unpacked with the
  entry checks that keep an archive from writing outside its destination.
- **A direct exec, never a shell.** Running a tool builds an argument vector:
  quotes group words, and `;`, `|`, `&&`, `*` and `$()` reach the tool as
  literal text. The installed binaries live in `required/` next to the app and
  are also on `PATH` for Power tools → Script snippets.

**What is *not* verified, and why that is a conscious trade**

Helper and toolbox binaries are **not** checked against an upstream hash or
signature. The Patch / package path does verify (see below) because it ships its
own signed index; these tools publish releases with their own hashes and
signatures, and pinning those would mean maintaining a second signed index that
has to follow ten upstream release cadences. The trust boundary is therefore:
GitHub TLS, the upstream project's release process, and this repo's allowlist.
If that is not enough for a given deployment, install the binaries yourself and
copy them into `required/` — JukaHub uses a present file and never overwrites it.

**Network scanners, and the one thing the app cannot check**

The three scanning tools are ordinary catalog entries with one extra rule: a run
is refused until the user has acknowledged, once, that a scan sends traffic to
hosts other than this device. The first press arms the prompt and the second
records `networkScanAuthorized: true` in `jukauser.json`; every later run of any
scanner goes straight through, and deleting the key brings the prompt back.

Whether a given target is a network the user owns or is allowed to test is not
something the app can verify, and it does not pretend to. This is a
conscience-and-ownership gate, not a technical control, and it is recorded here
as accepted risk rather than implied protection. Nothing in the catalog does OS
fingerprinting or carries an exploit: the scanners report open ports, HTTP
responses and DNS records.

**What the toolbox cannot do**

- Install anything outside the catalog, from a URL, or from a package.
- Replace a running binary: an installed tool is left alone so a launch never
  fails with `ETXTBSY`.
- Run with elevated privileges: the tool runs as the JukaHub user, with the same
  filesystem access the app already has.
- Confirm that a scanned network belongs to the user; that acknowledgement is
  theirs to make.

## The WPE browser download (handheld)

The WPE browser (wpebrowser.go) is not a toolbox tool but a whole app: a
self-contained WPE WebKit build for the TrimUI handhelds, installed into
`Apps/WPE` when a person chooses it. It follows the toolbox's rules with two
differences:

- **One repo, one asset.** `allowedToolRepos` names `matweew/wpe-tsp`, and the
  only asset ever picked matches the release's stable name pattern
  (`WPE-<version>.zip`). There is no free-text repo or URL anywhere in the UI.
- **The download is verified before it is unpacked.** The GitHub release API
  reports a SHA-256 digest for the uploaded file; the installer recomputes the
  file's hash and refuses a mismatch. A release without a digest falls back to
  the toolbox's side-car/checksum rule and is recorded as unverified.
- **A pinned release for first installs.** When GitHub's release API cannot be
  reached (its anonymous rate limit, for one), a first install downloads the
  release named in code, checked against the SHA-256 written beside it.
- **Nothing runs at install time and nothing is asked twice.** The archive is
  unpacked with the entry-checked extractor into a staging folder on the card,
  and the app folder is swapped into place; the browser's own files
  (`settings.conf`, its self-updated `yt-dlp`) survive an update. Launching
  runs the app's own `launch.sh` the way the Apps launcher runs any script —
  the script path and, when a page is handed over, its address are operands,
  never shell code — under the same screen hand-off the game launchers use.
- **Removing asks.** The Settings row's Remove question deletes `Apps/WPE` and
  the browser's data on the internal storage, and refuses while the browser is
  running.

The trust boundary is the same as the toolbox's: GitHub TLS, the upstream
project's release process, and this repo's allowlist — plus the digest check
above, which the toolbox tools do not all have.

## Programs, scripts and downloads (no sandbox)

JukaHub does not sandbox the programs it runs. Scripts (`.sh`), Java programs
(`.jar`, `.java`, `.class`), Windows and Wine programs, plugins, Ports and App
Center launch scripts, game profiles, helper tools and terminal commands all
run as the same user as JukaHub, with the same access to files and the network,
and can start other programs.

On the TrimUI handheld, JukaHub is usually started as root, so these programs
have full system rights. On a Windows or Linux PC they have your user account's
rights. There is no separate security boundary around them.

This matters most for files that come from somewhere else:

- Files received in the chat, saved by the built-in browser, or downloaded from
  an online repository are untrusted input until you decide to trust the sender
  or project.
- **Tools → Security & trust** names the account JukaHub runs as. Its posture
  rows, the second-press notes in Files, and the warnings in dialogs are
  **warnings, not isolation**.
- Signed packages and updates are checked for origin and integrity, but a
  signature only shows who published the code; it does not sandbox it.

A few paths ask for a second A press before running something that may have
been downloaded:

- a `.sh` script or a Java file in Downloads runs on a second press, after a
  toast that says where it came from;
- an executable or script file in Downloads opened through **Open with
  Windows** asks first;
- the first start of each Windows program in a Windows Apps session asks first
  (the built-in Wine Test is skipped).

These checks only slow down an accidental run. They do not stop a program you
start from reading the card, changing files, or using the network. Only run
programs and scripts from people and projects you trust.

## Threat model

A one-page statement of what this build trusts. It is deliberately short: every
row either names the mechanism that carries the risk or says the risk is
accepted.

| Asset | Trusted? | Mechanism |
|---|---|---|
| Secrets in `jukaconfig.json` and the JSON stores | Stored encrypted, key is device-bound | AES-256-GCM, per-value nonces, DPAPI on Windows or a `0600` key file mixed with the machine id on Linux; the built-in fallback is flagged in the posture view |
| App and asset updates | Yes, via signature | Ed25519-signed repository index; SHA-256 per file; rollback copy kept |
| Packages | Yes, via signature | Same signed index, transactional install, digest + signature check before anything is replaced |
| Helper and toolbox tools | Yes, via allowlist + TLS | Curated repos in code, stable-name asset choice, size-capped staging, no shell on run; the network scanners additionally need a one-time acknowledgement before the first run |
| The WPE browser (handheld) | Yes, via allowlist + SHA-256 | One repo in code (`matweew/wpe-tsp`), one asset name pattern, the SHA-256 the GitHub release API reports for the file checked before anything unpacks, entry-checked extraction into `Apps/WPE`, the download question answered in the UI first |
| SD card contents | **No** | It is removable and editable from a PC: config, plugins, ROMs and saves are all data the device did not author |
| Plugins and snippets | **No**, by design | They are programs the user asked to run; they execute with the app's own privileges and a cleared environment |
| Scripts, Java, Windows/Wine programs and launch scripts | **No**, by design | They are programs the user asked to run; they execute with the app's own account and no sandbox — root on the handheld. Downloads get a second-press warning, not isolation |
| Chat downloads, browser downloads and online repositories | **No** | Untrusted until the user trusts the source; saved files are ordinary files that can be opened or run like any other |
| Browser content | **No** | Only `http`/`https` survive link handling; cookies are stored per host; a page's script never gets the secret store |
| LAN file servers (FTP/SFTP) | Trusted-network only | Both need a password generated per start; plain FTP has no encryption and shares only the card's user folders; SFTP has a host-key fingerprint and shares the card; both are off until started, stop after 15 idle minutes or a network change, and are shown in the posture view |
| Emulator processes | Trusted to run | The app waits for them; it never reads their memory except through the explicit memory-scanner feature on the Linux target |

Three consequences worth stating plainly: a config or a plugin read from
someone else's card is hostile input; anything downloaded from the chat, the
browser or an online repository is hostile input until trusted; and a LAN
server left running on an untrusted network is a data-exfiltration path. All
are visible in **Tools → Security & trust** so the state is never a surprise.

## Browser data on the card

The Browser keeps a session across a relaunch, which means cookies are written
to disk. What is stored, and what is not:

- `data/browser-cookies.json`, mode `0600`, one `schemaVersion` and one
  `savedAt` field. Per cookie: host, optional `Domain`, path, name, value, the
  `Secure`/`HttpOnly` flags and the expiry — no addresses, titles or visit times.
- Session cookies are saved on purpose (that is the feature); expired cookies
  are never written and are dropped on load; a page's own sign-out removes it
  from the file; the list is capped at 256 records, sorted so truncation is
  deterministic; a corrupt file costs the session and nothing else.
- **Browser → Forget** empties the jar, deletes the file and reloads the page.
  The toolbar asks twice: the first press arms it and names the count.
- The line under the page says which hosts those cookies belong to, so a saved
  session is visible without a press. It is built from the same records — hosts
  and counts only; no address, path or value ever reaches the screen.
- The page cache (bbolt) holds response bodies, not credentials; the ad-block
  exception list holds hosts only.

## In-app posture view

**Tools → Security & trust** summarises the state this document describes, so a
user does not need a PC to answer "is this device configured sensibly?":

| Row | What it reads | Warns when |
|---|---|---|
| Config secrets | `ConfigValidator.SecurityCheck` | a sensitive key is stored in plaintext |
| Encryption key | the active key's `device-…`, `env-…` or fallback id | the built-in fallback is in use, or a secret needs re-entry |
| Tool downloads | `allowedToolRepos` size | never |
| Packages & patches | `packages.json` count | never |
| File servers | FTP/SFTP listeners | either server is running |
| Browser session | the cookie jar file | never |
| Telemetry | the opt-in flag | never (off by default) |
| App permissions | the account JukaHub runs as | never (its row states that programs are not sandboxed) |
| Threat model & details | this document | never |

The page is read-only: it reports, it never changes a setting. Securing the
device is still `-set-secret`, the Settings rows and the Tools rows the rest of
this document describes.

## Troubleshooting

### Decryption Failures

If decryption fails:

- Verify the encryption key hasn't changed since the value was encrypted
- Check that the encrypted value wasn't modified/truncated in the config file
- Ensure the config file wasn't corrupted or reformatted by another tool
- If you recently rotated keys, make sure old values were re-encrypted with the new key

### "Using built-in encryption key" Warning

This warning means the device key store could not be created and the insecure
built-in key is in use. Check that `%APPDATA%\JukaHub` (or the card's
`.userdata/jukahub`) is writable. For a scripted deployment, set
`JUKAHUB_CRYPTO_KEY` (and `JUKAHUB_CRYPTO_SALT`) the same way for every run;
then re-enter or re-encrypt the secrets.

### Key Rotation

To rotate encryption keys:

1. Generate a new key and salt
2. Set `JUKAHUB_CRYPTO_KEY` and `JUKAHUB_CRYPTO_SALT` to the new values
3. Decrypt all existing values with the old key (you must still have access to the old key)
4. Re-encrypt with the new key
5. Update the config file
6. Restart the application

Note: Key rotation requires access to both the old and new keys during the transition.

## Static-analysis triage (CodeQL)

CodeQL reports on `main` flag path, command, hash and allocation sinks. Every
alert is handled in one of three ways: fixed in code, guarded and covered by a
test (the analyzer cannot see through the helper, so it re-reports the sink),
or accepted by design.

**Fixed in code**

- Paths read from a config value or a scene row are resolved against a known
  root before use: File Explorer navigation and listing, PDF opening, chat file
  attachment, archive extraction and app launch entries (`paths.go`).
- Chat attachments are only read from disk when they are an image below the
  folder the File Explorer attached from (`chatAttachmentRoot` in `chat.go`).
  A path typed into a message, restored from an edited history file or attached
  by a remote room is refused instead of read.
- Archive entries (tool downloads and the Files extraction) are reduced to a
  plain base name or checked to stay below the destination directory, so a
  hostile archive cannot write outside it.
- The Files extraction (`files_extract.go`) writes every member through an
  `os.Root` opened on a fresh staging folder beside the archive and moves the
  result into place only when the whole archive has unpacked, with a rename
  that refuses to replace (`renameat2` `RENAME_NOREPLACE`, `MoveFileEx` without
  `MOVEFILE_REPLACE_EXISTING`). A name with a `..` component, deeper than 64
  folders or longer than 4096 bytes is skipped, a leading slash or drive is
  dropped, each component is cleaned of what FAT and Windows refuse (and
  reserved device names), links, devices and pipes are never created (a tar
  hard link is copied from a file already written), and a member must hold
  exactly the bytes it declares. A zip's central directory is walked header
  by header before archive/zip reads it (the way archive/zip will, so a count
  the end record understates is still seen), capping entries at 200 000 and
  the directory at 64 MB; the declared total, rounded up to the destination's
  clusters (statfs on Linux, `GetDiskFreeSpaceW` on Windows; 128 KiB assumed
  on a FAT/exFAT volume whose cluster cannot be read), must fit the card's free
  space less 32 MB, and on FAT a member of 4 GiB or more is refused before
  anything is written when the archive declares its size (a lone
  `.gz`/`.xz`/`.bz2` does not, and is refused only when the card refuses the
  write); and an `.xz` is not given to the library's xz reader, which
  allocates whatever LZMA2 dictionary a block header asks for: JukaHub reads
  the container itself (`files_extract_xz.go`: header CRCs, checks, index and
  footer verified), refuses a dictionary over 128 MB (and a file whose blocks
  ask for far more dictionary than they unpack to), and hands each block's
  LZMA2 data to `lzma.Reader2` with the size it chose, through a guard that
  reads every chunk header first and refuses properties xz itself refuses
  (lc + lp > 4). An `.xz` whose blocks use the BCJ or delta filters goes to
  7-Zip when one is installed (a `.tar.xz` then comes out as its `.tar`) and is
  refused otherwise. 7z and RAR
  go to 7-Zip (`files_extract_tools.go`) with wildcards off (`-spd`) and the
  output folder as the working folder; 7-Zip lists the archive first, and
  encrypted entries, too many items, more than the free space, symbolic links
  or a listing it cannot give stop it there; the free space is watched while
  it runs; and what it wrote is walked afterwards and held to the same rules.
  Windows' `tar.exe` (RAR, when no full 7-Zip is installed) lists the archive
  first (`tar -tv`) and is held to the same entry cap, link refusal, FAT limit
  and space check; a listing it cannot give stops it. The 7zr.exe fetched on
  Windows is checked against the SHA-256 digest GitHub publishes before it
  takes its name. Extract here never replaces a Windows cloud placeholder (a
  OneDrive/Dropbox Files On-Demand file) of the same name: replacing it would
  delete the cloud copy through the sync client, so the archive's file is kept
  aside and reported. The clusters a folder's own entries take as it grows are
  not counted; the 32 MB margin and the space watch cover them. The sweep of crashed staging folders only removes
  folders that carry its marker file, and no archive entry may be named like
  one. Extract never replaces an existing file; Extract here replaces regular
  files of the same name after a second press, and never the archive itself.
- The Windows-runtime extractor writes nothing through a link the archive
  supplied: member names and link texts are resolved against the extraction
  root, then passed through the prefix test the analyser can follow, and the
  links themselves are created only after the last member has been written
  (`runtimeArchivePath`, `archiveLinkTarget` and `materializeArchiveLinks` in
  `windows_runtime_install.go`).
- The tool name that reaches the log is taken from the scene's own search
  command, before the config-provided `--extractor-args youtube:api_key=…` and
  `--cookies` arguments are appended to the argument list, so no logged string
  is derived from the API key (`executeYouTubeSearch` in `core.go`).
- Slice and map allocations no longer size themselves from a sum of lengths:
  merged search pages (`media_paging.go`), the yt-dlp argument vector
  (`streaming.go`) and the MQTT length-prefixed string (`smart_home.go`) take a
  single length or grow by `append`. The battery reader works in one integer
  type (`readBatteryCounter` in `widgets.go`), which also keeps the charge
  counters from overflowing the `*100` on a 32-bit build.
- `removeTempVideo` only deletes `jukahub-video-*.mp4` files in the player's own
  temp directory; stopping a video no longer removes user media.
- Editing a secret in `jukaconfig.json` rebuilds the byte slice with `append`
  rather than a computed capacity, so the offset math cannot overflow.
- yt-dlp search commands from the scene config run without a shell, and options
  that launch other programs (`--exec`, `--downloader`, `--postprocessor-args`,
  `--update`, ...) are rejected before the process starts.
- The browser's link picker decides by *parsed* scheme: only `http` and `https`
  survive. The old blocklist of `javascript:`/`data:`/... spellings missed the
  whitespace and mixed-case forms a browser tolerates (`browser.go`).
- A config-declared canvas size is clamped before it becomes an `int32`, so a
  huge number cannot wrap negative and scale scene geometry into nothing
  (`canvasDimension` in `uiprofile.go`).
- MQTT strings are truncated to what their `uint16` length prefix can describe,
  on a rune boundary, so an oversized topic or payload is a shorter packet
  rather than a malformed one (`mqttString` in `smart_home.go`).
- The SSH password is compared through a salted HMAC-SHA256 digest, and a
  server started without a password refuses password auth instead of accepting
  an empty one (`sshPasswordDigest` in `ssh_server.go`).
- An archive member's size never narrows as it leaves the ZIP header: the
  `uint64` is converted through `declaredEntryBytes`, and running totals are
  added through `addDeclaredBytes`, which subtracts from the limit instead of
  summing two sizes (`patch_engine.go`). A header claiming more than `int64`
  holds is reported as `math.MaxInt64` and rejected by the cap rather than
  wrapping negative past it. Tool installs, core updates, APK staging, package
  archives and the Files extraction all use these helpers.
- The tar extractor refuses a negative declared size before any arithmetic, so a
  header cannot subtract from the running total and let the rest of an archive
  through (`extractTarGzSafe` in `patch_engine.go`).
- The video frame buffer is sized in `int64` and capped by `maxVideoFrameBytes`
  before it becomes an `int` (`startFFmpegDecoder` in `videoplayer.go`), and the
  companion-screen copy takes its length from the surface's own pixel slice
  (`companion_screen.go`). Both used to form a `width*height` product in `int`,
  which wraps on the 32-bit build.
- A RAM search re-checks its width before sizing a read buffer from it
  (`ramNarrow` in `ramsearch.go`).
- Text that yt-dlp or a URL may have carried a secret into is redacted before it
  is logged: `streamFailureReason` passes the extractor's stderr through the
  same redactor the support bundle uses, and that redactor now also covers the
  query-string spelling of a key (`?key=`, `&api_key=`) while leaving the rest
  of the URL readable (`diagnostics_bundle.go`). Thumbnail prefetch failures log
  a sanitized URL like every other log line (`thumbstore.go`).
- Every log line is cleaned of credentials before it reaches the Logs ring,
  logs.txt, errors.txt, a diagnostics bundle or a bug report
  (`redactLogSecrets` in `logredact.go`, called from `logging.go`): tokens and
  keys in URL queries and JSON, `user:pass@` in URLs, Authorization/Bearer
  values, passwords, PINs, pairing codes, WireGuard keys, cookies and tokens
  recognisable by their shape. The updater's (`logPatch`), JukaHub OS's and
  ffmpeg's direct writes to errors.txt go through it too. Not covered: a secret
  inside a URL path (SEC-31) and Go's own crash output.

- November 2026 pass. CodeQL 2.26.2 stopped treating `filepath.Rel` as a path
  guard, so the root helpers now end in a test it follows on the value they
  return: `resolveWithinRoot` adds a lexical root-prefix test (the working
  folder as root uses `filepath.IsLocal`), and `safeAbsolutePath` returns its
  path only from an `IsLocal` (relative) or volume-root prefix (absolute)
  branch. Callers use the returned value: box art (`homeSwDecodeArt`),
  launch-script probing (`spatialFileLooks32`), the Downloads library copy
  (`ytdlBgFile`), background music (`bgmPickChoose` resolves before it looks
  at the disk, `bgmSetSelectedPath` re-confines to the Files root) and the
  Minecraft peer's version files (`mcReadJSON`, `mcRegularFileUnder`, the
  plan's `Lstat`), whose names a peer sends.
- WPE Browser's address no longer reached `sh`'s argument list: a constant
  `sh -c` program read it from `JUKAHUB_WPE_URL`, unset it and passed it to
  `launch.sh` as one quoted `$1`. Since 2026-11-19 JukaHub does not start WPE
  at all (`brw_wpe.go` was removed; the Browser is built-in only), so the
  alert's code path is gone.
- Tool-archive members are staged under the installer's own spelling of the
  wanted name (`toolArchiveWantedName` in `tools.go`), so nothing the archive
  spelled reaches a path.
- Allocation capacities no longer add to a length (`hometabs.go`,
  `browser_engines.go`, `themes_retro.go`, `header_arrange.go`), integer
  narrowing happens only inside the branch that tested the bound
  (`brightnessRawAtomic`, `dlSettingsSync`, `pdfvGlyphRune` refuses values
  above `utf8.MaxRune`), and the Steam profile-link patterns are anchored.

**Accepted as false positives (dismiss in the Security tab)**

- `go/weak-sensitive-data-hashing` on `ttsCachePath`, `html5SavePath`,
  `html5PreferredPort` and `androidLibraryArtPath`: SHA-256 there names a
  cache file, a save file, a port or a cover from a path or phrase. Nothing is
  stored that must resist guessing, and the names must stay stable (changing
  the port would move an HTML5 game's browser origin and lose its saves). The
  rule fires on any fast hash its name heuristics link to a password-like
  identifier upstream.

**Guarded and tested (re-reported because the guard is a helper call)**

- App launch: `isLaunchableAppPath` confines a row to the scanned app folders and
  the extension allowlist (its refusals are untested since the November 2026
  test cut; a table test is a listed follow-up in `player/MODERNIZATION.md`).
- Plugin scripts: `resolveWithinRoot` confines the entry to the plugin folder.
- Lyrics and subtitle sidecars (`lyrics.go`, `videosubs.go`) and the photo
  gallery (`ambient.go`) open files next to media the user already chose. The
  path is cleaned, but it is deliberately not confined to one root: the media
  library spans the SD card.

**Accepted by design**

These sinks take input the user typed or installed on purpose. They are still
validated (path cleaning, extension allowlists, containment below the relevant
folder), but running the program is the feature:

- the built-in terminal (`cd`, `cat`, `sh -c`/`cmd /c` for typed commands);
- plugin scripts, whose entry file must resolve inside the plugin's own folder;
- the Apps launcher, which starts installed programs from the scanned app
  folders only (extension allowlist: `.exe`, `.lnk`, `.bat`, `.cmd`, `.url`,
  `.sh`).

If one of these is ever exposed to content the device owner does not control
(for example a remotely supplied config), remove that feature from the input
path instead of weakening the guard.

## Security Limitations

1. **Config file encryption protects the file, not a compromised account**
   - The device key must be available to the application at runtime
   - Anyone who can run code as the same user can ask the platform key store for it, and a copied config is intentionally unreadable elsewhere rather than being a substitute for OS account security

2. **Memory dumps may expose secrets**
   - Decrypted values exist in memory during runtime
   - Core dumps or memory analysis could expose them

3. **Go garbage collection limitations**
   - Go doesn't provide secure memory zeroization guarantees
   - Values may persist in memory after use

4. **Environment-variable leakage**
   - `JUKAHUB_CRYPTO_KEY` may be visible to other processes on the same user account via `/proc` or process listing tools, depending on OS and permissions
   - Prefer a secrets manager or restricted environment where possible

5. **No sandbox for programs**
   - Scripts, Java programs, Windows/Wine programs, plugins, Ports and App Center launch scripts, and terminal commands run with JukaHub's account and rights; there is no operating-system sandbox around them
   - On the TrimUI handheld JukaHub normally runs as root, so these programs have full system rights; on a PC they have the rights of your user account
   - The second-press warnings for downloads and Windows programs make the risk visible; they do not isolate a program, which can still read the card, change files and use the network
   - Only run programs and scripts from people and projects you trust

For high-security applications, consider:

- Using a dedicated secrets manager (HashiCorp Vault, AWS Secrets Manager, etc.)
- Running in a trusted execution environment (TEE)
- Implementing additional access controls and key management policies

## OpenSSF best-practices badge

Scorecard's `CII-Best-Practices` check is the one finding that cannot be fixed by
changing this repository: the checker asks the OpenSSF Best Practices service
whether this project has claimed a badge, and scores 0 until one exists. The
claim is a maintainer action, so it is written down here instead of being
silently carried as an open alert:

1. Register the repository at
   [bestpractices.dev](https://www.bestpractices.dev/) (it is free, and the
   questionnaire doubles as the project's own checklist).
2. Claim the passing level. Most criteria are already answered by this repo:
   published vulnerability reporting ([above](#reporting-a-vulnerability)),
   dependency update automation, a weekly vulnerability scan (govulncheck in
   `weekly.yml`), no bundled binaries, and dependencies pinned by commit or
   digest in CI.
3. Paste the project's badge into the top of [`README.md`](README.md) once the
   id exists, so the score has something to read:
   `[![OpenSSF Best Practices](https://www.bestpractices.dev/projects/<ID>/badge)](https://www.bestpractices.dev/projects/<ID>)`

The badge is a claim about the process, not a substitute for any of the controls
above; keep both current when either changes.

### Other Scorecard checks that read repository settings

`Branch-Protection` and `Code-Review` are scored from GitHub settings and merge
history, not from files, so they are also maintainer actions:

- **Branch-Protection:** Settings → Rules → Rulesets → New branch ruleset for
  `main`: restrict deletions, block force pushes, require a pull request before
  merging (0 approvals is enough for a solo maintainer; 1 scores higher), and
  require the `CI` status checks, with an empty bypass list. Use a ruleset
  rather than classic branch protection: the workflow's default token can read
  rulesets but not classic protection settings.
- **Code-Review:** counts the share of recent commits that reached `main`
  through a reviewed pull request. Direct pushes score 0. It rises only as new
  work lands through PRs (an approving review from a second account, or at
  least merged PRs); it cannot be fixed retroactively.

`Fuzzing` is met by Go native fuzz targets on the self-updater's decoders
(delta patches and bundles in `player/internal/jdelta`, the signed
`release.json` in `player/internal/releasesign`): every `go test` runs their
seeds, and `weekly.yml` mutates each for 20 s. `Binary-Artifacts` stays clean
because the release job ships the SDL DLLs from the checksum-verified SDL
MinGW packages instead of copies in git.
