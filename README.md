# zmail

Multi-account CLI for the **Zoho Mail REST API** written in Go (zero external dependencies).

Designed for **strict account isolation** and **draft-only safety**:
- Every command requires `--account <name>` (no default account).
- Each account lives in its own `0600` JSON file under `~/.config/zmail/<name>.json`.
- Only supports reading mail and saving **drafts** (`mode: "draft"`). Sending is intentionally not implemented.
- Works with **Zoho Mail Free** (where IMAP is disabled).

## Install

```sh
go install github.com/pablodz/zmail/cmd/zmail@latest
```

Or build locally:

```sh
go build -o ~/.local/bin/zmail ./cmd/zmail
```

## Setup (Zoho Self Client)

For each Zoho Mail account:

1. Open [Zoho API Console](https://api-console.zoho.com) while signed into that account.
2. Click **Add Client → Self Client**.
3. Open **Generate Code** and use these minimum scopes:
   ```text
   ZohoMail.accounts.READ,ZohoMail.folders.READ,ZohoMail.messages.READ,ZohoMail.messages.CREATE
   ```
4. Exchange the temporary code for a permanent refresh token:
   ```sh
   zmail auth --account work \
     --client-id "$ZMAIL_CLIENT_ID" \
     --client-secret "$ZMAIL_CLIENT_SECRET" \
     --code "$ZMAIL_CODE"
   ```
   Pass `--region eu` (or `in`, `com.au`, `jp`, `ca`) if your Zoho account is outside `.com`.

## Usage

```sh
# List configured accounts
zmail accounts

# List folders
zmail folders --account work

# List recent messages
zmail list --account work --limit 20

# Search messages
zmail search --account work --query "subject:invoice"

# Read a message
zmail read --account work --folder <folderId> --id <messageId>

# Save a draft (never sends)
zmail draft --account work \
  --to "alice@example.com" \
  --subject "Follow-up" \
  --body "Hi Alice, ..."
```

Add `--json` to any command for machine-readable output.
