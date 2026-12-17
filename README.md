<div align="center">

<img src="web/public/icone-192.png" alt="" width="96" height="96">

# Notes

**Your Markdown notes, at home.**
A lightweight, self-hosted web app for notes that works with Obsidian vaults.
Built for a small NAS and comfortable on desktop as well as iPhone.

[🇫🇷 Français](LISEZMOI.md) · 🇬🇧 English

![Go](https://img.shields.io/badge/server-Go-00ADD8?logo=go&logoColor=white)
![React](https://img.shields.io/badge/UI-React%20%2B%20TypeScript-3178C6?logo=typescript&logoColor=white)
![Docker](https://img.shields.io/badge/single-container-2496ED?logo=docker&logoColor=white)
![Memory](https://img.shields.io/badge/memory-~10%20MB%20idle-5b4bd6)
![Offline](https://img.shields.io/badge/no%20external-calls-2e7d32)

<img src="docs/captures/apercu.png" alt="The note editor with the note list on the left" width="900">

</div>

---

## Why?

- **Your notes stay plain `.md` files** in a folder. There is no database and no proprietary format. Open them with any editor, and back them up or sync them however you like.
- **They stay at home.** Everything runs in a single Docker container on your server or NAS. Nothing is loaded from the Internet and no data leaves your machine.
- **Your files are respected.**
  - Opening a note never changes it.
  - Text is never reformatted.
  - Line endings and encoding are preserved.
  - Every save is atomic, and concurrent edits are detected.
- **You can leave Obsidian without losing anything.** A faithful importer also converts Excalidraw drawings and writes a detailed report.

## Features

<table>
<tr><td width="50%" valign="top">

### ✍️ Write
- Editor with **live preview** (CodeMirror 6)
- **Slash menu**: headings, lists, checkboxes, tables, code blocks…
- Syntax highlighting, inline images, and front-matter properties shown in the editor
- **Paste a screenshot** and it is saved for you
- **Take a photo** from your phone (`/` menu → “Take a photo”, touch devices); large images (over 2560 px or 1.5 MB) are shrunk before upload, which also strips their metadata, including the **GPS location**; a smaller image that contains a GPS location is re-encoded too (“Images” setting, on by default)
- Note **templates** and a **daily note**
- Autosave with a status indicator

</td><td width="50%" valign="top">

### 🔗 Link
- `[[Note]]` links, aliases, headings and `![[…]]` embeds, **resolved like Obsidian does**
- **Backlinks**: see which notes point here
- Rename or move a note and its links are updated (after you confirm)
- **Tags** `#tag`, in the text and in properties
- A **task list** gathered from every note

</td></tr>
<tr><td valign="top">

### 🎨 Draw
- Built-in **Excalidraw** (`.excalidraw`)
- Built-in **draw.io** (`.drawio.svg`, an image that stays editable)
- Both are served locally, with no external service

</td><td valign="top">

### 🗂️ Organize
- File tree with **drag & drop** and **manual ordering**
- **Favorites**, **recent** notes and a per-note **outline**
- **Full-text search**, filterable by folder and by tag
- **Trash** with restore, and **version history**

</td></tr>
<tr><td valign="top">

### 📱 Everywhere
- Designed for **touch** (iPhone, iPad) as well as desktop
- **Installable** as an app (PWA)
- **7 themes**: light, sepia, mint, dark, night blue, black, automatic
- Interface available in **French, English, Spanish and German** (chosen in Settings, or following the browser)
- Keyboard shortcuts (Ctrl+K, Alt+N, Alt+J…)
- **PDF export** and printing

</td><td valign="top">

### 🔒 Secure
- Single account, password hashed with **argon2id**, optional **TOTP** two-factor authentication
- **Passkeys**: sign in with Face ID, Touch ID, a fingerprint or a security key
- **Signed-in devices** listed and revocable remotely; **sign-in history** and failed-attempt alerts
- Login rate limiting, signed sessions, configurable lifetime and inactivity timeout
- Strict CSP and sanitized Markdown rendering
- File access confined to the notes folder (`os.Root`)
- Optional **read-only sharing** through a secret link, which can be turned off

</td></tr>
</table>

<div align="center">
<img src="docs/captures/lecture-sombre.png" alt="Reading view, dark theme" width="440">
<img src="docs/captures/iphone.png" alt="The app on a phone" width="200">
</div>

## Using the app

| | |
|---|---|
| **Tags** `#garden` | group notes by topic → [guide](docs/guide/en/tags.md) |
| **Links** `[[Note]]` | connect notes, show images and drawings → [guide](docs/guide/en/links.md) |
| **Tabs** | several notes open, split view → [guide](docs/guide/en/tabs.md) |
| **Rich text** `/text` | format with buttons → [guide](docs/guide/en/rich-text.md) |
| **Edit, Markdown, Reading** | the three ways to show a note → [guide](docs/guide/en/markdown-mode.md) |
| **Forgotten password** | recovery key, e-mail → [guide](docs/guide/en/recovery.md) |

## Quick start

**Requirement:** Docker. On a Synology NAS, use Container Manager.

**1. Build the image**

```sh
git clone <repository-url> notes && cd notes
make docker        # or: docker build -t notes-app:latest .
```

**2. Run the container**

```sh
docker run -d --name notes \
  --read-only --security-opt no-new-privileges:true --memory 256m \
  -p 127.0.0.1:8090:8080 \
  -v /path/to/my/notes:/data/notes \
  -e NOTES_ORIGINE_PUBLIQUE=https://notes.example.com \
  notes-app:latest
```

**3. Create your account**

On first start, no account exists (the container log says so: “Aucun compte : ouvrez l'application pour le créer”). Open the app: the "Create your account" screen asks for the username and password (at least 12 characters, typed twice) of your choice, then signs you in. The app then shows a **recovery key**, only once: write it down somewhere safe (password manager or paper); it is only used to choose a new password if you forget yours (see [Forgotten password](#forgotten-password)). Recovery emails can be set up next (optional).

Until the account exists, the first person who opens the app creates it: create it right after the first start, **before** making the app reachable from the Internet.

**4. Serve it over HTTPS**

Put an HTTPS reverse proxy in front of the container: DSM's, Caddy, Nginx…
For Container Manager, a complete commented example is in [`deploy/compose.yaml`](deploy/compose.yaml).

## Coming from Obsidian

Mount a **copy** of your vault read-only, then do a dry run first:

```sh
docker exec notes /app/notes import --from /data/import --to /data/notes --dry-run
```

The dry run writes nothing and produces a report:
- files copied and converted;
- links resolved or broken;
- drawings converted.

Run the command again without `--dry-run` once the report looks right. The import is **idempotent**: running it again creates no duplicates.

## Configuration

All settings are environment variables, with safe defaults. Their names are in French.

| Variable | Purpose | Default |
|---|---|---|
| `NOTES_ORIGINE_PUBLIQUE` | Exact public URL (`https://…`) | *required* |
| `NOTES_UTILISATEUR` | Login name, **together with** `NOTES_MOT_DE_PASSE_EMPREINTE`. Both absent: the account is created in the app on first start (“Create your account” screen) | optional |
| `NOTES_MOT_DE_PASSE_EMPREINTE` | argon2id hash (`docker run --rm -it notes-app hash-password`; in a `compose.yaml`, double every `$`), **together with** `NOTES_UTILISATEUR`. When set, they replace the account created in the app | optional |
| `NOTES_TOTP_SECRET` | TOTP secret; empty = disabled | empty |
| `NOTES_CLE_SECRETE` | Optional secret (at least 32 characters, e.g. `openssl rand -base64 48`) mixed into the keys of sessions, shares, AI connector keys and passkeys. Setting or changing it **signs out every session and invalidates every share link, connector key and passkey** (passkeys must be registered again) | empty |
| `NOTES_PROXYS_CONFIANCE` | Proxies trusted to send `X-Forwarded-For` (`aucun` for none) | container gateway |
| `PUID`, `PGID` | Account owning the files | taken from the notes folder |
| `PGROUPES` | Supplementary groups of that account (GIDs separated by commas, e.g. `100,101`); replaces the default | `PGID` and `101` (Synology DSM “administrators” group, through which shared-folder ACLs often grant write access) |
| `NOTES_SESSION_DUREE_MAX` | Maximum session lifetime: a number followed by `d` (days), `h` (hours) or `m` (minutes), e.g. `30d`, `12h`, `1d12h`. The former name `NOTES_SESSION_MAX` is still accepted | `30d` |
| `NOTES_SESSION_INACTIVITE` | Sign out after a period without activity (same format, e.g. `7d`); `0` = disabled. Cannot exceed the maximum lifetime | `7d` |
| `NOTES_SESSIONS_PERSISTANTES` | Stay signed in across restarts | `1` |
| `NOTES_PARTAGE` | Note sharing by link | `1` |
| `NOTES_CONNECTEUR_IA` | AI connector (MCP server on `/mcp`) | `1` |
| `NOTES_TELEVERSEMENT_MAX_MO` | Maximum upload size (MB) | `20` |
| `NOTES_DOSSIER_PIECES_JOINTES` | Folder for added images and PDFs | `Pièces jointes` |
| `NOTES_DOSSIER` | Notes folder inside the container | `/data/notes` |
| `NOTES_ADRESSE` | Listening address inside the container | `:8080` |
| `NOTES_JOURNAL` | Log level (`debug`, `info`…) | `info` |
| `NOTES_SMTP_SERVEUR` | Email (SMTP) server for recovery links and alerts. When set, the `NOTES_SMTP_*` variables override the setting made in the app (then shown read-only) | empty |
| `NOTES_SMTP_PORT` | SMTP port | `587` (`465` with `tls`, `25` with `aucune`) |
| `NOTES_SMTP_SECURITE` | `tls` (TLS from the start), `starttls` or `aucune` (none, local relay); the certificate is always verified | `starttls` |
| `NOTES_SMTP_UTILISATEUR`, `NOTES_SMTP_MOT_DE_PASSE` | SMTP credentials (empty: none) | empty |
| `NOTES_SMTP_EXPEDITEUR` | Sender address | `NOTES_SMTP_UTILISATEUR` |
| `NOTES_EMAIL_RECUPERATION` | Address receiving recovery links and alerts (required with `NOTES_SMTP_SERVEUR`) | empty |

The app creates a hidden `.notes-app/` folder inside the notes folder. It holds shared preferences, version history, the trash log, sessions, shares and AI connector keys (fingerprints only).

It also holds the sign-in history (`connexions.json`: last 50 sign-ins, device, masked IP address), the passkeys (`cles-acces.json`: public keys only, sealed with an HMAC) and, for an account created in the app, the account (`compte.json`: username, argon2id password hash, recovery key hash, email settings with the SMTP password encrypted; sealed with an HMAC, mode 0600). An unreadable or hand-edited `compte.json` stops the server at startup with an explicit message: it never falls back to installation mode by itself. An invalid duration (`NOTES_SESSION_DUREE_MAX`, `NOTES_SESSION_INACTIVITE`) stops the server at startup with an explicit message; the policy in force is shown (read-only) in **Settings → Security**. At startup, the server also checks that it can write in the notes folder (it creates `.notes-app/` and a temporary file there); if it cannot, it refuses to start and names the account and groups in use (`uid=… gid=… (groupes …)`): give that account read and write access to the folder, or set `PUID`/`PGID`/`PGROUPES`.

Synology technical folders (`@eaDir`, `#recycle`, `#snapshot`) are ignored like hidden items: they never show up in the tree or in search, and the import does not copy them.

## Deployment security

- **Check that the reverse proxy passes the real client address.** After installing, from another connection (e.g. a phone on mobile data), send a deliberately wrong login with a forged address:
  ```sh
  curl -s https://notes.example.com/api/connexion -H 'Content-Type: application/json' \
    -H 'Origin: https://notes.example.com' -H 'X-Forwarded-For: 1.2.3.4' \
    -d '{"identifiant":"test","motDePasse":"wrong"}'
  ```
  then read the log (`docker logs notes`): the "échec de connexion" line must show your **real** public address, neither `1.2.3.4` (forged header accepted) nor the proxy's address (`NOTES_PROXYS_CONFIANCE` misconfigured: every visitor would share the same login rate limit).
- **Update the base images regularly**; they are pinned by digest in the `Dockerfile` (`golang:1.27-alpine`, `node:24-alpine`, `distroless`), so security fixes only arrive when you bump them: `docker pull golang:1.27-alpine`, then `docker inspect --format '{{index .RepoDigests 0}}' golang:1.27-alpine` prints the new digest (`sha256:…`) to copy into the `FROM` lines; rebuild the image.
- **Turn on two-factor authentication (TOTP)** if the app is reachable from the Internet.
- **Set `NOTES_CLE_SECRETE`**: without it, someone who knows your `compose.yaml` and can write to the notes folder could forge a session.
- **Write access to the notes folder amounts to access to the account** created in the app: deleting `.notes-app/compte.json` and restarting the container reopens the installation (the first person who then opens the app creates the account), as was already the case with `sessions.json`. With `NOTES_CLE_SECRETE`, a forged or edited `compte.json` is refused, and the stored SMTP password is encrypted with a key that depends on it (without it, this encryption only protects against a casual read: the key can be derived from the file itself). Protect write access to the shared folder.
- **A read-only AI connector key reads the whole vault** (the folder restriction only applies to writing): only give it to an assistant you trust with all your notes.

## Account security (Settings → Security)

- **Signed-in devices**: every open session, with the recognized device (“iPhone · Safari”), sign-in date, last activity (updated at most every 5 minutes) and approximate IP address (IPv4 without its last number, IPv6 reduced to its /48 prefix; the full address is never stored). **Sign out** and **Sign out all other devices** buttons.
- **Recent sign-ins**: the last 50 successful sign-ins (date, device, approximate address, method: password, password + code, passkey). After each sign-in, a discreet banner recalls the previous sign-in and highlights the **failed attempts** since then.
- **Passkeys**: sign in with Face ID, Touch ID, a fingerprint or a security key, with no password or code (the passkey verifies the user itself; it is the safest method). The password remains available as a fallback. Adding a passkey requires typing the password again (and the TOTP code). Passkeys need a public address with a **domain name** (HTTPS), not an IP address; their identifier (RP ID) is the host name of `NOTES_ORIGINE_PUBLIQUE`: **changing the domain name makes existing passkeys unusable**. Changing the password or TOTP does not remove them; changing `NOTES_CLE_SECRETE` (or `NOTES_UTILISATEUR`) does. Without `NOTES_CLE_SECRETE`, the seal of the passkey file offers little protection (it then depends only on the user name): set it.

## Forgotten password

For an account created in the app (without `NOTES_UTILISATEUR` and `NOTES_MOT_DE_PASSE_EMPREINTE`):

- **Change the password**: Settings → Security → "Change the password" (current password, TOTP code if enabled, new password twice). Other devices are signed out; shares, connector keys and passkeys stay valid.
- **Recovery key**: given when the account is created, only once (Copy button, then "I have saved my key"); only its hash is stored. On the sign-in screen, "Forgot your password?" → key + new password: the password is changed, **every device is signed out**, the used key stops working and a new one is shown. A new key can be created at any time in Settings → Security (password asked again).
- **Link by email (optional)**: if an email server is set up (Settings → Security → "Recovery email", also offered when the account is created, or `NOTES_SMTP_*` variables), "Forgot your password?" → "Receive a link by email" sends a **single-use link valid for 15 minutes** (at most 3 emails per hour; the answer is the same whether email is set up or not). The link is built from `NOTES_ORIGINE_PUBLIQUE`. A "Send a test email" button checks the setting and shows the email server's error, if any. For Gmail or Outlook, use an app password.
- **Alerts**: if email is set up, a message warns you when the password or the recovery key changes.
- Attempts (recovery key, link) are counted by the same rate limit as sign-in and show up in recent sign-ins.

For an account defined by `NOTES_UTILISATEUR` and `NOTES_MOT_DE_PASSE_EMPREINTE`, the password is changed in the configuration (new hash with `hash-password`, then restart); recovery from the app is not offered.

## AI connector

The app itself contains no AI. But you can plug an external **AI assistant** into your notes (Claude, ChatGPT, Cursor, or any client that speaks **MCP**, the Model Context Protocol), so that it can search and read them when you ask it a question — for example "what did I write about the boiler last winter?" or "summarize my notes on project X".

**Be aware:** when you ask the assistant a question, the notes it searches and reads are **sent to the AI provider** behind that assistant and handled under its terms. Only connect an assistant you trust with that content, and revoke its key when you no longer use it.

**Create a key:** account menu → **AI connector** → give it a name, choose *Read only* or *Read and write* (optionally limited to one folder, e.g. `Inbox`: the assistant can then only modify notes there, but still reads everything), confirm with your password (and TOTP code if enabled), then **Create key**. The key and the ready-made configuration are shown **only once**: copy them right away. Only a fingerprint of the key is stored (in `.notes-app/connecteurs.json`); changing the account password revokes every key.

**What the assistant can do:**

- always: search notes (`search_notes`, with folder, tag and sort filters), read a note (`read_note`, 200 KiB max), list notes and folders, tags, notes with a tag, open tasks, backlinks, and the daily note;
- with a *Read and write* key only: create a new note (`create_note`, never overwrites), append text at the end of a note (`append_to_note`, keeps the file's line endings and saves the previous version in the history), check or uncheck a task (`set_task`). It can never delete, rename or overwrite a note, nor touch hidden files, the trash or `.notes-app/`. Every change is logged with the key's identifier (never the key itself), and a key can make at most 30 changes per minute. Keep your assistant's confirmation prompt for write tools turned on.

**Client configuration** (replace the address and the key):

```json
{
  "mcpServers": {
    "notes": {
      "type": "http",
      "url": "https://notes.example.com/mcp",
      "headers": { "Authorization": "Bearer YOUR-KEY" }
    }
  }
}
```

Claude Code (the key then stays in your shell history: clear it afterwards, or use the configuration file):

```sh
claude mcp add --transport http notes https://notes.example.com/mcp --header "Authorization: Bearer YOUR-KEY"
```

For a client that cannot add a header, use the address with the key in it: `https://notes.example.com/mcp/YOUR-KEY`. The key is then part of the address, so it will be written to the reverse proxy logs and stored by the assistant's provider: prefer the `Authorization: Bearer` header whenever possible.

The connector uses the MCP "Streamable HTTP" transport (`POST /mcp`, JSON responses). It authenticates with a **static key**, so it works with clients that accept a custom header or URL (Claude Code, Cursor, VS Code and most MCP tools; for a client that only launches local servers, such as some versions of Claude Desktop, go through a local bridge like `mcp-remote`). Clients that require an OAuth sign-in flow (for example connectors added from a web interface) are not supported yet. To turn the feature off entirely: `NOTES_CONNECTEUR_IA=0`.

## Under the hood

| Part | Technology |
|---|---|
| Notes server | Go (standard library first), a single binary |
| User interface | React 19, strict TypeScript, Vite |
| Editor | CodeMirror 6 |
| Rendering | markdown-it + DOMPurify |
| Drawings | Excalidraw and draw.io, served locally |
| Image | Multi-stage Docker build, *distroless*, about 35 MB; starts as root only to read who owns the notes, then switches to that account with no privileges |
| Memory | about 7 MB idle (46 notes); measured peak 206 MB under heavy load (40 reads and 25 writes of 9 MB at once); recommended limit 256 MB |

```sh
make verifier   # formatting, static analysis, type checks and tests (server + UI)
make build      # bin/notes binary with the UI embedded
```

## License

Copyright © 2026 Yoann Lecrivain. Released under the [GNU AGPL v3](LICENSE).

In short: you are free to use, self-host, study and modify it. If you distribute a modified version, or offer it to other people as an online service, you must publish its source code under the same license.

## Notice

This project is not affiliated with or endorsed by Obsidian, Excalidraw or draw.io (JGraph). These names are mentioned only to describe compatibility.
