"""Print the text of a PDF, page by page, for OpenClose.

Runs with the portable Python bundled with the app (pypdf is installed into it
by scripts/fetch-deps.ps1 / build-mac.sh). pypdf applies each font's character
maps, so PDFs whose fonts use shifted/custom codes come out as real words.

Usage: python pdftext.py <file.pdf>
Exit codes: 0 ok, 3 password-protected, 4 unreadable.
"""
import sys

from pypdf import PdfReader


def main() -> int:
    try:
        reader = PdfReader(sys.argv[1])
        if reader.is_encrypted:
            try:
                if not reader.decrypt(""):
                    return 3
            except Exception:
                return 3
        pages = []
        total = 0
        for i, page in enumerate(reader.pages, 1):
            try:
                text = (page.extract_text() or "").strip()
            except Exception:
                text = ""
            if text:
                pages.append(f"--- Page {i} ---\n{text}")
                total += len(text)
            if total > 4_000_000:  # enough for any question; keeps memory sane
                break
    except Exception as exc:  # damaged or not a PDF
        print(f"unreadable: {exc}", file=sys.stderr)
        return 4
    sys.stdout.reconfigure(encoding="utf-8")
    sys.stdout.write("\n\n".join(pages))
    return 0


if __name__ == "__main__":
    sys.exit(main())
