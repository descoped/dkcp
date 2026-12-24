"""Calls the reference Python parser and prints what the fields of each manifest parsed to, as JSON.

    python probe.py          the request on standard input, as JSON

The probe adds no rule: it reads the attributes of the parsed model and writes them down.
"""

import datetime
import json
import sys

from kcp import parser


def read(node, field):
    for hop in field.split("."):
        if node is None:
            return None
        node = node.get(hop) if isinstance(node, dict) else getattr(node, hop, None)
    return node


def plain(value):
    """A value JSON can carry. A date is written as its ISO 8601 text."""
    if isinstance(value, (datetime.date, datetime.datetime)):
        return value.isoformat()
    if isinstance(value, (list, tuple)):
        return [plain(v) for v in value]
    if value is None or isinstance(value, (str, int, float, bool)):
        return value
    return str(value)


def values_of(manifest, request):
    out = {}

    def pick(node, prefix, fields):
        for field in fields:
            value = plain(read(node, field))
            if value is not None and value != []:
                out[prefix + field] = value

    pick(manifest, "", request["root_fields"])
    for i, unit in enumerate(manifest.units):
        pick(unit, f"units.{i}.", request["unit_fields"])
    for i, r in enumerate(manifest.relationships or []):
        # The model names the two ends from_id and to_id.
        ends = {"from": r.from_id, "to": r.to_id, "type": r.type}
        pick(ends, f"relationships.{i}.", request["relationship_fields"])
    return out


def main():
    request = json.load(sys.stdin)
    results = []
    for path in request["manifests"]:
        try:
            manifest = parser.parse(path)
        except Exception:  # the parser signals a refusal with several exception types
            results.append({"parse_error": True})
            continue
        results.append({"parse_error": False, "values": values_of(manifest, request)})
    json.dump(results, sys.stdout, ensure_ascii=False)


main()
