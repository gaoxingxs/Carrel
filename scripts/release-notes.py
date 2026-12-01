"""Generate Chinese-first bilingual notes for the previous published release range."""

import argparse
import json
from pathlib import Path
import re
import subprocess
from urllib.parse import quote


def command(args, *, cwd=None):
    result = subprocess.run(args, cwd=cwd, capture_output=True, text=True, encoding="utf-8", check=True)
    return result.stdout


def resolve(ref, cwd=None):
    return command(["git", "rev-parse", "--verify", f"{ref}^{{commit}}"], cwd=cwd).strip()


def previous_release(releases, tag, head, cwd=None):
    # Use actual publication time, not /releases/latest's commit creation time.
    current = next((r for r in releases if r["tag_name"] == tag and not r["draft"]), None)
    cutoff = current.get("published_at") if current else None
    candidates = [r for r in releases if not r["draft"] and r.get("published_at") and r["tag_name"] != tag]
    candidates.sort(key=lambda r: (r["published_at"], r["tag_name"]), reverse=True)
    for release in candidates:
        if cutoff and release["published_at"] >= cutoff:
            continue
        base_tag = release["tag_name"]
        base = resolve(f"refs/tags/{base_tag}", cwd)
        result = subprocess.run(["git", "merge-base", "--is-ancestor", base, head], cwd=cwd, capture_output=True)
        if result.returncode == 0:
            return base_tag, base
        if result.returncode != 1:
            raise RuntimeError(f"Cannot check ancestry of release {base_tag}")
    return None, None


def changes(base, head, registry, cwd=None):
    revision = f"{base}..{head}" if base else head
    # A merge contributes its integration note once, rather than repeating its
    # branch commits. Squash/rebase merges are ordinary first-parent commits.
    fmt = "%H%x00%s%x00%(trailers:key=Release-Note-zh,valueonly)%x00%(trailers:key=Release-Note-en,valueonly)%x00"
    fields = command(["git", "log", "--first-parent", "--reverse", f"--format={fmt}", revision, "--"], cwd=cwd).split("\0")
    if fields[-1].strip():
        raise ValueError("Incomplete git log record")
    fields.pop()
    if len(fields) % 4:
        raise ValueError("Invalid git log record")
    result, missing = [], []
    for i in range(0, len(fields), 4):
        sha, subject, zh, en = (field.strip() for field in fields[i:i + 4])
        # Historical commits can contain just one recognized trailer. Allow
        # the translation registry to supply the missing language independently.
        fallback = registry.get(sha, {})
        note = {"zh": zh or fallback.get("zh", ""), "en": en or fallback.get("en", "")}
        zh, en = note.get("zh", "").strip(), note.get("en", "").strip()
        if (not re.search(r"[\u3400-\u9fff]", zh) or not re.search(r"[A-Za-z]", en)
                or re.search(r"[\u3400-\u9fff]", en) or "\n" in zh or "\n" in en):
            missing.append(f"{sha[:7]} {subject}")
        else:
            result.append({"sha": sha, "zh": zh, "en": en})
    if missing:
        raise ValueError("Missing or invalid bilingual notes. Add Release-Note-zh / Release-Note-en trailers, "
                         "or translations in docs/release-notes/commits.json:\n" + "\n".join(missing))
    return result


def render(repo, tag, base_tag, entries):
    if not re.fullmatch(r"[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+", repo):
        raise ValueError("Invalid GitHub repository")
    root = f"https://github.com/{repo}"
    target = quote(tag, safe="")
    compare = f"{root}/compare/{quote(base_tag, safe='')}...{target}" if base_tag else f"{root}/commits/{target}"
    output = []
    for language, title in (("zh", "中文"), ("en", "English")):
        output.extend([f"## {title}", ""])
        if language == "zh":
            scope = f"变更范围：`{base_tag}` → `{tag}`。" if base_tag else f"首次发布：`{tag}`。"
            empty, label = "本次没有新增提交。", "完整变更"
        else:
            scope = f"Changes from `{base_tag}` to `{tag}`." if base_tag else f"Initial release: `{tag}`."
            empty, label = "No new commits in this release.", "Full changelog"
        output.extend([scope, ""])
        for entry in entries:
            output.append(f"- {entry[language]} ([{entry['sha'][:7]}]({root}/commit/{entry['sha']}))")
        if not entries:
            output.append(empty)
        output.extend(["", f"[{label}]({compare})", ""])
        if language == "zh":
            output.extend(["---", ""])
    return "\n".join(output)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repo", required=True)
    parser.add_argument("--tag", required=True)
    parser.add_argument("--commit", default="HEAD")
    parser.add_argument("--registry", type=Path, default=Path("docs/release-notes/commits.json"))
    parser.add_argument("--releases", type=Path, help="Saved GitHub releases JSON for offline validation")
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    head = resolve(args.commit)
    data = (args.releases.read_text(encoding="utf-8") if args.releases else
            command(["gh", "api", f"repos/{args.repo}/releases?per_page=100", "--paginate", "--slurp"]))
    pages = json.loads(data)
    releases = [release for page in pages for release in page] if pages and isinstance(pages[0], list) else pages
    base_tag, base = previous_release(releases, args.tag, head)
    registry = json.loads(args.registry.read_text(encoding="utf-8"))
    entries = changes(base, head, registry)
    body = render(args.repo, args.tag, base_tag, entries)
    args.output.parent.mkdir(parents=True, exist_ok=True)
    args.output.write_bytes(body.encode("utf-8"))
    print(f"Release notes: {base_tag or '(initial release)'} -> {args.tag}, {len(entries)} bilingual changes")


if __name__ == "__main__":
    main()
