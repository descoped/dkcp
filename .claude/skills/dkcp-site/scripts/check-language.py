#!/usr/bin/env python3
"""Finds rejected phrases and headings in Markdown files and prints the term to use.

The phrases come from the table "Rejected phrases" in references/language.md, and the page titles from the table "The
pages" in references/pages.md. Code blocks, inline code and front matter keys are not checked. The check finds known
faults only: read the text too.

Usage: check-language.py <file or folder>...
Exit status 0 when nothing is found, 1 when something is, 2 when a path or the table cannot be read.
"""
import os
import re
import sys

TABLE = os.path.join(os.path.dirname(os.path.abspath(__file__)), '..', 'references', 'language.md')


PAGES = os.path.join(os.path.dirname(os.path.abspath(__file__)), '..', 'references', 'pages.md')


def fail(message):
    print(message, file=sys.stderr)
    sys.exit(2)


def phrases():
    """The (phrase, advice) pairs of the table, longest phrase first."""
    text = open(TABLE, encoding='utf-8').read()
    section = re.search(r'^## Rejected phrases\n(.*?)(?=^## )', text, re.M | re.S)
    pairs = []
    for row in re.findall(r'^\| (.+?) \| (.+?) \|$', section.group(1) if section else '', re.M):
        if row[0] != 'Do not write':
            pairs += [(p.strip(), row[1]) for p in row[0].split(';') if p.strip()]
    if not pairs:
        fail('no phrases in %s' % TABLE)
    return sorted(pairs, key=lambda pair: -len(pair[0]))


def titles():
    """The title of each page by its path in the repository."""
    rows = re.findall(r'^\| `(docs/[^`]+\.md)` \| (.+?) \|', open(PAGES, encoding='utf-8').read(), re.M)
    return dict(rows) or fail('no pages in %s' % PAGES)


def blank(match):
    """Spaces in place of the match, so that line numbers stay right."""
    return re.sub(r'[^\n]', ' ', match.group(0))


def markdown(paths):
    for path in paths:
        if os.path.isdir(path):
            for folder, _, names in sorted(os.walk(path)):
                yield from (os.path.join(folder, n) for n in sorted(names) if n.endswith('.md'))
        elif os.path.isfile(path):
            yield path
        else:
            fail('no such file or folder: %s' % path)


if len(sys.argv) < 2:
    fail(__doc__)
rules = [(re.compile(r'(?<!\w)' + r'\s+'.join(map(re.escape, p.split())) + r'(?!\w)', re.I), a) for p, a in phrases()]
HEADING = re.compile(r'^(?:#{1,6} |title: *"?)(?:What|How|Why|Where|When|Which|Keep|Keeping|Decide|Read|Get|Give|After|Before)\b(?! started).*$', re.M)
TITLES = titles()
files = found = 0
for path in markdown(sys.argv[1:]):
    files += 1
    text = open(path, encoding='utf-8').read()
    text = re.sub(r'^(`{3,}|~{3,}).*?^\1[^\n]*$', blank, text, flags=re.M | re.S)
    text = re.sub(r'(`+)(?!`).+?(?<!`)\1(?!`)', blank, text, flags=re.S)
    hits = []
    want = next((t for page, t in TITLES.items() if os.path.abspath(path).replace(os.sep, '/').endswith('/' + page)), None)
    title = re.search(r'^title: *"?(.*?)"?$', text, re.M)
    if want and (not title or title.group(1) != want):
        hits.append((0, 0, title.group(1) if title else 'no title', 'the title is "%s" (references/pages.md)' % want))
    for m in HEADING.finditer(text):
        hits.append((m.start(), m.end(), m.group(0).strip(), 'a noun phrase, see "Headings and titles"'))
    for pattern, advice in rules:
        for m in pattern.finditer(text):
            if not any(start < m.end() and m.start() < end for start, end, _, _ in hits):
                hits.append((m.start(), m.end(), ' '.join(m.group(0).split()), advice))
    for start, _, phrase, advice in sorted(hits):
        print('%s:%d: "%s" -> %s' % (path, text.count('\n', 0, start) + 1, phrase, advice))
    found += len(hits)
print('%d files, %d phrases to change' % (files, found))
sys.exit(1 if found else 0)
