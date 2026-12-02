"""Check repository formatting and local secret-file conventions."""

import argparse
import subprocess
from pathlib import Path

TEXT_EXTENSIONS = {".md", ".py", ".yml", ".yaml", ".toml", ".go", ".sql",
                   ".html", ".css", ".js", ".json", ".ts", ".tsx", ".sh"}
TEXT_FILENAMES = {".editorconfig", ".gitignore", ".env.example", "Makefile"}


def check_formatting():
    output = subprocess.check_output(
        ["git", "ls-files", "-z", "--cached", "--others", "--exclude-standard"]
    )
    errors = []
    for filename in sorted(set(output.decode().split("\0")) - {""}):
        path = Path(filename)
        if not path.is_file() or path.is_symlink():
            continue
        if path.name not in TEXT_FILENAMES and path.suffix not in TEXT_EXTENSIONS:
            continue

        try:
            content = path.read_bytes().decode("utf-8")
        except UnicodeDecodeError:
            errors.append(f"{path}: expected UTF-8 text")
            continue
        if "\r" in content or (content and not content.endswith("\n")):
            errors.append(f"{path}: expected LF line endings and a final newline")
        for number, line in enumerate(content.splitlines(), start=1):
            if line.endswith((" ", "\t")):
                errors.append(f"{path}:{number}: trailing whitespace")
    return errors


def check_environment():
    errors = []
    for filename, expected_ignored in {
        ".env": True,
        ".env.production": True,
        "backend/.env.local": True,
        ".env.example": False,
    }.items():
        result = subprocess.run(
            ["git", "check-ignore", "--no-index", "--verbose", "-z", "--stdin"],
            input=filename.encode() + b"\0",
            capture_output=True,
        )
        # Verbose output includes negated patterns such as !.env.example.
        fields = result.stdout.split(b"\0")
        ignored = len(fields) >= 4 and not fields[2].startswith(b"!")
        if result.returncode not in (0, 1) or ignored != expected_ignored:
            errors.append(f"{filename}: unexpected git check-ignore result")

    entries = {}
    for line in Path(".env.example").read_text(encoding="utf-8").splitlines():
        if not line or line.startswith("#"):
            continue
        name, separator, value = line.partition("=")
        if not separator or name in entries:
            errors.append("Invalid or duplicate assignment in .env.example")
            continue
        entries[name] = value

    for name in ("DATABASE_URL", "BOOTSTRAP_ADMIN_EMAIL", "BOOTSTRAP_ADMIN_PASSWORD"):
        if entries.get(name) != "":
            errors.append(f".env.example: {name} must be present and empty")
    return errors


def main():
    checks = {"formatting": check_formatting, "environment": check_environment}
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("check", choices=checks)
    args = parser.parse_args()

    errors = checks[args.check]()
    if errors:
        parser.exit(1, "\n".join(errors) + "\n")
    print(f"Foundation {args.check} check passed.")


if __name__ == "__main__":
    main()
