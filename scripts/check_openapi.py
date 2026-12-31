"""Reject malformed OpenAPI YAML, duplicate keys and dangling local refs."""
import sys
from pathlib import Path
import yaml


class UniqueLoader(yaml.SafeLoader):
    def construct_mapping(self, node, deep=False):
        self.flatten_mapping(node)
        result = {}
        for key_node, value_node in node.value:
            key = self.construct_object(key_node, deep=deep)
            if key in result:
                raise ValueError(
                    f"duplicate YAML key {key!r} at line {key_node.start_mark.line + 1}"
                )
            result[key] = self.construct_object(value_node, deep=deep)
        return result


def local_refs(value):
    if isinstance(value, dict):
        for key, child in value.items():
            if key == "$ref" and isinstance(child, str) and child.startswith("#/"):
                yield child
            else:
                yield from local_refs(child)
    elif isinstance(value, list):
        for child in value:
            yield from local_refs(child)


def check(text):
    doc = yaml.load(text, Loader=UniqueLoader)
    if not isinstance(doc, dict) or not isinstance(doc.get("paths"), dict):
        raise ValueError("OpenAPI root/paths missing")
    schemas = doc["components"]["schemas"]
    if not isinstance(schemas, dict):
        raise ValueError("OpenAPI component schemas missing")
    refs = list(local_refs(doc))
    for ref in refs:
        node = doc
        for part in ref[2:].split("/"):
            part = part.replace("~1", "/").replace("~0", "~")
            try:
                node = node[part]
            except (KeyError, TypeError) as exc:
                raise ValueError(f"unresolved local OpenAPI ref: {ref}") from exc
    print(
        f"OpenAPI {doc['info']['version']}: {len(doc['paths'])} paths, "
        f"{len(schemas)} schemas, {len(refs)} resolved local refs"
    )


if __name__ == "__main__":
    check(sys.stdin.read() if "--stdin" in sys.argv else Path("openapi.yml").read_text(encoding="utf-8"))
