"""Writes the list of providers that Add provider offers under Evo Harness, from evo-harness's provider catalog.

`make evo-providers` runs it at the pinned commit; `make evo-providers EVO_COMMIT=<sha>` moves the pin.

It writes three files. The console reads the list. The gateway reads the hosts that want a model's earlier reasoning
back, and the limits and prices of the models from evo's copy of models.dev.
"""

import ipaddress
import json
import pathlib
import re
import sys
import urllib.parse
import urllib.request

ROOT = pathlib.Path(__file__).resolve().parent.parent
LIST = ROOT / "frontend/src/app/(dashboard)/model-gateway/catalog/_utils/evo-providers.json"
HOSTS = ROOT / "backend/internal/inferencegw/providers/compatible/reasoning_hosts.json"

FACTS = ROOT / "backend/internal/inferencegw/model_facts.json"

REPOSITORY = "https://github.com/evoelsewhere/evo-harness"
CATALOG = "crates/evo-runtime/data/provider_catalog.json"
MODELS = "crates/evo-runtime/data/models_dev_snapshot.json"
NOTICE = (
    "Copyright 2025-2026 evo contributors, Apache-2.0. Changed: reduced to what keelgate needs. "
    "The providers of the group catalog come from models.dev, Copyright (c) 2025 models.dev, MIT."
)

# The wire APIs the gateway speaks to an endpoint that takes a key.
APIS = {
    "openai-completions": ["chatCompletions"],
    "openai-responses": ["responses"],
    "anthropic-messages": ["messages"],
    "google-generative-ai": ["generateContent"],
    "systemone": ["systemone"],
}
# The providers that need more than a key: the dialog has fields for them, and the gateway a connector of their own.
FORMS = {"bedrock": "bedrock", "foundry": "foundry"}
# The catalog names one API per provider. The gateway is known to use more of these two.
MORE_APIS = {
    "openai": ["chatCompletions", "responses", "embeddings"],
    "openrouter": ["chatCompletions", "responses", "embeddings", "systemone"],
}


def local(host):
    """An address of the computer Evo runs on, or of its network: from the gateway it is another machine."""
    if host == "localhost" or "." not in host:
        return True
    try:
        return not ipaddress.ip_address(host).is_global
    except ValueError:
        return False


def left_out(p):
    """Why the gateway cannot serve a provider, or None."""
    if p["id"] == "anthropic":
        return "the Claude card"
    if p["auth"] == "oauth":
        return "needs a sign-in with a personal subscription"
    if p["id"] in FORMS or p["id"] == "vertexai":
        return None
    if p["auth"] == "local" or local(urllib.parse.urlsplit(p["baseUrl"]).hostname or ""):
        return "runs on the person's own computer"
    if p["api"] not in APIS:
        return "speaks an API the gateway does not"
    if p["routes"]:
        return "serves its models over several APIs, which the gateway cannot choose by model"
    if p["auth"] != "api_key" or not p["supported"] or not p["baseUrl"].startswith("https://"):
        return "has no public https address that takes a key"
    return None


def address(p):
    """The address the gateway appends /chat/completions, /responses or /messages to."""
    base = p["baseUrl"].rstrip("/")
    # Evo appends /v1/messages itself. The gateway wants the /v1 in the address.
    if p["api"] == "anthropic-messages":
        return base.removesuffix("/v1") + "/v1"
    return base


def entry(p, group):
    form = FORMS.get(p["id"])
    out = {
        "id": re.sub(r"[^a-z0-9-]", "-", p["id"]),
        "name": p["label"],
        "group": group,
        "address": "" if form else address(p),
        "apis": [] if form else MORE_APIS.get(p["id"], APIS[p["api"]]),
    }
    if form:
        out["form"] = form
    if p.get("kind"):
        out["kind"] = p["kind"]
    if p["docsUrl"].startswith("https://"):
        # A person wrote the links of the curated rows, which lead to the keys. The others lead to documentation.
        out["keysUrl" if p["source"] == "curated" else "docsUrl"] = p["docsUrl"]
    return out


