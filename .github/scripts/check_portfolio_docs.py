"""Offline checks for the master landing-page README and its repository links.

This is deliberately a small validator for the README's Markdown conventions,
not a full CommonMark renderer or an external-link crawler. The implementation
checkout is supplied separately because master is a partial source snapshot.
"""

import argparse
from pathlib import Path
import re
from urllib.parse import unquote, urlsplit

REPOSITORY = "/Pablo-Loyola-Tantaruna/cloud-efficiency-engine"
INLINE_LINK = re.compile(r"!?\[([^\[\]\n]+)\]\(([^()\s]+)\)")
FENCE = re.compile(r"^\s{0,3}(`{3,}|~{3,})(.*)$")
DIVIDER = re.compile(r":?-{3,}:?")


def table_cells(line):
    return [cell.strip() for cell in re.split(r"(?<!\\)\|", line.strip()[1:-1])]


def split_prose(markdown):
    """Exclude fenced code, and reject incomplete fences."""
    prose = []
    fence = None
    for no, line in enumerate(markdown.splitlines(), start=1):
        match = FENCE.match(line)
        if fence:
            if (match and match[1][0] == fence[0] and len(match[1]) >= len(fence)
                    and not match[2].strip()):
                fence = None
            continue
        if match:
            fence = match[1]
        else:
            prose.append((no, line))
    if fence:
        raise ValueError("README contains an unclosed fenced code block")
    return prose


def check_tables(prose):
    block = []
    for no, line in [*prose, (0, "")]:
        if line.strip().startswith("|") and line.strip().endswith("|"):
            block.append((no, table_cells(line)))
            continue
        if block:
            header_no, header = block[0]
            if len(block) < 2 or not all(DIVIDER.fullmatch(cell) for cell in block[1][1]):
                raise ValueError(f"line {header_no}: table is missing its divider")
            for row_no, row in block[1:]:
                if len(row) != len(header):
                    raise ValueError(f"line {row_no}: table columns differ from header")
            block = []


def resolve_target(root, relative, kind=None):
    """Check paths without allowing a reference outside the supplied checkout."""
    root = root.resolve()
    relative = unquote(relative)
    candidate = root / relative
    if Path(relative).is_absolute() or not candidate.resolve().is_relative_to(root):
        raise ValueError(f"target is outside its checkout: {relative}")
    if not candidate.exists():
        raise ValueError(f"missing link target: {relative or '.'}")
    if kind == "blob" and not candidate.is_file():
        raise ValueError(f"expected file for blob link: {relative}")
    if kind == "tree" and not candidate.is_dir():
        raise ValueError(f"expected directory for tree link: {relative}")


def check_links(prose, portfolio, develop):
    checked = local = implementation = 0
    license_link = False
    for no, line in prose:
        # Code examples inside fenced blocks were removed above. These checks
        # intentionally support the inline-link convention used by the README.
        links = list(INLINE_LINK.finditer(line))
        if line.count("](") != len(links):
            raise ValueError(f"line {no}: malformed or unsupported inline link")
        for link in links:
            destination = urlsplit(link[2])
            if destination.scheme or destination.netloc:
                if destination.scheme != "https" or not destination.hostname:
                    raise ValueError(f"line {no}: external links must use HTTPS")
                if destination.username or destination.password:
                    raise ValueError(f"line {no}: URLs must not contain credentials")
                if destination.hostname != "github.com":
                    continue  # deliberately do not make external requests
                if not destination.path.startswith(REPOSITORY + "/"):
                    continue
                target = destination.path[len(REPOSITORY) + 1:].split("/", 2)
                if target[0] not in {"tree", "blob"}:
                    continue  # GitHub issues, releases, etc. are not file links.
                if len(target) < 2 or target[1] not in {"master", "develop"}:
                    raise ValueError(f"line {no}: unsupported repository branch")
                branch = target[1]
                relative = target[2] if len(target) == 3 else ""
                resolve_target(develop if branch == "develop" else portfolio,
                               relative, target[0])
                implementation += branch == "develop"
            else:
                # A fragment-only link refers to README; this checker validates
                # paths, not GitHub's renderer-dependent heading anchors.
                relative = destination.path or "README.md"
                resolve_target(portfolio, relative)
                license_link |= unquote(relative) == "LICENSE"
                local += 1
            checked += 1
    if not implementation:
        raise ValueError("README must link to the develop implementation")
    if not license_link:
        raise ValueError("README must link to the local LICENSE")
    return checked, local, implementation


def check_readme(portfolio, develop):
    readme = portfolio / "README.md"
    markdown = readme.read_text(encoding="utf-8")
    if not markdown.strip():
        raise ValueError("README is empty")
    if not (portfolio / "LICENSE").read_text(encoding="utf-8").strip():
        raise ValueError("LICENSE is empty")
    if not (develop / "go.mod").is_file():
        raise ValueError("develop checkout lacks go.mod")
    prose = split_prose(markdown)
    headings = [line for _, line in prose if re.match(r"^#\s+\S", line)]
    if len(headings) != 1:
        raise ValueError("README must have exactly one nonempty level-one heading")
    check_tables(prose)
    return check_links(prose, portfolio, develop)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--portfolio-root", type=Path, required=True)
    parser.add_argument("--develop-root", type=Path, required=True)
    args = parser.parse_args()
    try:
        checked, local, implementation = check_readme(args.portfolio_root, args.develop_root)
    except (OSError, ValueError) as error:
        parser.exit(1, f"README validation failed: {error}\n")
    print(f"README passed: {checked} repository/local links "
          f"({local} local, {implementation} develop); heading, fences, tables, LICENSE and go.mod")


if __name__ == "__main__":
    main()
