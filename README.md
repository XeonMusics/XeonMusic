# XeonMusic

## Dashboard-managed bot configuration

The owner-only **Bot configuration** dashboard page stores supported settings as encrypted MongoDB overrides. Save settings there and choose **Apply changes & restart** to activate them. Secrets are masked in the UI.

The first deployment still needs valid `API_ID`, `API_HASH`, `BOT_TOKEN`, `OWNER_ID`, dashboard login credentials, `MONGO_DB_URI`, `STRING_SESSIONS`, and `DASHBOARD_MASTER_KEY`. After dashboard overrides are saved, bot credentials and other supported values can be changed there without editing Render. Keep `MONGO_DB_URI`, `DB_NAME`, `STRING_SESSIONS`, `DASHBOARD_MASTER_KEY`, and `PORT` in Render; session strings and encryption/bootstrap settings are intentionally not editable in the dashboard. Keep the master key unchanged or existing encrypted overrides cannot be read.
