#!/usr/bin/env python3
"""ste_lint: mechanical ASD-STE100 checks for Markdown and plain text.

The script finds only what a pattern can find. The judgment rules (voice,
procedural or descriptive classification, multi-word nouns, one instruction
per sentence) stay with the writer.

Usage:
    ste_lint.py [--type auto|procedural|descriptive] [--strict] FILE... | -

Exit codes:
    0  no findings
    1  one or more findings
    2  usage or input error
"""

from __future__ import annotations

import argparse
import re
import sys
from collections import Counter
from dataclasses import dataclass

PROCEDURAL_LIMIT = 20  # Rule 5.1
DESCRIPTIVE_LIMIT = 25  # Rule 6.3
PARAGRAPH_LIMIT = 6  # Rule 6.6


@dataclass
class Finding:
    path: str
    line: int
    rule: str
    message: str
    excerpt: str


@dataclass
class Unit:
    """A block of prose: one paragraph, one list item, one heading, or one table row."""

    kind: str  # prose | numbered | bullet | heading | table
    text: str
    line_starts: list[tuple[int, int]]  # (offset in text, source line number)

    def line_at(self, offset: int) -> int:
        line = self.line_starts[0][1]
        for start, number in self.line_starts:
            if start > offset:
                break
            line = number
        return line


# --- Masking -----------------------------------------------------------------
# Rule 8.6: code, quoted text, and identifiers count as one word and are exempt
# from the vocabulary rules. Each one becomes a single placeholder token.

PLACEHOLDER = "QTOKEN"

INLINE_CODE = re.compile(r"`+[^`]+`+")
DOUBLE_QUOTED = re.compile(r"\"[^\"\n]+\"|“[^”\n]+”")
MD_LINK = re.compile(r"!?\[([^\]]*)\]\([^)]*\)")
URL = re.compile(r"https?://\S+")
EMPHASIS = re.compile(r"(\*\*|__|\*|_)(?=\S)(.+?)(?<=\S)\1")
HTML_TAG = re.compile(r"<[^>]+>")


def mask(text: str) -> str:
    text = INLINE_CODE.sub(PLACEHOLDER, text)
    text = MD_LINK.sub(r"\1", text)
    text = URL.sub(PLACEHOLDER, text)
    text = DOUBLE_QUOTED.sub(PLACEHOLDER, text)
    text = HTML_TAG.sub("", text)
    text = EMPHASIS.sub(r"\2", text)
    return text


# --- Document parsing ----------------------------------------------------------

FENCE = re.compile(r"^\s*(```|~~~)")
HEADING = re.compile(r"^\s{0,3}#{1,6}\s+")
NUMBERED = re.compile(r"^\s*\d+[.)]\s+")
BULLET = re.compile(r"^\s*[-*+]\s+")
BLOCKQUOTE = re.compile(r"^\s*(>\s?)+")
TABLE_RULE = re.compile(r"^\s*\|?\s*:?-{3,}")


def parse_units(lines: list[str]) -> list[Unit]:
    units: list[Unit] = []
    current: Unit | None = None
    in_fence = False
    in_front_matter = bool(lines) and lines[0].strip() == "---"

    def flush() -> None:
        nonlocal current
        if current is not None and current.text.strip():
            units.append(current)
        current = None

    for number, raw in enumerate(lines, start=1):
        if in_front_matter:
            if number > 1 and raw.strip() == "---":
                in_front_matter = False
            continue
        if FENCE.match(raw):
            flush()
            in_fence = not in_fence
            continue
        if in_fence:
            continue

        line = BLOCKQUOTE.sub("", raw).rstrip()
        if not line.strip():
            flush()
            continue
        if TABLE_RULE.match(line):
            continue

        if line.lstrip().startswith("|"):
            flush()
            cells = " . ".join(c.strip() for c in line.strip().strip("|").split("|"))
            units.append(Unit("table", mask(cells), [(0, number)]))
            continue
        if HEADING.match(line):
            flush()
            units.append(Unit("heading", mask(HEADING.sub("", line)), [(0, number)]))
            continue
        if NUMBERED.match(line) or BULLET.match(line):
            flush()
            kind = "numbered" if NUMBERED.match(line) else "bullet"
            body = NUMBERED.sub("", line) if kind == "numbered" else BULLET.sub("", line)
            current = Unit(kind, mask(body), [(0, number)])
            continue

        # Continuation of the current paragraph or list item.
        if current is None:
            current = Unit("prose", "", [])
        current.line_starts.append((len(current.text), number))
        current.text += (" " if current.text else "") + mask(line.strip())

    flush()
    return units


