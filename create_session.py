import getpass
import re
from pathlib import Path

from pyrogram import Client


env_path = Path(__file__).resolve().parent / ".env"
env_lines = env_path.read_text(encoding="utf-8").splitlines() if env_path.exists() else []


def env_value(name: str) -> str:
    prefix = f"{name}="
    for line in env_lines:
        if line.strip().startswith(prefix):
            return line.split("=", 1)[1].strip().strip("\"'")
    return ""


api_id_value = env_value("API_ID") or input("Telegram API ID: ").strip()
api_hash = env_value("API_HASH") or getpass.getpass("Telegram API Hash: ").strip()
if not api_id_value.isdigit() or not api_hash:
    raise SystemExit("A valid API_ID and API_HASH are required.")

with Client(
    "xeonmusic_assistant",
    api_id=int(api_id_value),
    api_hash=api_hash,
    in_memory=True,
) as app:
    session = app.export_session_string()

existing_sessions = env_value("STRING_SESSIONS")
updated_sessions = f"{existing_sessions},{session}" if existing_sessions else session
replacement = f"STRING_SESSIONS={updated_sessions}"

for index, line in enumerate(env_lines):
    if re.match(r"^\s*STRING_SESSIONS\s*=", line):
        env_lines[index] = replacement
        break
else:
    env_lines.append(replacement)

env_path.write_text("\n".join(env_lines) + "\n", encoding="utf-8")
print("Assistant session saved to .env (the session string was not displayed).")
