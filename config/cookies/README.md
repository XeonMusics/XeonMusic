<div align="center">

# 🍪 YouTube Cookies

**Authenticate `yt-dlp` with YouTube — bypass age restrictions, region locks & bot detection**

[![batbin](https://img.shields.io/badge/setup-batbin-blue?style=flat-square)](https://batbin.me)
[![refresh](https://img.shields.io/badge/refresh-every%202--4%20days-orange?style=flat-square)]

</div>

---

## 🖥️ Method 1 — Dashboard Upload <sub><i>recommended</i></sub>

Sign in to the music dashboard, open **YouTube cookies**, choose a Netscape-format `cookies.txt` export, and select **Save and use for downloads**. The uploaded file takes priority over other cookie files and applies to future downloads without a bot restart or changes to `.env` or GitHub. The dashboard never displays the cookie contents.

Cookies are stored on the bot host in `config/cookies/dashboard-upload.txt`. Dashboard uploads and remote-link settings are also encrypted in MongoDB, so they are restored after a container restart or redeployment. The repository's Docker Compose setup also mounts a named `cookies_data` volume at this directory. `docker compose down -v` removes that volume; MongoDB restoration still preserves dashboard-managed cookies. If your deployment uses an ephemeral filesystem, keep MongoDB configured and use a stable `DASHBOARD_MASTER_KEY`.

The same dashboard page also has a write-only **Remote COOKIES_LINK** field and an **Open Batbin** button. Add one or more HTTPS Batbin paste links; the dashboard downloads and validates the cookie files immediately. Dashboard links take priority over environment links, and the link values are not returned to the browser. Dashboard-managed links are encrypted in MongoDB and restored after a restart.

---

## 🚀 Method 2 — Remote via Batbin

Use this option when you prefer `COOKIES_LINK` or the bot host does not retain local files.

**1 · Export cookies**
Use a browser extension like [Get cookies.txt](https://chrome.google.com/webstore/detail/get-cookiestxt-/) to export your YouTube cookies in **Netscape format**.

**2 · Upload to Batbin**
Paste the cookie text into [batbin.me](https://batbin.me) and create a paste.

**3 · Set the link**
Copy the paste link into **Remote COOKIES_LINK** in the dashboard, or add it to `.env`:

```bash
COOKIES_LINK="https://batbin.me/paste_id"
```

> [!TIP]
> The dashboard accepts up to ten links separated by spaces or new lines. Environment configuration also supports multiple space-separated URLs:
> `COOKIES_LINK="https://batbin.me/id1 https://batbin.me/id2"`

---

## 📁 Method 3 — Local File

Place any Netscape-formatted `.txt` cookie file directly into `config/cookies/`:

```
config/cookies/
├── account1.txt
└── account2.txt
```

The bot automatically picks a **random** `.txt` file each time.

---

## 🔧 Troubleshooting

<details>
<summary><b>"Sign in to confirm you're not a bot"</b></summary>

Your cookies have expired or were exported incorrectly.
<br>→ When multiple cookie files are configured, the bot tries each one. If they are all rejected, re-export fresh cookies from your browser and update the Batbin paste or local file; the bot cannot renew revoked cookies.
</details>

<details>
<summary><b>"No cookie files found"</b></summary>

<br>→ Verify `COOKIES_LINK` is correct, or that your local file has a `.txt` extension.
</details>

---

## 💡 Tips

- 🔒 **Security** — never commit real cookies to Git; use the dashboard, `COOKIES_LINK`, or keep them local.
- 🔄 **Refresh** — YouTube cookies expire fast; update every **2–4 days** or when downloads fail.
- 📦 **Redundancy** — use cookies from multiple accounts to reduce rate limits.

---

<div align="center">

← [⚙️ Environment Variables](../README.md)

</div>