# --- Sentences and word count --------------------------------------------------

PROTECTED_ABBREVIATIONS = re.compile(
    r"\b(e\.g|i\.e|etc|vs|cf|approx|Fig|No|Mr|Ms|Dr|St)\.", re.IGNORECASE
)
SENTENCE_END = re.compile(r"(?<=[.!?:])\s+(?=[A-Z0-9(\"'“]|" + PLACEHOLDER + r")")
PARENTHETICAL = re.compile(r"\([^()]*\)")  # Rule 8.5
UNITS = (
    r"ms|s|sec|min|h|KB|MB|GB|TB|KiB|MiB|GiB|TiB|%|px|rpm|V|A|W|Hz|kHz|MHz|GHz"
    r"|mm|cm|m|km|kg|g|°C|°F|psi|bar|Nm|UTC"
)
NUMBER_WITH_UNIT = re.compile(r"\b\d[\d.,:]*\s?(?:" + UNITS + r")\b")  # Rule 8.6


def split_sentences(text: str) -> list[tuple[int, str]]:
    """Return (offset, sentence) pairs. Offsets index into the original text."""
    guarded = PROTECTED_ABBREVIATIONS.sub(lambda m: m.group(0).replace(".", "\x00"), text)
    sentences: list[tuple[int, str]] = []
    start = 0
    for match in SENTENCE_END.finditer(guarded):
        chunk = text[start : match.start()].strip()
        if chunk:
            sentences.append((start, chunk))
        start = match.end()
    tail = text[start:].strip()
    if tail:
        sentences.append((start, tail))
    return sentences


def word_count(sentence: str) -> int:
    collapsed = PARENTHETICAL.sub(" PAREN ", sentence)
    collapsed = NUMBER_WITH_UNIT.sub(" NUM ", collapsed)
    return len(re.findall(r"[^\s—–]+", collapsed))


# --- Sentence-level patterns -----------------------------------------------------
# Each entry: (rule, message, compiled pattern). Rule numbers must exist in
# SKILL.md. "SLOP" marks the skill's own substitution table, not an STE rule.


def words(*items: str) -> str:
    return r"\b(?:" + "|".join(items) + r")\b"


PAST_PARTICIPLE_EXCEPTIONS = {
    "need", "needs", "speed", "feed", "seed", "bed", "red", "shed", "embed",
    "hundred", "sacred", "kindred",
}
IRREGULAR_PARTICIPLES = (
    "been|done|gone|made|run|set|built|sent|seen|found|got|gotten|put|written"
    "|taken|given|known|shown|begun|broken|chosen|driven|fallen|held|kept|left"
    "|lost|met|paid|read|said|sold|spent|split|stood|told|thought|won"
)

