"""Tell whether a merge of the source ref into the target ref changes the target content.

The back-merge workflow runs this check before it touches the automation branch.
A difference between the two tip trees is not sufficient: a change that exists only
on the target also makes the trees different, but the merge brings no change.

Exit status 0 means that the source contributes a change. Exit status 1 means that
it contributes no change. Any other exit status means that the check failed.
"""

import argparse
import re
import subprocess
import sys

CONTRIBUTES = 0
NO_CHANGE = 1
FAILED = 2

# A ref name for this check. It cannot start with "-", so Git cannot read it as an option.
REF = re.compile(r"[A-Za-z0-9][A-Za-z0-9._/-]*")
OID = re.compile(r"[0-9a-f]{40}|[0-9a-f]{64}")


def git(repo, *args, check=True):
    """Run one Git command in the repository and return the completed process."""
    return subprocess.run(
        ["git", "-C", str(repo), *args], capture_output=True, text=True, check=check
    )


def resolve(repo, ref, kind):
    """Return the object ID of the ref as the given object type."""
    if not REF.fullmatch(ref) or ".." in ref:
        raise ValueError(f"invalid ref: {ref!r}")
    oid = git(repo, "rev-parse", "--verify", "--end-of-options", f"{ref}^{{{kind}}}").stdout.strip()
    if not OID.fullmatch(oid):
        raise ValueError(f"unexpected object ID for {ref!r}")
    return oid


def contributes(repo, target, source):
    """Return true when a merge of source into target changes the target tree.

    A merge conflict counts as a contribution, because the source then has a change
    that the target does not have.
    """
    target_tree = resolve(repo, target, "tree")
    target_commit = resolve(repo, target, "commit")
    source_commit = resolve(repo, source, "commit")
    merge = git(
        repo, "merge-tree", "--write-tree", "--end-of-options", target_commit, source_commit,
        check=False,
    )
    if merge.returncode == 1:
        return True
    if merge.returncode != 0:
        raise subprocess.CalledProcessError(
            merge.returncode, merge.args, merge.stdout, merge.stderr
        )
    return merge.stdout.split("\n", 1)[0].strip() != target_tree


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__.split("\n", 1)[0])
    parser.add_argument("target", help="the ref that receives the merge, for example origin/dev")
    parser.add_argument("source", help="the ref that the merge brings in, for example origin/main")
    parser.add_argument("--repo", default=".", help="the Git repository")
    args = parser.parse_args(argv)
    try:
        result = contributes(args.repo, args.target, args.source)
    except subprocess.CalledProcessError as error:
        print(error.stderr.strip() or f"git failed with status {error.returncode}", file=sys.stderr)
        return FAILED
    except ValueError as error:
        print(error, file=sys.stderr)
        return FAILED
    return CONTRIBUTES if result else NO_CHANGE


if __name__ == "__main__":
    sys.exit(main())