def build(catalog, commit):
    recommended = catalog["recommended"]
    groups = {"recommended": [], "more": [], "catalog": []}
    reasons = {}
    reasoning_hosts = set()
    seen = set()
    for p in catalog["providers"]:
        reason = left_out(p)
        if reason is None and (p["label"], address(p)) in seen:
            reason = "repeats another entry"
        if reason:
            reasons.setdefault(reason, []).append(p["id"])
            continue
        seen.add((p["label"], address(p)))
        group = "recommended" if p["id"] in recommended else "more" if p["source"] == "curated" else "catalog"
        groups[group].append(p)
        if p.get("compat", {}).get("requiresReasoningContent"):
            reasoning_hosts.add(urllib.parse.urlsplit(p["baseUrl"]).hostname)
    groups["recommended"].sort(key=lambda p: recommended.index(p["id"]))
    groups["catalog"].sort(key=lambda p: p["label"].lower())
    source = {"source": f"{REPOSITORY}/blob/{commit}/{CATALOG}", "license": NOTICE}
    providers = [entry(p, group) for group, rows in groups.items() for p in rows]
    return (
        source | {"providers": providers},
        source | {"hosts": sorted(reasoning_hosts)},
        reasons,
    )


def four_prices(cost):
    return [cost.get(kind) or 0 for kind in ("input", "output", "cache_read", "cache_write")]


def facts(catalog, models_dev, commit):
    """The context window, the most output tokens and whether it sees pictures, of each model by the provider's host.

    After them the prices in USD per 1M tokens, where there are any: input, output, cache read and cache write. A plan
    that is paid by the month has a price of 0 for each token, which says nothing of its cost, so it has none here.
    Then, for each higher price of longer prompts, the prompt tokens it starts above and the same four prices.
    """
    # A cloud without one host is found by its type.
    types = {"bedrock": "bedrock", "foundry": "azure"}
    out = {}
    for p in catalog["providers"]:
        models = models_dev.get(p.get("modelsDevId") or "", {}).get("models", {})
        host = types.get(p["id"]) or urllib.parse.urlsplit(p["baseUrl"]).hostname
        if not host or (left_out(p) and p["id"] != "anthropic"):
            continue
        # Two entries can share a host. The first is the one a person wrote.
        known = out.setdefault(host, {})
        for m in models.values():
            limit = m.get("limit") or {}
            if limit.get("context"):
                sees = "image" in m.get("modalities", {}).get("input", [])
                cost = m.get("cost") or {}
                prices = four_prices(cost)
                if not any(prices[:2]):
                    prices = []
                for tier in cost.get("tiers") or [] if prices else []:
                    if tier["tier"]["type"] == "context":
                        prices += [int(tier["tier"]["size"])] + four_prices(tier)
                known.setdefault(m["id"], [int(limit["context"]), int(limit.get("output") or 0), int(sees)] + prices)
    return {
        "source": f"{REPOSITORY}/blob/{commit}/{MODELS}",
        "license": "From models.dev, Copyright (c) 2025 models.dev, MIT. Changed: reduced to what keelgate needs.",
        "providers": [{"host": host, "models": out[host]} for host in sorted(out) if out[host]],
    }


def fetch(commit, path):
    raw = f"{REPOSITORY.replace('github.com', 'raw.githubusercontent.com')}/{commit}/{path}"
    with urllib.request.urlopen(raw, timeout=60) as answer:
        return json.load(answer)


def lines(value):
    """JSON with one entry of a list on each line, so that a change of the catalog is readable."""
    fields = []
    for key, v in value.items():
        text = json.dumps(v, ensure_ascii=False)
        if isinstance(v, list):
            text = "[\n" + ",\n".join("    " + json.dumps(i, ensure_ascii=False) for i in v) + "\n  ]"
        fields.append(f"  {json.dumps(key)}: {text}")
    return ("{\n" + ",\n".join(fields) + "\n}\n").encode()


def pinned():
    return re.search(r"/blob/([0-9a-f]{40})/", json.loads(HOSTS.read_text())["source"])[1]


def main():
    commit = sys.argv[1] if len(sys.argv) > 1 and sys.argv[1] else pinned()
    if not re.fullmatch(r"[0-9a-f]{40}", commit):
        sys.exit("give the full SHA of a commit of evo-harness")
    catalog = fetch(commit, CATALOG)
    listed, hosts, reasons = build(catalog, commit)
    LIST.write_bytes(lines(listed))
    HOSTS.write_bytes(lines(hosts))
    FACTS.write_bytes(lines(facts(catalog, fetch(commit, MODELS), commit)))
    print(f"{len(listed['providers'])} of {len(catalog['providers'])} providers listed")
    for reason, ids in reasons.items():
        print(f"  {len(ids)} left out, {reason}: {', '.join(ids)}")


if __name__ == "__main__":
    main()