PATTERNS: list[tuple[str, str, re.Pattern[str]]] = [
    ("4.2", "contraction: write the full form",
     re.compile(r"\b\w+(?:n['’]t|['’]ll|['’]re|['’]ve|['’]d|['’]m)\b"
                r"|\b(?:it|that|there|here|what|let|who)['’]s\b", re.IGNORECASE)),
    ("3.4", "perfect tense: use simple past or simple present",
     re.compile(r"\b(?:has|have|had)\s+(?:not\s+|already\s+|just\s+|never\s+)?"
                r"(?:" + IRREGULAR_PARTICIPLES + r"|\w+ed)\b", re.IGNORECASE)),
    ("3.4", "progressive passive: use active voice and a simple tense",
     re.compile(words("is being", "are being", "was being", "were being"), re.IGNORECASE)),
    ("3.2", "progressive tense: use a simple tense",
     re.compile(r"\b(?:am|is|are|was|were|be)\s+(?:not\s+)?(?!being\b)\w{3,}ing\b", re.IGNORECASE)),
    ("3.2", "unapproved modal: use can, will, or must (see the modal ladder)",
     re.compile(words("should", "would", "might", "could", "shall", "ought to")
                + r"|\bmay\b(?!\s+\d)", re.IGNORECASE)),
    ("3.5", "-ing verb after a comma: start a new sentence with a real subject "
            "(ignore if the word is a noun)",
     re.compile(r",\s+(?!during\b|nothing\b|something\b|everything\b|anything\b)"
                r"[a-z]{3,}ing\b(?!,|\s+(?:or|and)\b)")),
    ("8.1", "semicolon: write two sentences", re.compile(r";")),
    ("GR-6", "Latin abbreviation: write 'for example', 'that is', or name the items",
     re.compile(r"\b(?:e\.g|i\.e|etc|cf|viz)\b\.?|\bet al\b\.?", re.IGNORECASE)),
    ("9.3", "phrasal verb: use one verb (install, configure, do, find, examine)",
     re.compile(
         r"\b(?:set|sets|setting)\s+up\b"
         r"|\b(?:carr(?:y|ies|ied|ying))\s+out\b"
         r"|\b(?:find|finds|found|finding|figure|figures|figured|figuring|work|works|worked"
         r"|working|sort|sorts|sorted|sorting|point|points|pointed|pointing)\s+out\b"
         r"|\b(?:look|looks|looked|looking)\s+(?:into|up)\b"
         r"|\b(?:go|goes|went|going|come|comes|came|coming)\s+(?:down|up)\b"
         r"|\b(?:bring|brings|brought|bringing|spin|spins|spun|spinning|end|ends|ended"
         r"|ending|give|gives|gave|giving|pick|picks|picked|picking)\s+up\b"
         r"|\b(?:fill|fills|filled|filling)\s+(?:in|out)\b"
         r"|\b(?:tear|tears|tore|tearing)\s+down\b"
         r"|\b(?:run|runs|ran|running)\s+into\b",
         re.IGNORECASE)),
    ("1.14", "British spelling: use American English",
     re.compile(words(
         "colours?", "behaviours?", "favours?", r"organis\w*",
         r"initialis\w*", r"serialis\w*", r"normalis\w*", r"optimis\w*", r"customis\w*",
         r"recognis\w*", r"analys(?:e|ed|es|ing)", "centres?", "catalogues?", "cancelled",
         "cancelling", "labelled", "labelling", "modelled", "modelling", "licenced",
     ), re.IGNORECASE)),
    ("SLOP", "filler or inflated word: delete it or use the plain word",
     re.compile(words(
         "leverag(?:e|es|ed|ing)", r"utili[sz]\w*", "in order to", "prior to",
         "it is worth noting", "it['’]s worth noting", "it is important to",
         "it['’]s important to", "crucially", "simply", "just", "easily", "seamless(?:ly)?",
         "effortless(?:ly)?", "robust", "powerful", "comprehensive", "performant",
         "functionality", "enables you to", "allows you to", "is designed to", "aims to",
         r"facilitat\w*", "dive into", r"delv\w*", "when it comes to", "in the event that",
         "due to the fact that", "as needed", "as necessary", "gracefully", "out of the box",
         "under the hood", "blazingly", "state-of-the-art", r"streamlin\w*", "plethora",
         "myriad", r"tackl\w*",
     ), re.IGNORECASE)),
    ("SLOP", "'and/or': pick one, or write 'X, or Y, or both'",
     re.compile(r"\band/or\b", re.IGNORECASE)),
]

# Strict mode: words the dictionary rejects in the listed use. The script cannot
# tag parts of speech, so each hit needs a human decision.
STRICT_PATTERNS: list[tuple[str, str, re.Pattern[str]]] = [
    ("1.1", "rejected as a verb in strict mode: use 'make sure that'",
     re.compile(words(r"check(?:s|ed|ing)?", r"verif(?:y|ies|ied|ying)",
                      r"confirm(?:s|ed|ing)?", r"ensur(?:e|es|ed|ing)"), re.IGNORECASE)),
    ("1.1", "rejected verb in strict mode: use 'operate' (run) or 'do' (execute)",
     re.compile(words(r"run(?:s|ning)?", "ran", r"execut(?:e|es|ed|ing)"), re.IGNORECASE)),
    ("1.1", "rejected verb in strict mode: use 'show'",
     re.compile(words(r"display(?:s|ed|ing)?", r"render(?:s|ed|ing)?"), re.IGNORECASE)),
    ("1.1", "rejected verb in strict mode: use 'erase' (data) or 'remove' (physical)",
     re.compile(words(r"delet(?:e|es|ed|ing)", r"destroy(?:s|ed|ing)?"), re.IGNORECASE)),
    ("1.2", "'test' is a noun only: write 'do a test'",
     re.compile(r"\b(?:to|must|can|will)\s+test\b|\btest(?:s|ed)\s+the\b", re.IGNORECASE)),
    ("1.3", "'above'/'below' are physical positions only: write 'more than'/'less than'",
     re.compile(r"\b(?:above|below)\s+(?:\d|" + PLACEHOLDER + r")", re.IGNORECASE)),
    ("1.3", "'follow' means 'come after' only: write 'obey' for instructions",
     re.compile(r"\bfollow(?:s|ed|ing)?\s+(?:the\s+|these\s+|this\s+)?"
                r"(?:instructions?|rules?|steps?|guidelines?|procedures?)\b", re.IGNORECASE)),
]

