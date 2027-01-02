from urllib.parse import quote
from getpass import getpass
from pathlib import Path

host = input("Enter database host: ").strip()
user = input("Enter database username: ").strip()
password = getpass("Enter database password: ")

if not host or not user or not password:
    raise SystemExit("ERROR: All fields are required.")

encoded_password = quote(password, safe="")
encoded_user = quote(user, safe="")

uri = (
    f"postgresql://{encoded_user}:{encoded_password}"
    f"@{host}:5432/postgres?sslmode=require"
)

path = Path(".env")
lines = path.read_text().splitlines() if path.exists() else []

lines = [
    line for line in lines
    if not line.strip().startswith("DATABASE_URL=")
]

lines.append(f'DATABASE_URL="{uri}"')

path.write_text("\n".join(lines) + "\n")
path.chmod(0o600)

print("SUCCESS: Database URL configured.")
