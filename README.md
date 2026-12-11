# debi CLI

`debi` is a command-line interface for the [Debi API](https://debi.pro/docs/api)
(formerly TuCuota). It helps you build, test, and manage your Debi integration
right from the terminal.

With the CLI you can:

- Authenticate once and store your secret key securely in your OS keychain.
- Call any Debi endpoint with generic `get`/`post`/`put`/`delete` commands.
- Use auto-generated resource commands (`debi customers list`,
  `debi payments create`, ...) built from Debi's OpenAPI specification.
- Poll, replay, and forward webhook events while developing locally.
- Start from Debi's reference integrations and give your AI coding agent
  Debi's skills.

## Quick start

```bash
# Install (see Installation below), then:
debi login                              # store your sk_test_... key
debi --test customers list --limit 5    # first API call
debi spec info                          # check embedded spec version
debi spec update                        # refresh commands when the API adds endpoints
```

If a resource command is missing, run `debi spec update` to fetch the latest
OpenAPI document. Release binaries embed a snapshot; `make spec-update`
refreshes that snapshot before tagging a release.

### Build a payment landing

```bash
debi login                              # your sandbox key, sk_test_...
debi skills install                     # teach your AI agent to build with Debi
debi examples init my-landing --publishable-key pk_test_...
```

Then ask your agent for what you need, for example "una landing de donaciones
mensuales con Debi". It starts from the closest
[example](https://examples.debi.pro). Run the app and forward webhooks to it
with `debi events tail --forward-to http://localhost:3000/api/webhooks`.
Full guide: [Ejemplos y skills para agentes](https://debi.pro/docs/implementacion/cli/ejemplos-y-skills).

## Installation

### Prebuilt binaries

Download the archive for your platform from the
[Releases page](https://github.com/debipro/cli/releases), extract it, and
place the `debi` binary on your `PATH`.

Release assets use consistent platform naming, for example
`debi_1.0.0_linux_x86_64.tar.gz`, `debi_1.0.0_mac-os_arm64.tar.gz`, and
`debi_1.0.0_windows_x86_64.zip`. Per-OS checksum files
(`debi-linux-checksums.txt`, etc.) are attached to each release.

### Homebrew

```bash
brew install debipro/tap/debi
```

GoReleaser updates [`debipro/homebrew-tap`](https://github.com/debipro/homebrew-tap)
on each release. A reference formula lives in [`formula/debi.rb`](formula/debi.rb).

### Linux packages

Debian/Ubuntu:

```bash
sudo dpkg -i debi_*_linux_amd64.deb   # or linux_arm64.deb on ARM64
```

RHEL/Fedora:

```bash
sudo rpm -i debi_*_linux_amd64.rpm    # or linux_arm64.rpm on ARM64
```

Packages declare `libsecret` and `gnome-keyring` dependencies for OS keychain
support on Linux.

### Scoop (Windows)

```bash
scoop bucket add debi https://github.com/debipro/scoop-debi
scoop install debi
```

### Docker

```bash
docker run --rm -e DEBI_API_KEY=sk_test_... ghcr.io/debipro/cli:latest version
```

Inside a container there is no OS keychain, so pass your key via the
`DEBI_API_KEY` environment variable.

### From source

```bash
go install github.com/debipro/cli/cmd/debi@latest
```

## Authentication

Create a secret key in the [Debi developers dashboard](https://debi.pro/dashboard/developers),
then store it:

```bash
debi login                 # prompts for the key (hidden input)
debi login --api-key sk_test_...
echo "sk_test_..." | debi login   # non-interactive
debi logout                # remove key from keychain (keeps profile settings)
```

The key is stored in your operating system's secure credential store (macOS
Keychain, Windows Credential Manager, or the Linux Secret Service). The
environment (`live`/`test`) is inferred from the key prefix.

Key resolution order for every command:

1. `--api-key` flag
2. `DEBI_API_KEY` environment variable
3. OS keychain entry for the active profile

## Usage

```bash
debi [command]
debi [command] --help
debi completion bash > /etc/bash_completion.d/debi
```

Use `--verbose` or set `DEBI_DEBUG=1` to log API requests to stderr (never
includes your API key).

### Generic requests

```bash
debi get /v1/customers -d limit=5
debi get /v1/customers --auto-paginate
debi post /v1/customers -d name="Jane Doe" -d email=jane@example.com
debi put /v1/customers/CSxxxx -d email=new@example.com
debi delete /v1/links/LKxxxx
```

`-d key=value` sends a string; `-d key:=json` sends a raw JSON value (numbers,
booleans, arrays, objects). Dotted keys create nested objects:

```bash
debi post /v1/payments -d amount:=1600 -d currency=ARS -d metadata.order_id=123
```

### Resource commands

Generated from the embedded OpenAPI spec:

```bash
debi customers list --limit 10
debi customers create --name "Jane Doe" --email jane@example.com
debi customers retrieve CSxxxx
debi customers archive CSxxxx
debi payments create --amount 1600 --currency ARS
debi subscriptions cancel SBxxxx
debi billing_portal configurations list
```

Run `debi <resource> --help` to discover available operations and flags.

### Environment selection

```bash
debi --test customers list   # sandbox (api.debi-test.pro)
debi --live customers list   # production (api.debi.pro)
```

### Profiles

```bash
debi config list
debi config get mode
debi --profile prod login
debi config use prod
debi config set api_version 2025-10-02
debi config set device_name "fede-macbook"   # sent as X-Debi-CLI-Device header
debi config unset prod
```

### Webhooks (local development)

Debi does not push events to the CLI, so webhook tooling is built on the Events
API and local replay:

```bash
# Tail recent events (polls the Events API).
debi events tail
debi events tail --type 'customer.*' --since 1700000000
debi events tail --forward-to http://127.0.0.1:4242/ --webhook-secret whsec_...

# Run a local receiver (verify signatures with --webhook-secret).
debi listen 4242 --webhook-secret whsec_...

# Replay a stored event's payload to a local endpoint (localhost only).
debi events replay EVxxxx --forward-to http://127.0.0.1:3000/webhooks --webhook-secret whsec_...

# Ask Debi to re-deliver an event to your registered webhook endpoints.
debi events resend EVxxxx

# Run sandbox scenarios that emit events.
debi events trigger customer.created

# Verify a payload signature offline.
echo '{"id":"EV..."}' | debi events verify --webhook-secret whsec_... --signature 't=...,v1=...'
```

**Security:** `events replay` and `events tail --forward-to` only allow
`http://127.0.0.1`, `http://localhost`, and `http://[::1]` targets to reduce
accidental SSRF. Use `debi listen` plus a tunnel (ngrok, cloudflared) when you
need a public URL for the Debi dashboard.

Note that `events replay` forwards to a local endpoint and never touches your
registered webhook endpoints, whereas `events resend` asks the API to
re-deliver to them for real.

### Examples and agent skills

[Debi's examples](https://github.com/debipro/examples) are one Next.js app with
a working flow per folder (hosted checkout, one-time payment, subscription,
customer portal), running at <https://examples.debi.pro>.

```bash
debi examples list                      # what each example does
debi examples info subscription         # API calls, webhooks and keys it needs
debi examples init mi-landing --publishable-key pk_test_...
```

`init` downloads the app and writes its `.env` with your sandbox secret key
from `debi login`. It only writes `sk_test_`/`pk_test_` keys.

[Debi's skills](https://github.com/debipro/skills) teach AI coding agents how
to build with Debi from these examples:

```bash
debi skills install                     # .agents/skills and .claude/skills
debi skills install --agent cursor      # .cursor/skills
debi skills install --global            # in your home directory
```

Run it again to update. It replaces Debi's skills and leaves your other skills
alone.

### Output

Output is pretty-printed, colorized JSON by default. Use `--json` for raw output
(ideal for piping into `jq`) and `--no-color` to disable colors.

## Configuration

- Config file: `$XDG_CONFIG_HOME/debi/config.toml` (override with `--config`).
- Override config dir with `DEBI_CONFIG_DIR`.
- Secrets are never written to the config file.

## Development

See [CONTRIBUTING.md](CONTRIBUTING.md) for architecture notes and golden-test
workflow.

```bash
make build         # build ./bin/debi
make test          # run tests
make vet           # go vet
make spec-update   # refresh the embedded OpenAPI spec
make snapshot      # local GoReleaser snapshot build
```

Resource commands are generated at runtime from Debi's OpenAPI specification,
whose canonical source is
[`debipro/openapi`](https://github.com/debipro/openapi). A copy is embedded in
the binary as an offline fallback (`pkg/spec/openapi.yaml`).

```bash
debi spec info      # show the active source and version
debi spec update    # fetch the latest spec from GitHub and cache it locally
make spec-update    # refresh the embedded fallback copy (for a new release)
```

At runtime the CLI prefers a locally cached copy (written by `debi spec
update`, stored in the config dir) and falls back to the embedded copy, so no
command list is hand-maintained and the CLI works offline.

## Releasing

Releases are produced by [GoReleaser](https://goreleaser.com) on tag push
(`vX.Y.Z`) via GitHub Actions: cross-platform binaries, `.deb`/`.rpm` packages,
per-OS checksum files, and a multi-arch Docker image are published to GitHub
Releases and GHCR. CI creates a draft release, attaches all assets, runs smoke
tests, then publishes (required for GitHub immutable releases). Push the tag
only — do not publish a release from the GitHub UI. The Homebrew tap, Scoop
bucket, and winget fork are updated automatically when `GH_PAT` is configured;
open the winget upstream PR manually from `debipro/winget-pkgs`. Run
`make spec-update`
and commit the result before tagging so releases embed a known spec snapshot.