# Rule 5.4 applies to commands. A sentence counts as a command when it is in a
# procedural unit or starts with one of these verbs.
IMPERATIVE_STARTS = {
    "add", "apply", "build", "change", "check", "click", "close", "commit", "configure",
    "connect", "copy", "create", "decrease", "delete", "deploy", "disconnect", "do",
    "edit", "enable", "disable", "ensure", "enter", "get", "increase", "install", "make",
    "move", "open", "pull", "push", "read", "remove", "replace", "restart", "run",
    "select", "send", "set", "start", "stop", "type", "update", "use", "verify", "write",
}
TRAILING_CONDITION = re.compile(r"\S\s+(if|when|unless|once)\s", re.IGNORECASE)

# Rules 1.11 and 9.4: one concept, one word, across the whole document.
SYNONYM_FAMILIES: dict[str, dict[str, re.Pattern[str]]] = {
    "check/verify": {
        "check": re.compile(words(r"check(?:s|ed|ing)?"), re.IGNORECASE),
        "verify": re.compile(words(r"verif(?:y|ies|ied|ying)"), re.IGNORECASE),
        "confirm": re.compile(words(r"confirm(?:s|ed|ing)?"), re.IGNORECASE),
        "ensure": re.compile(words(r"ensur(?:e|es|ed|ing)"), re.IGNORECASE),
        "validate": re.compile(words(r"validat(?:e|es|ed|ing)"), re.IGNORECASE),
        "make sure": re.compile(words("make sure", "makes sure"), re.IGNORECASE),
    },
    "configuration": {
        "config": re.compile(words("configs?"), re.IGNORECASE),
        "configuration": re.compile(words("configurations?"), re.IGNORECASE),
        "settings": re.compile(words("settings"), re.IGNORECASE),
        "options": re.compile(words("options"), re.IGNORECASE),
    },
    "run/execute": {
        "run": re.compile(words(r"run(?:s|ning)?", "ran"), re.IGNORECASE),
        "execute": re.compile(words(r"execut(?:e|es|ed|ing)"), re.IGNORECASE),
        "invoke": re.compile(words(r"invok(?:e|es|ed|ing)"), re.IGNORECASE),
        "launch": re.compile(words(r"launch(?:es|ed|ing)?"), re.IGNORECASE),
    },
    "delete/remove": {
        "delete": re.compile(words(r"delet(?:e|es|ed|ing)"), re.IGNORECASE),
        "remove": re.compile(words(r"remov(?:e|es|ed|ing)"), re.IGNORECASE),
        "erase": re.compile(words(r"eras(?:e|es|ed|ing)"), re.IGNORECASE),
        "drop": re.compile(words(r"drop(?:s|ped|ping)?"), re.IGNORECASE),
        "destroy": re.compile(words(r"destroy(?:s|ed|ing)?"), re.IGNORECASE),
    },
}


def excerpt(sentence: str, start: int = 0, end: int | None = None, width: int = 70) -> str:
    end = len(sentence) if end is None else end
    left = max(0, start - 20)
    right = min(len(sentence), max(end + 20, left + width))
    snippet = sentence[left:right].replace(PLACEHOLDER, "`…`")
    return ("…" if left > 0 else "") + snippet + ("…" if right < len(sentence) else "")


def is_procedural(unit: Unit, sentence: str, text_type: str) -> bool:
    if text_type == "procedural":
        return True
    if text_type == "descriptive":
        return False
    if unit.kind == "numbered":
        return True
    first = re.match(r"[A-Za-z]+", sentence)
    if first and first.group(0).lower() in IMPERATIVE_STARTS:
        return True
    # "If X, do Y." is a command with its condition first.
    after_condition = re.match(r"(?:if|when|before|after|unless)\b[^,]*,\s*([A-Za-z]+)",
                               sentence, re.IGNORECASE)
    return bool(after_condition) and after_condition.group(1).lower() in IMPERATIVE_STARTS


