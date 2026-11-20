"""Check native source-region reach, using reports from one exact dylib."""
import json
import pathlib
import sys

MIN_NOVEL_REGIONS = 4


def is_target_swift(filename):
    return pathlib.Path(filename).name == "target.swift"


def regions(root, arm):
    data = json.loads((root / (arm + ".json")).read_text())
    result = {}
    for unit in data["data"]:
        for file in unit["files"]:
            if not is_target_swift(file["filename"]):
                continue
            for metric in ("branches", "mcdc"):
                summary = file["summary"].get(metric)
                if summary is None or summary["count"] == 0:
                    print(f"UNMEASURED: {arm} Swift {metric}: no coverage obligations reported")
        for function in unit["functions"]:
            for region in function["regions"]:
                # LLVM export: start/end coordinates, count, file ID, expanded ID, kind.
                if len(region) > 7 and region[7] != 0:
                    continue
                filename = function["filenames"][region[5]]
                if is_target_swift(filename):
                    key = (function["name"], filename, *region[:4], *region[5:])
                    result[key] = region[4]
    if not result:
        raise SystemExit("UNMEASURED: no Swift source regions")
    return result


def main():
    if len(sys.argv) != 2:
        raise SystemExit("usage: check-profiles.py ARTIFACT_DIR")
    root = pathlib.Path(sys.argv[1])
    shallow, deep = regions(root, "shallow"), regions(root, "deep")
    if shallow.keys() != deep.keys():
        raise SystemExit("source region identities differ")
    novel = [key for key in deep if deep[key] > 0 and shallow[key] == 0]
    if not novel:
        raise SystemExit("deep replay added no Swift source regions")
    if len(novel) < MIN_NOVEL_REGIONS:
        raise SystemExit(
            f"deep replay added only {len(novel)} Swift source regions, want at least {MIN_NOVEL_REGIONS}"
        )
    print(f"PASS: {len(novel)} Swift code regions reached only by deep replay")


if __name__ == "__main__":
    main()
