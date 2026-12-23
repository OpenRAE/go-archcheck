# /// script
# requires-python = ">=3.11"
# dependencies = ["grimp==3.21"]
# ///
"""Write a Starchart import report for one Python import package."""

import sys

# A file beside the script, for example json.py in a checkout, must not replace a library module.
if __name__ == "__main__" and not sys.flags.safe_path:
    del sys.path[0]

import argparse
import ast
import importlib.machinery
import importlib.util
import json
import logging
import os
import platform
import re
import unicodedata
import warnings
from collections import Counter
from collections.abc import Iterator, Sequence
from dataclasses import dataclass
from pathlib import Path

import grimp
from grimp.exceptions import GrimpException


VERSION = "1.1.0"  # x-release-please-version

UNIT = re.compile(r"[a-z][a-z0-9_-]{0,62}")
REVISION = re.compile(r"(?!0+\Z)(?:[0-9a-f]{40}|[0-9a-f]{64})")
# The name rules of the version 1 report, which do not depend on the interpreter.
NAME = re.compile(r"[A-Za-z_]\w*", re.ASCII)
KEYWORDS = frozenset(
    "False None True and as assert async await break class continue def del elif else except finally "
    "for from global if import in is lambda nonlocal not or pass raise return try while with yield".split()
)
SUFFIXES = sorted(importlib.machinery.all_suffixes(), key=len, reverse=True)
EPILOG = """\
The report goes to stdout. Coverage gaps and errors go to stderr.

exit status:
  0  the report is written, with complete or incomplete coverage
  1  the producer cannot find or read a package, or cannot write the report
  2  usage error

The producer reads import statements and never runs the packages.
It cannot find dynamic imports, for example importlib.import_module.
It gives no evidence of runtime use or service requests.
"""


class ProducerError(Exception):
    """A failure that prevents a report."""


@dataclass(frozen=True)
class Package:
    """One import package in a source directory."""

    name: str
    source: Path
    revision: str

    @property
    def directory(self) -> Path:
        return self.source.joinpath(*self.name.split("."))


@dataclass(frozen=True)
class SourceFile:
    """One importable file, with its module name and its path below the source directory."""

    module: str
    path: str
    readable: bool

    @property
    def package(self) -> str:
        """The package that relative imports in the file start from."""
        return self.module if Path(self.path).stem == "__init__" else self.module.rpartition(".")[0]


@dataclass(frozen=True)
class ImportedName:
    """One name of an import statement. The base is None above the top package."""

    line: int
    column: int
    base: str | None
    name: str
    star: bool


def report_message(text: str) -> None:
    """Write one diagnostic with ASCII escapes for unusual characters."""
    print("starchart_python: " + text.encode("unicode_escape").decode("ascii"), file=sys.stderr)


def valid_name(name: str) -> bool:
    return all(NAME.fullmatch(part) and part not in KEYWORDS for part in name.split("."))


def within(name: str, root: str) -> bool:
    return name == root or name.startswith(root + ".")


def package_name(value: str) -> str:
    if not valid_name(value):
        raise argparse.ArgumentTypeError("use an absolute import name with ASCII identifiers")
    return value


def unit_id(value: str) -> str:
    if not UNIT.fullmatch(value):
        raise argparse.ArgumentTypeError("use a unit ID of the system model")
    return value


def revision(value: str) -> str:
    if not REVISION.fullmatch(value):
        raise argparse.ArgumentTypeError("use a full commit ID with 40 or 64 lowercase hexadecimal digits")
    return value


def source_directory(value: str) -> Path:
    path = Path(value)
    if not path.is_dir():
        raise argparse.ArgumentTypeError("use an existing directory")
    return path.resolve()


def provider(value: str) -> tuple[str, str]:
    name, separator, commit = value.partition("=")
    if not separator:
        raise argparse.ArgumentTypeError("use PACKAGE=REV")
    return package_name(name), revision(commit)


def parse_arguments(arguments: Sequence[str] | None) -> argparse.Namespace:
    parser = argparse.ArgumentParser(
        prog="starchart_python", description=__doc__, epilog=EPILOG, allow_abbrev=False,
        formatter_class=argparse.RawDescriptionHelpFormatter,
    )
    parser.add_argument("--package", required=True, type=package_name, help="root import package of the unit")
    parser.add_argument("--unit", required=True, type=unit_id, help="unit ID in the system model")
    parser.add_argument("--revision", required=True, type=revision, metavar="REV",
                        help="full commit ID of the checkout of the unit")
    parser.add_argument("--source", action="append", type=source_directory, metavar="DIR",
                        help="directory that contains an import package (default: the current directory)")
    parser.add_argument("--provider", action="append", default=[], type=provider, metavar="PACKAGE=REV",
                        help="root import package of a provider and the full commit ID of its checkout")
    options = parser.parse_args(arguments)
    options.source = list(dict.fromkeys(options.source or [Path.cwd()]))
    roots = [options.package, *(name for name, _ in options.provider)]
    if any(within(name, root) for i, name in enumerate(roots) for j, root in enumerate(roots) if i != j):
        parser.error("the packages of --package and --provider must not overlap")
    return options


