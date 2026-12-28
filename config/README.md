<div align="center">

# ⚙️ Environment Variables

**Configure 乂𝛆𝛐𝛈𝐌𝛖𝚜𝛊𝛓 using a `.env` file in the project root**

[![restart](https://img.shields.io/badge/restart-required-red?style=flat-square)](#-note)

Variable names are **case-insensitive** and **underscores are optional** —
`API_ID`, `api_id`, and `APIID` all work the same.

</div>

---

## 🔴 Required

> These **must** be set or the bot won't start.

| Variable | Description |
| :--- | :--- |
| `API_ID` | Telegram API ID from [my.telegram.org](https://my.telegram.org) |
| `API_HASH` | Telegram API Hash from [my.telegram.org](https://my.telegram.org) |
| `BOT_TOKEN` | Bot token from [@BotFather](https://t.me/BotFather) · alias `TOKEN` |
| `MONGO_DB_URI` | MongoDB connection string (e.g. `mongodb+srv://...`) |
| `STRING_SESSIONS` | Assistant session strings (space/comma/semicolon separated) · alias `STRING_SESSION`. **Universal Auto-Detection**: Supports all session formats automatically (Pyrogram v1/v2, Telethon, GramJS, mtcute, MTKruto, gotgproto, mtgo, gogram). Mixed formats are supported. |

---

## 👑 Ownership

| Variable | Default | Description |
| :--- | :--- | :--- |
| `OWNER_ID` | `0` | Telegram User ID of the bot owner — full admin access |

---

## 🤖 Bot Behavior

| Variable | Default | Description |
| :--- | :--- | :--- |
| `DB_NAME` | `Xeon` | MongoDB database name |
| `DEFAULT_LANG` | `en` | Default language (`en`, `hi`, `ar`, `tr`) |
| `DURATION_LIMIT` | `7200` | Max track duration in seconds (2 hours) |
| `QUEUE_LIMIT` | `24` | Max tracks in queue per chat |
| `MAX_AUTH_USERS` | `25` | Max non-admin users allowed to control playback |
| `MAX_PLAYLISTS_LIMIT` | `10` | Max personal playlists allowed per user |
| `MAX_PLAYLIST_TRACKS` | `35` | Max tracks allowed per personal playlist |
| `LEAVE_ON_DEMOTED` | `false` | Leave the group if admin rights are removed |
| `SET_CMDS` | `false` | Set bot commands in Telegram UI on startup |
| `DISABLE_COLOUR` | `false` | Disable coloured inline buttons |
| `LOGGER_ID` | `0` | Chat ID for logs & error reports · alias `LOG_GROUP_ID` |

---

## 🎵 External APIs <sub><i>optional</i></sub>

| Variable | Default | Description |
| :--- | :--- | :--- |
| `FALLEN_API_KEY` | `""` | API key for [Fallen API](https://beta.fallenapi.fun) YouTube downloader |
| `FALLEN_API_URL` | `https://beta.fallenapi.fun` | Base URL for Fallen API |
| `RABBIT_API_KEY` | `""` | Rabbit API key. When configured, Rabbit is tried before yt-dlp for audio downloads; yt-dlp remains the fallback. |
| `RABBIT_API_KEY_PARAM` | `key` | Query parameter Rabbit expects for `RABBIT_API_KEY` |
| `RABBIT_API_URL` | `https://rabbitapi.zone.id` | Rabbit API base URL |

Rabbit handles text searches through `/api/play?q=...` and YouTube URLs through `/api/song?url=...`. Its returned audio file is downloaded and passed through the normal Telegram voice-chat playback queue. Configure the key and restart the bot to enable it.

---

## 🎨 Customization

| Variable | Default | Description |
| :--- | :--- | :--- |
| `START_IMAGES` | `https://files.catbox.moe/qri2mb.jpg` | Random `/start` image URLs · alias `START_IMG_URL` |
| `PING_IMG_URL` | `https://telegra.ph/file/91533956c91d0fd7c9f20.jpg` | Image shown in `/ping` response |
| `SUPPORT_CHAT` | `https://t.me/TheTeamVk` | Full URL to the support group |
| `SUPPORT_CHANNEL` | `https://t.me/TheTeamVivek` | Full URL to the announcement channel |
| `COOKIES_LINK` | `""` | URL(s) to a `yt-dlp` cookies file → [setup guide](cookies/README.md) |

## 🧩 Music Bot Dashboard

| Variable | Description |
| :--- | :--- |
| `DASHBOARD_MASTER_KEY` | Base64-encoded 32-byte key used to sign dashboard sessions. Generate with `openssl rand -base64 32`. Keep the same value across restarts and deployments; changing it invalidates existing sessions. |
| `DASHBOARD_USERNAME` | Username used to sign in to the web dashboard. |
| `DASHBOARD_PASSWORD` | Password used to sign in to the web dashboard. Set a strong, unique password and keep it secret. |

The dashboard is served from the existing `PORT` at `/` and manages only this music bot. Sign in using `DASHBOARD_USERNAME` and `DASHBOARD_PASSWORD`. `OWNER_ID` must also be set because dashboard changes use the configured bot owner identity.

The dashboard shows served users and active voice chats, lets the owner control playback and queues, updates per-chat music settings, manages authorized and sudo users, and broadcasts text with up to eight styled Telegram URL buttons to the bot's served groups. Buttons can be grouped into rows, and the composer previews the message and keyboard before sending.

The **YouTube cookies** dashboard page accepts Netscape-format cookie exports (up to 2 MiB) and write-only Batbin `COOKIES_LINK` values. Remote links are downloaded and validated immediately; uploaded cookie files take priority. Neither option requires environment/GitHub edits or a restart. Dashboard uploads and remote-link settings are encrypted in MongoDB and restored after a restart. The repository's Docker Compose setup also persists local cookie files in the `cookies_data` volume.

The **Audio delivery** page accepts MP3 files uploaded by the dashboard owner (up to 50 MiB), requires confirmation that the audio is owned or licensed for distribution, validates the configured channel and the bot's posting rights, and records Telegram's message ID after delivery. Save the destination's numeric channel ID in the dashboard before the first upload. Uploads are temporary; no YouTube URLs, search queries, or remote media downloads are accepted.

---

## 🖥️ System

| Variable | Default | Description |
| :--- | :--- | :--- |
| `PORT` | `8000` | Port for the web dashboard and debug pprof server |

---

> [!NOTE]
> Any change to `.env` or environment variables requires a **bot restart** to take effect.

<div align="center">

→ Next: [🍪 Cookies Setup](cookies/README.md) · [🌍 Languages](../internal/locales/README.md)

</div>
