"""Build a browsable view from the same OpenAPI file served to agents."""

import json
from pathlib import Path
import re

TOPICS = {
    "sandboxes": (
        "Sandbox lifecycle",
        "Create, inspect, stop, resume, fork and retire a sandbox. Use the operation ID to follow asynchronous changes.",
    ),
    "runs": (
        "Runs and commands",
        "Run a checkout or a command, follow output, and retrieve reports. A run ID and a command ID refer to different resources.",
    ),
    "files": (
        "Files and snapshots",
        "Transfer files, plan a sync and manage checkpoints. Guard writes with the observed sandbox generation.",
    ),
    "admin": (
        "Projects and access",
        "Check available backends, inspect the project, and manage access, credentials and outbound policies.",
    ),
    "agents": (
        "Agents and sessions",
        "Manage agent definitions and follow session events. Keep the session ID across retries.",
    ),
}


def group(path):
    route = path.split("/")[1]
    action = path.split("/")[3] if path.count("/") >= 3 else ""
    if route in ["agents", "sessions"]:
        return "agents"
    if route in ["runs", "commands"] or action in ["commands", "terminal"]:
        return "runs"
    if route == "snapshots" or action in [
        "files",
        "sync",
        "snapshots",
        "journal",
        "cache",
    ]:
        return "files"
    if route == "operations" or (
        route == "sandboxes" and action not in ["network", "http-exception", "grants"]
    ):
        return "sandboxes"
    return "admin"


def resolve(doc, item):
    if "$ref" not in item:
        return item
    target = doc
    for key in item["$ref"].split("/")[1:]:
        target = target[key]
    return target


def model_link(ref):
    name = ref.split("/")[-1]
    return f"[{name}](api-models.md#{name.lower()})"


def typename(schema):
    if "$ref" in schema:
        return model_link(schema["$ref"])
    if "enum" in schema:
        return ", ".join(f"`{v}`" for v in schema["enum"])
    if "const" in schema:
        return f"`{json.dumps(schema['const'])}`"
    if schema.get("type") == "array":
        return "array of " + typename(schema.get("items", {}))
    for kind in ["oneOf", "anyOf", "allOf"]:
        if kind in schema:
            join = " and " if kind == "allOf" else " or "
            return join.join(typename(option) for option in schema[kind])
    kind = schema.get("type", "value")
    return " or ".join(kind) if isinstance(kind, list) else kind


def clean(value):
    return " ".join(value.split()).replace("|", "/")


def details(field):
    result = []
    for key, title in (
        ("format", "format"),
        ("minimum", "minimum"),
        ("maximum", "maximum"),
        ("minItems", "minimum items"),
        ("maxItems", "maximum items"),
        ("minLength", "minimum length"),
        ("maxLength", "maximum length"),
    ):
        if key in field:
            result.append(f"{title} {field[key]}")
    if "default" in field:
        result.append(f"default `{json.dumps(field['default'])}`")
    if "pattern" in field:
        result.append("pattern `" + field["pattern"].replace("|", r"\|") + "`")
    if field.get("uniqueItems"):
        result.append("unique values")
    if field.get("writeOnly"):
        result.append("write only")
    if isinstance(field.get("additionalProperties"), dict):
        result.append("map of " + typename(field["additionalProperties"]))
    if field.get("description"):
        result.append(clean(field["description"]))
    return " · ".join(result)


def fields(schema, prefix=""):
    for key, field in schema.get("properties", {}).items():
        label = prefix + key
        if key in schema.get("required", []):
            status = "required" if not prefix else "required in parent"
        else:
            status = "conditional" if any(key in v.get("required", []) for v in schema.get("oneOf", [])) else "optional"
        yield f"| `{label}` | {typename(field)} | {status} | {details(field) or '—'} |"
        if field.get("properties"):
            yield from fields(field, label + ".")


def field_table(schema):
    if not schema.get("properties"):
        return []
    return ["| Field | Type or values | Presence | Constraints and notes |",
            "| --- | --- | --- | --- |", *fields(schema), ""]