def find_package(name: str, commit: str, sources: list[Path]) -> Package:
    """Find the source directory of a package without an import of the package."""
    parts = name.split(".")
    for source in sources:
        for length in range(1, len(parts) + 1):
            path = source.joinpath(*parts[:length])
            if path.is_symlink():
                raise ProducerError(f"{path.relative_to(source).as_posix()} is a symbolic link")
            # The lookup by Grimp runs a parent that is not a namespace package.
            if length < len(parts) and any(
                Path(f"{base}{suffix}").exists() for base in (path, path / "__init__") for suffix in SUFFIXES
            ):
                raise ProducerError(f"each parent of the package {name} must be a namespace package")
    found = [source for source in sources if source.joinpath(*parts, "__init__.py").is_file()]
    if len(found) != 1:
        raise ProducerError(f"exactly one source directory must contain the package {name} with __init__.py")
    return Package(name, found[0], commit)


def add_search_path(packages: list[Package]) -> None:
    """Let Grimp find the packages after each installed module."""
    sys.path.extend(str(source) for source in dict.fromkeys(package.source for package in packages))
    for package in packages:
        try:
            spec = importlib.util.find_spec(package.name)
        except (ImportError, ValueError):
            spec = None
        if spec is None or spec.origin != str(package.directory / "__init__.py"):
            raise ProducerError(f"the Python environment has another copy of the package {package.name}")


def source_file(path: Path) -> SourceFile | None:
    """Describe the file at a path below the source directory, or give None if Python cannot import it."""
    suffix = next((suffix for suffix in SUFFIXES if path.name.endswith(suffix)), None)
    if suffix is None:
        return None
    stem = path.name.removesuffix(suffix)
    # Only a cache file has the interpreter tag, which an import statement cannot name.
    if path.parent.name == "__pycache__" and suffix == ".pyc" and "." in stem:
        return None
    parts = path.parent.parts if stem == "__init__" else (*path.parent.parts, stem)
    # An import statement cannot name a file or directory that contains a dot.
    readable = suffix == ".py" and not any("." in part for part in parts)
    return SourceFile(".".join(parts), path.as_posix(), readable)


def scan_package(package: Package) -> Iterator[SourceFile]:
    """Give each importable file. A symbolic link could lead out of the checkout."""
    def fail(error: OSError) -> None:
        path = Path(error.filename).relative_to(package.source).as_posix()
        raise ProducerError(f"cannot read the directory {path}") from None

    for root, directories, files in os.walk(package.directory, onerror=fail):
        for name in directories + files:
            path = Path(root, name)
            if path.is_symlink():
                raise ProducerError(f"{path.relative_to(package.source).as_posix()} is a symbolic link")
        directories.sort()
        for name in sorted(files):
            file = source_file(Path(root, name).relative_to(package.source))
            if file is not None:
                yield file


def parse_file(package: Package, file: SourceFile) -> ast.Module:
    try:
        with warnings.catch_warnings(action="ignore"):
            return ast.parse(package.source.joinpath(file.path).read_bytes())
    except (OSError, SyntaxError, ValueError, RecursionError, MemoryError):
        raise ProducerError(f"Python {platform.python_version()} cannot read the source file {file.path}") from None


def build_graph(packages: list[Package]) -> grimp.ImportGraph:
    try:
        return grimp.build_graph(
            *(package.name for package in packages), include_external_packages=True, cache_dir=None
        )
    except (GrimpException, OSError, ValueError) as error:
        # The text of the exception can contain source text and absolute paths.
        raise ProducerError(f"Grimp cannot read the packages ({type(error).__name__})") from None


def names_from_module(node: ast.ImportFrom, package: str) -> Iterator[ImportedName]:
    try:
        base = importlib.util.resolve_name("." * node.level + (node.module or ""), package)
    except ImportError:
        base = None
    for alias in node.names:
        star = alias.name == "*"
        name = base if star or base is None else f"{base}.{alias.name}"
        yield ImportedName(node.lineno, node.col_offset + 1, base, name or "", star)


def imported_names(tree: ast.Module, package: str) -> Iterator[ImportedName]:
    """Give the absolute name of each import statement. The base is the module part of the name."""
    for node in ast.walk(tree):
        if isinstance(node, ast.Import):
            for alias in node.names:
                yield ImportedName(node.lineno, node.col_offset + 1, alias.name, alias.name, False)
        elif isinstance(node, ast.ImportFrom):
            yield from names_from_module(node, package)


