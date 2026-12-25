# aur-diff-check

Review AUR and Tangled packaging changes with Jev through OpenRouter. Assess a
single diff directly (for [`maur`](https://tangled.org/kzhrv.tngl.sh/maur) or
standalone scripts) or review a complete yay batch before its recipes are sourced
and built.

## What

| Command | Purpose |
| --- | --- |
| `aur-diff-check` | Assess one unified/Git diff from stdin; print scores or JSON. |
| `aur-diff-review` | Assess yay's prepared diff batch, show a summary, and ask once whether to proceed. |
| `aur-diff-hook` | Enable or disable the Lua integration in yay's configuration. |

Results use three categories:

- **suspicious** — suspicious behavior in the changed packaging code.
- **manual** — an unresolved concern that needs closer review.
- **nothing** — no obvious red flags in the supplied diff.

## Why

Focus manual review on packaging changes that deserve attention without replacing
it with automatic approval. Each package base is assessed independently; batch
scores are not averaged. A “nothing” result is not a safety certificate: unchanged
code, upstream sources, and binary contents are not audited.

## How

### Install

**With [`maur`](https://tangled.org/kzhrv.tngl.sh/maur) on Arch Linux (from Tangled):**

```sh
maur -S kzhrv.tngl.sh/aur-diff-check
```

**From source** (requires Linux, Go 1.26+, and an OpenRouter API key):

```sh
make install
```

This builds and installs all three commands and the Lua adapter under
`~/.local`. Ensure `~/.local/bin` is on `PATH`. Override the destination with
`make install PREFIX=/absolute/prefix`. Installation does not enable the yay hook.

### Configure the API key

Save the key as a single line in a private file outside any package directory:

```sh
mkdir -p "$HOME/.config/aur-diff-check"
(umask 077; ${EDITOR:-vi} "$HOME/.config/aur-diff-check/openrouter.key")
chmod 600 "$HOME/.config/aur-diff-check/openrouter.key"
```

`--api-key-file` requires an absolute path. Standalone commands also accept
`OPENROUTER_API_KEY`. For yay, use a key file instead of exporting the key into
its environment, where package build processes would inherit it.

Diffs are sent to OpenRouter and may incur API charges. Keep secrets out of the
reviewed files.

### Assess a diff

```sh
aur-diff-check --api-key-file "$HOME/.config/aur-diff-check/openrouter.key" < package.diff

# Machine-readable output:
aur-diff-check --format=json \
  --api-key-file "$HOME/.config/aur-diff-check/openrouter.key" < package.diff
```

Supply one complete UTF-8 unified/Git diff, not commit history or a series of mail
patches. Invalid or oversized input is rejected, never silently truncated.

Defaults: `--model typesafe/jev-1.14`, `--timeout 30s` per request, and
`--max-diff-bytes 32000` per diff. These options also apply to `aur-diff-review`.

`aur-diff-check` exits **0 for any valid assessment**, including suspicious
results, or **2 on input, configuration, or request failure**. It does not prompt
or make an installation decision. JSON failures have `status: "not_checked"`.

## `maur` integration

[`maur`](https://tangled.org/kzhrv.tngl.sh/maur) integrates natively with
`aur-diff-check` as an optional external diff reviewer—no Lua hook or wrapper
required.

After installing `aur-diff-check` and saving your OpenRouter API key, add a
`reviewer` line to `~/.config/maur/config.kl`:

```text
meta {
  reviewer = "aur-diff-check --format=json --api-key-file ~/.config/aur-diff-check/openrouter.key --model typesafe/jev-1.14"
}
```

(Or use `~/.local/bin/aur-diff-check` if installed via `make install`.)

During `maur review` / `maur -S` / `maur -Syu`:
- `maur` invokes `aur-diff-check` directly without a shell, passes `--label <pkgbase>` automatically, feeds raw unified diff bytes on stdin, and verifies `diff_sha256` against its own TOCTOU snapshot.
- Verified `checked` attestations are persisted in `ledger.git` (`refs/maur/diff/<pkgbase>/<diff_sha256>`) for O(1) retry deduplication.
- The 3-tier confirmation gate stays fail-closed: `[Y/n/d]` only when every changed diff scores `nothing > 50%` **and** there are zero `plan_delta` capability widenings or provenance risks; `[y/N/d]` otherwise; and literal `proceed unchecked` if `aur-diff-check` fails, times out, or is missing from `PATH`.
- Cumulative boiling-frog diffs from `maur`'s ledger can also be piped directly:
  ```sh
  maur review --from-anchor yay | aur-diff-check --api-key-file ~/.config/aur-diff-check/openrouter.key
  ```

## Yay integration

Requires a yay build with the **`AURReview` hook and `diff_base64` manifest format**.
A yay build without this hook cannot use the integration. Keep the installed yay,
reviewer, and Lua adapter compatible when upgrading.

To build and install a compatible yay, run from its source directory:

```sh
make -B build
install -Dm755 yay "$HOME/.local/bin/yay"
```

Ensure `~/.local/bin` precedes `/usr/bin` on `PATH`; check with `command -v yay`.

### Enable or disable

After installing aur-diff-check and configuring the key file:

```sh
aur-diff-hook install --api-key-file "$HOME/.config/aur-diff-check/openrouter.key"
```

The installer manages a block in `$XDG_CONFIG_HOME/yay/init.lua`, falling back to
`~/.config/yay/init.lua` if `XDG_CONFIG_HOME` is not absolute. It preserves unrelated
settings and backs up an existing file before changing it.

Use `--prefix` and `--config-dir` for custom locations. Add `--adopt-manual` when
replacing the standalone manual configuration below; do not enable both.

Disable the managed integration without removing binaries or the key file:

```sh
aur-diff-hook uninstall
```

### Manual configuration

Instead of the managed installer, add this to yay's trusted `init.lua`. Adjust
paths for a custom installation prefix.

```lua
local home = assert(os.getenv("HOME"))
local review = dofile(home .. "/.local/share/aur-diff-check/aur_diff_check.lua")
review.setup({
  review_bin = home .. "/.local/bin/aur-diff-review",
  api_key_file = home .. "/.config/aur-diff-check/openrouter.key",
  -- model = "typesafe/jev-1.14",
  -- timeout = "30s",
  -- max_diff_bytes = 32000,
})
```

### Review workflow

The hook replaces native diff review with one batch after clean/edit menus and
before source verification/build. It includes AUR dependencies and deduplicates
split-package bases. Yay owns the diffs, file verification, and `AUR_SEEN` updates;
the reviewer only assesses and prompts. Without a handler, native review remains.

Yay reviews Git-tracked recipe files, not untracked caches. Include new local
recipe files with `git add -N -- file`.

### Confirm or abort

- **`[Y/n]`**: every changed base was checked and each has a **nothing** probability
  strictly above 50%. Enter approves; `n` aborts.
- **`[y/N]`**: at least one score is 50% or below, or the batch is entirely unchanged.
  Type `y` to approve; Enter aborts. Unchanged bases do not influence the threshold.
- **Not checked**: a request failed or a diff could not be assessed. Type
  `proceed unchecked` to override, or Enter to abort.

Confirmation requires a controlling terminal. EOF, cancellation, and missing
terminal access abort; yay's `--noconfirm` does not bypass this prompt. Empty diffs
make no API request. Changed files, HEAD, or review markers invalidate approval.

## Test

```sh
make test       # race-enabled; no API key or live model requests required
go vet ./...
```

[Jev API documentation](https://openrouter.ai/docs/guides/community/jev)