def lint(path: str, source: str, text_type: str, strict: bool) -> list[Finding]:
    findings: list[Finding] = []
    units = parse_units(source.splitlines())
    patterns = PATTERNS + (STRICT_PATTERNS if strict else [])
    family_hits: dict[str, Counter[str]] = {name: Counter() for name in SYNONYM_FAMILIES}
    family_first_line: dict[str, int] = {}

    for unit in units:
        sentences = split_sentences(unit.text)

        if unit.kind == "prose" and len(sentences) > PARAGRAPH_LIMIT:
            findings.append(Finding(
                path, unit.line_at(0), "6.6",
                f"paragraph has {len(sentences)} sentences (limit {PARAGRAPH_LIMIT})",
                excerpt(sentences[0][1])))

        for offset, sentence in sentences:
            line = unit.line_at(offset)
            procedural = is_procedural(unit, sentence, text_type)

            if unit.kind not in ("heading", "table"):
                count = word_count(sentence)
                limit = PROCEDURAL_LIMIT if procedural else DESCRIPTIVE_LIMIT
                if count > limit:
                    rule = "5.1" if procedural else "6.3"
                    kind = "procedural" if procedural else "descriptive"
                    findings.append(Finding(
                        path, line, rule,
                        f"{count} words ({kind} limit {limit})", excerpt(sentence)))

            for rule, message, pattern in patterns:
                for match in pattern.finditer(sentence):
                    token = match.group(0).lower()
                    if rule == "3.4" and token.split()[-1] in PAST_PARTICIPLE_EXCEPTIONS:
                        continue
                    findings.append(Finding(
                        path, line, rule, f"{message}: '{match.group(0)}'",
                        excerpt(sentence, match.start(), match.end())))

            if procedural and unit.kind not in ("heading", "table"):
                match = TRAILING_CONDITION.search(sentence)
                if match:
                    findings.append(Finding(
                        path, line, "5.4",
                        f"condition after the command: move '{match.group(1)} …' to the "
                        "start of the sentence and add a comma",
                        excerpt(sentence, match.start(1), match.end(1))))

            for family, members in SYNONYM_FAMILIES.items():
                for member, pattern in members.items():
                    hits = len(pattern.findall(sentence))
                    if hits:
                        family_hits[family][member] += hits
                        family_first_line.setdefault(family, line)

    for family, counts in family_hits.items():
        if len(counts) > 1:
            listing = ", ".join(f"{word} ×{n}" for word, n in counts.most_common())
            findings.append(Finding(
                path, family_first_line[family], "1.11",
                f"synonym rotation for '{family}': {listing}. Pick one word",
                ""))

    findings.sort(key=lambda f: f.line)
    return findings


def main(argv: list[str]) -> int:
    parser = argparse.ArgumentParser(
        description="Mechanical ASD-STE100 checks. Judgment rules stay with the writer.")
    parser.add_argument("files", nargs="+", help="Markdown or text files, or '-' for stdin")
    parser.add_argument(
        "--type", choices=("auto", "procedural", "descriptive"), default="auto",
        help="sentence limit: procedural=20, descriptive=25. auto uses 20 for numbered "
             "list items and sentences that start with a command verb, 25 for the rest")
    parser.add_argument(
        "--strict", action="store_true",
        help="also flag words the STE dictionary rejects (check, verify, run, delete...)")
    args = parser.parse_args(argv)

    all_findings: list[Finding] = []
    for path in args.files:
        try:
            if path == "-":
                source, label = sys.stdin.read(), "<stdin>"
            else:
                with open(path, encoding="utf-8") as handle:
                    source, label = handle.read(), path
        except OSError as err:
            print(f"ste_lint: read {path}: {err}", file=sys.stderr)
            return 2
        except UnicodeDecodeError as err:
            print(f"ste_lint: decode {path} as UTF-8: {err}", file=sys.stderr)
            return 2
        all_findings.extend(lint(label, source, args.type, args.strict))

    for f in all_findings:
        suffix = f"  «{f.excerpt}»" if f.excerpt else ""
        print(f"{f.path}:{f.line}: [{f.rule}] {f.message}{suffix}")

    if all_findings:
        by_rule = Counter(f.rule for f in all_findings)
        summary = ", ".join(f"{rule} ×{n}" for rule, n in sorted(by_rule.items()))
        print(f"\n{len(all_findings)} findings ({summary}). "
              "Judgment checks are not included: see references/checklist.md.")
        return 1
    print("No mechanical findings. Judgment checks are not included: "
          "see references/checklist.md.")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