class Mapper:
    """Maps the Grimp graph of one unit to import evidence."""

    def __init__(self, graph: grimp.ImportGraph, packages: list[Package], files: dict[str, list[SourceFile]]):
        self.graph = graph
        self.packages = packages
        self.scanned: dict[str, SourceFile] = {}
        self.unscanned: list[SourceFile] = []
        self.unscanned_names: set[str] = set()
        for package in packages:
            count = Counter(file.module for file in files[package.name] if file.readable)
            for file in files[package.name]:
                if (file.readable and count[file.module] == 1
                        and file.module in graph.modules and valid_name(file.module)):
                    self.scanned[file.module] = file
                    continue
                if package is packages[0]:
                    self.unscanned.append(file)
                # An import statement cannot contain the tags of an extension module.
                parent, _, leaf = file.path.rpartition("/")
                name = f"{parent}/{leaf.partition('.')[0]}".replace("/", ".")
                name = unicodedata.normalize("NFKC", name)  # Python also normalizes the names in statements.
                self.unscanned_names.add(name)
                while (name := name.rpartition(".")[0]) and name not in graph.modules:
                    self.unscanned_names.add(name)

    def targets(self, module: str) -> dict[int, set[str]]:
        """Give the Grimp targets of a module for each line."""
        lines: dict[int, set[str]] = {}
        for target in self.graph.find_modules_directly_imported_by(module):
            for detail in self.graph.get_import_details(importer=module, imported=target):
                lines.setdefault(detail["line_number"], set()).add(target)
        return lines

    def resolve(self, imported: ImportedName, targets: set[str]) -> tuple[str, str] | None:
        """Give the target and its detail, or None for a name that the report cannot contain."""
        if imported.base is None or not valid_name(imported.base):
            return None
        target = max(
            (t for t in targets if within(imported.name, t) and valid_name(t)), key=len, default=None
        )
        if target is None:
            return imported.base, "collapsed"
        exact = (
            (target == imported.name or target == imported.base and imported.name not in self.graph.modules)
            and not self.graph.is_module_squashed(target)
            and imported.name not in self.unscanned_names
            and not (imported.star and self.has_submodules(target))
        )
        return target, "exact" if exact else "collapsed"

    def has_submodules(self, module: str) -> bool:
        return bool(self.graph.find_children(module)) or any(
            name.startswith(module + ".") for name in self.unscanned_names
        )

    def resolution(self, target: str, detail: str) -> dict[str, str]:
        owner = next((package for package in self.packages if within(target, package.name)), None)
        result = {"kind": "python", "package": owner.name if owner else target, "detail": detail}
        if owner and owner is not self.packages[0]:
            result["revision"] = owner.revision
        return result


def inspect(packages: list[Package]) -> tuple[list[dict[str, object]], list[tuple[str, str]]]:
    """Give the imports of the first package and its coverage gaps with their locations."""
    files = {package.name: list(scan_package(package)) for package in packages}
    trees = {
        file.path: parse_file(package, file)
        for package in packages for file in files[package.name] if file.readable
    }
    mapper = Mapper(build_graph(packages), packages, files)
    gaps = [("unscanned-file", file.path) for file in mapper.unscanned]
    imports = set()
    for file in files[packages[0].name]:
        if mapper.scanned.get(file.module) != file:
            continue
        lines = mapper.targets(file.module)
        for imported in imported_names(trees[file.path], file.package):
            result = mapper.resolve(imported, lines.get(imported.line, set()))
            if result is None:
                gaps.append(("unsupported-import", f"{file.path}:{imported.line}:{imported.column}"))
            else:
                imports.add((file.path, imported.line, imported.column, *result, file.module))
    return [
        {"source": module, "target": target, "site": {"path": path, "line": line, "column": column},
         "resolution": mapper.resolution(target, detail)}
        for path, line, column, target, detail, module in sorted(imports)
    ], gaps


def create_report(options: argparse.Namespace) -> tuple[dict[str, object], list[tuple[str, str]]]:
    packages = [
        find_package(name, commit, options.source)
        for name, commit in [(options.package, options.revision), *options.provider]
    ]
    add_search_path(packages)
    imports, gaps = inspect(packages)
    return {
        "version": "1",
        "producer": {"name": "starchart-python", "version": VERSION},
        "unit": options.unit,
        "revision": options.revision,
        "scope": {"language": "python", "interpreter": platform.python_version(),
                  "platform": sys.platform, "tests": True},
        "coverage": {"status": "incomplete" if gaps else "complete", "gaps": sorted({gap for gap, _ in gaps})},
        "imports": imports,
    }, gaps


def main(arguments: Sequence[str] | None = None) -> int:
    options = parse_arguments(arguments)
    # Grimp writes raw file names and absolute paths to its log.
    logging.disable(logging.CRITICAL)
    try:
        report, gaps = create_report(options)
    except ProducerError as error:
        report_message(str(error))
        return 1
    except OSError:
        report_message("cannot read the source directories")
        return 1
    for gap, location in gaps:
        report_message(f"{gap}: {location}")
    try:
        sys.stdout.write(json.dumps(report, separators=(",", ":")) + "\n")
        sys.stdout.flush()
    except OSError:
        report_message("cannot write the report")
        # Python flushes stdout again at exit, and a second failure changes the exit status.
        os.dup2(os.open(os.devnull, os.O_WRONLY), sys.stdout.fileno())
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