def model_reference(doc):
    out = [
        "# API data models", "",
        "Read the fields used by the [HTTP endpoints](api.md). The tables come from the same [OpenAPI document](../../docs/openapi.json) as the route reference. Optional fields can still depend on the selected operation or runtime.", "",
        "For checkout submissions compare [Run](api-models.md#run) with the returned [Job](api-models.md#job). For command output, inspect [Event](api-models.md#event) and the [streaming guide](event-streams.md). For errors, start with the [error reference](errors.md).", "",
        "A dotted field belongs to a nested object. A default is shown only when declared in the contract. A required field can hold null when the type explicitly allows it.", "",
    ]
    for name, schema in doc["components"]["schemas"].items():
        out.extend([f"## {name}", ""])
        if schema.get("description"):
            out.extend([clean(schema["description"]), ""])
        out.extend(field_table(schema))
        if variants := schema.get("oneOf"):
            out.extend(["Exactly one of these shapes must match, together with the fields above.", ""])
            for shape in variants:
                parts = [typename(v) for v in shape.get("allOf", [])]
                for key, field in shape.get("properties", {}).items():
                    parts.append(f"`{key}` takes {typename(field)}")
                if shape.get("required"):
                    parts.append("requires " + ", ".join(f"`{k}`" for k in shape["required"]))
                if shape.get("description"):
                    parts.append(clean(shape["description"]))
                out.append("- " + " · ".join(parts))
            out.append("")
    return "\n".join(out)



def endpoint(doc, method, path, op):
    out = [f"## {method.upper()} /v1{path}", ""]
    title = re.sub("([a-z])([A-Z])", r"\1 \2", op["operationId"]).lower().capitalize()
    out.append(f"{title}. " + op.get("description", ""))
    out.append("")
    headers = []
    for param in op.get("parameters", []):
        p = resolve(doc, param)
        status = "required" if p.get("required") else "optional"
        desc = clean(p.get("description", ""))
        headers.append(
            f"| `{p['name']}` | {p['in']} | {status} | {desc or typename(p.get('schema', {}))} |"
        )
    if headers:
        out.extend(
            [
                "| Parameter | In | Use | Details |",
                "| --- | --- | --- | --- |",
                *headers,
                "",
            ]
        )
    for mime, body in op.get("requestBody", {}).get("content", {}).items():
        source = body.get("schema", {})
        schema = resolve(doc, source)
        model = " · " + model_link(source["$ref"]) if "$ref" in source else ""
        out.extend([f"**Request body** · `{mime}`{model}", ""])
        out.extend(field_table(schema) or [typename(source), ""])
    for status, response in op["responses"].items():
        if status == "default":
            continue
        result = resolve(doc, response)
        media = [f"`{key}`" for key in result.get("content", {})]
        out.extend(
            [
                f"**HTTP {status}** · {result.get('description', '')} "
                + ", ".join(media),
                "",
            ]
        )
        schema = result.get("content", {}).get("application/json", {}).get("schema", {})
        if "$ref" in schema:
            out.extend(["Response fields in " + model_link(schema["$ref"]) + ".", ""])
        else:
            out.extend(field_table(schema))
    return "\n".join(line.rstrip() for line in out)


def reference(doc):
    pages = {
        "api-"
        + k: f"# {title}\n\n{summary}\n\nSee [authentication and retries](api.md) and the [full schema](../../docs/openapi.json).\n"
        for k, (title, summary) in TOPICS.items()
    }
    for path, methods in doc["paths"].items():
        for method, op in methods.items():
            if method in {"get", "post", "put", "delete", "patch", "head"}:
                pages["api-" + group(path)] += "\n" + endpoint(doc, method, path, op)
    pages["api-models"] = model_reference(doc)
    return {name: text.rstrip() + "\n" for name, text in pages.items()}


if __name__ == "__main__":
    site = Path(__file__).resolve().parent
    spec = json.loads((site.parent / "docs/openapi.json").read_text())
    for name, text in reference(spec).items():
        (site / "pages" / f"{name}.md").write_text(text)
