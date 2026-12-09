"""Offline synthetic data generator; this module never connects to an app."""
import argparse
from dataclasses import dataclass
import hashlib
import json
from pathlib import Path

MAX_RAW_BYTES = 64 * 1024
MARKER = "BANK-REBUILD-STAGE2"
SCOPE_LITERAL = "S2ScopesSharedExact351"


@dataclass(frozen=True)
class Upload:
    name: str
    media_type: str
    data: bytes
    expect: str
    canonical: str | None = None


def uploads() -> tuple[Upload, ...]:
    txt = f"{MARKER} S2TextApprovedExact211 合成正文\nNo bank data.\n"
    md = f"# {MARKER} S2MarkdownApprovedExact212\n\n**Synthetic** plain input.\n"
    markdown = f"# {MARKER} S2MarkdownExtensionExact213\n\nSynthetic file.\n"
    prefix = f"{MARKER} 字".encode()
    bound = prefix + b"B" * (MAX_RAW_BYTES - len(prefix))
    return (
        Upload("controlled-utf8.TXT", "text/plain", b"\xef\xbb\xbf" + txt.replace("\n", "\r\n").encode(), "private_draft", txt.strip()),
        Upload("controlled-utf8.md", "text/markdown", md.encode(), "private_draft", md.strip()),
        Upload("controlled-utf8.markdown", "text/markdown", markdown.encode(), "private_draft", markdown.strip()),
        Upload("controlled-max.txt", "text/plain", bound, "private_draft", bound.decode()),
        Upload("controlled-oversize.txt", "text/plain", bound + b"X", "reject_size"),
        Upload("controlled-non-utf8.txt", "text/plain", b"fixture \x80\n", "reject_encoding"),
        Upload("controlled-blank.txt", "text/plain", b" \t\r\n", "reject_empty"),
        Upload("controlled-empty.txt", "text/plain", b"", "reject_empty"),
        Upload("controlled-unsupported.csv", "text/csv", f"{MARKER},synthetic\n".encode(), "reject_extension"),
    )


def scope_documents() -> dict:
    """Only runtime provisioning assigns real synthetic workspace/library IDs."""
    return {
        "query": SCOPE_LITERAL,
        "libraries": [
            {"alias": alias, "title": f"{MARKER} {alias} memo",
             "body": f"{MARKER} {SCOPE_LITERAL} {canary} synthesized for this library."}
            for alias, canary in (
                ("ordinary-a", "S2OnlyA753"), ("ordinary-b", "S2OnlyB754"),
                ("out-of-selection", "S2Outside755"), ("other-workspace", "S2Other756"),
            )
        ],
        "expect_selected_a": ["ordinary-a"],
        "expect_selected_a_b": ["ordinary-a", "ordinary-b"],
        "expect_selected_a_with_foreign_or_unknown": [],
    }


def generate(directory: Path) -> Path:
    root = Path(__file__).resolve().parents[2]
    dst = directory.resolve()
    if dst.is_relative_to(root):
        raise ValueError("Synthetic output must be outside the repository")
    dst.mkdir(mode=0o700)
    entries = []
    for upload in uploads():
        target = dst / upload.name
        with target.open("xb") as f:
            f.write(upload.data)
        entries.append({"name": upload.name, "media_type": upload.media_type, "expect": upload.expect,
                        "raw_bytes": len(upload.data), "sha256": hashlib.sha256(upload.data).hexdigest(),
                        "canonical_sha256": None if upload.canonical is None else hashlib.sha256(upload.canonical.encode()).hexdigest()})
    manifest = dst / "fixtures.json"
    with manifest.open("x", encoding="utf-8") as f:
        json.dump({"synthetic_only": True, "uploads": entries, "ordinary_lexical": scope_documents()}, f,
                  ensure_ascii=False, indent=2)
        f.write("\n")
    return manifest


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", type=Path, required=True, help="fresh scratch directory, outside the repository")
    args = parser.parse_args()
    print(generate(args.output))


if __name__ == "__main__":
    main()
