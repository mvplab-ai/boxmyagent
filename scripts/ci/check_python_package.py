"""Check both PyPI release files against the checkout without executing them."""
import argparse
from email.parser import BytesParser
from pathlib import Path
import re
import tarfile
import zipfile

ROOT = Path(__file__).resolve().parents[2]
SOURCE = ROOT / "sdk" / "python"
MODULES = {"boxmyagent.py", "boxmyagent_rl.py"}


def require(condition, reason):
    if not condition:
        raise ValueError(reason)


def check_metadata(raw, version):
    metadata = BytesParser().parsebytes(raw)
    for name, expected in (
        ("Name", "boxmyagent"), ("Version", version), ("Requires-Python", ">=3.10"),
        ("License-Expression", "Apache-2.0"), ("License-File", "LICENSE"),
    ):
        require(metadata.get_all(name) == [expected], f"unexpected {name} in package metadata")
    require(not metadata.get_all("Requires-Dist"), "unexpected runtime dependency")
    require(metadata.get_payload(decode=True).strip() == (SOURCE / "README.md").read_bytes().strip(),
            "package description differs from README")


def check(directory, version):
    require(re.fullmatch(r"\d+\.\d+\.\d+(?:(?:a|b|rc)\d+)?", version), "invalid Python version")
    name = f"boxmyagent-{version}"
    wheel = directory / f"{name}-py3-none-any.whl"
    source = directory / f"{name}.tar.gz"
    require({p.name for p in directory.iterdir()} - {".gitignore"} == {wheel.name, source.name},
            "expected exactly one wheel and one source distribution")
    for file in (wheel, source):
        require(file.is_file() and not file.is_symlink(), "expected regular package files")
    license_text = (ROOT / "LICENSE").read_bytes()
    info = f"{name}.dist-info/"
    with zipfile.ZipFile(wheel) as archive:
        allowed = MODULES | {info + f for f in ("licenses/LICENSE", "METADATA", "WHEEL",
                                               "top_level.txt", "RECORD")}
        require(sorted(archive.namelist()) == sorted(allowed), "unexpected wheel contents")
        for f in MODULES:
            require(archive.read(f) == (SOURCE / f).read_bytes(), f"wheel differs from {f}")
        require(archive.read(info + "licenses/LICENSE") == license_text, "wheel license mismatch")
        check_metadata(archive.read(info + "METADATA"), version)
        require(archive.testzip() is None, "invalid wheel")
    with tarfile.open(source, "r:gz") as archive:
        allowed = MODULES | {"LICENSE", "README.md", "PKG-INFO", "pyproject.toml", "setup.cfg"}
        allowed |= {"boxmyagent.egg-info/" + f for f in (
            "PKG-INFO", "SOURCES.txt", "dependency_links.txt", "top_level.txt")}
        files = []
        for member in archive.getmembers():
            if member.isdir() and member.name in (name, f"{name}/boxmyagent.egg-info"):
                continue
            require(member.isfile() and member.name.startswith(name + "/"), "invalid source member")
            files.append(member.name[len(name) + 1:])
        require(sorted(files) == sorted(allowed), "unexpected source distribution contents")
        for f in MODULES | {"README.md", "LICENSE", "pyproject.toml"}:
            data = archive.extractfile(f"{name}/{f}").read()
            require(data == (SOURCE / f).read_bytes(), f"source distribution differs from {f}")
            if f == "LICENSE":
                require(data == license_text, "source license mismatch")
        check_metadata(archive.extractfile(f"{name}/PKG-INFO").read(), version)
    print(f"PASS {name} wheel, source distribution, both modules, metadata and license")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("directory", type=Path)
    parser.add_argument("--version", required=True)
    args = parser.parse_args()
    check(args.directory, args.version)
