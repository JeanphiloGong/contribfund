"""Package the five pinned Foundry builds for offline use by ContribFund."""
import hashlib
import json
from pathlib import Path
import subprocess
import sys


def artifact(repo, revision):
    head = subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=repo, text=True).strip()
    if head != revision:
        raise ValueError(f"{repo.name} requires {revision}")
    manifest = json.loads((repo / "contribfund.json").read_text())
    source, name = manifest["entrypoint"].split(":")
    build, = (repo / "out/build-info").glob("*.json")
    info = json.loads(build.read_text())
    contract = info["output"]["contracts"][source][name]
    return {
        **manifest,
        "repository": repo.name,
        "version": revision,
        "compiler": info["solcLongVersion"],
        "input": {key: info["input"][key] for key in ("language", "sources", "settings")},
        "creation": contract["evm"]["bytecode"]["object"],
        "abi": contract["abi"],
        "userdoc": contract["userdoc"],
        "devdoc": contract["devdoc"],
    }


def digest(data):
    return hashlib.sha256(json.dumps(data, sort_keys=True, separators=(",", ":")).encode()).hexdigest()


if __name__ == "__main__":
    here = Path(__file__).resolve().parent
    root = Path(sys.argv[1])
    pins = json.loads((here / "templates.lock.json").read_text())
    guides = json.loads((here / "guides.json").read_text())
    templates = {}
    for kind, pin in pins.items():
        item = artifact(root / pin["repository"], pin["revision"])
        if digest(item) != pin["sha256"]:
            raise ValueError(f"{kind} differs from the reviewed build")
        item["guide"] = guides.get(kind, {})
        templates[kind] = item

    output = here / "dist"
    output.mkdir(exist_ok=True)
    for kind, item in templates.items():
        deployment = {"abi": item["abi"], "bytecode": {"object": "0x" + item["creation"]}}
        (output / (kind + ".json")).write_text(json.dumps(deployment) + "\n")
    (output / "catalog.json").write_text(json.dumps({"templates": templates}, ensure_ascii=False) + "\n")
    print(output / "catalog.json")
