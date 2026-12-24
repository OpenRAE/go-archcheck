# 0020: The GitHub issue number is the design number

Date: 2026-12-23.

This record replaces [0005](0005-design-number-reservations.md).

## Context

`starchart reserve` needs a token with write access to the repository.
A contributor without write access cannot reserve a number, so `make arch` fails on their record.

Go proposals and Kubernetes enhancement proposals use the GitHub issue number.
GitHub makes each issue number unique, and each design record already states its issue.

## Decision

The number of a new design record is the number of its GitHub issue.
For example, issue 133 uses `0133-slug.md`.
One issue has a maximum of one new design record.

With `-reservations`, the checker accepts a record without a tag when its number is the same as its issue.
Any other record needs an annotated tag that reserves its number for its issue.
A tag that names a different issue is a finding, also when the number is the same as the issue.

Records 0001 to 0007 keep their numbers and reservation tags.
`make arch` lists only the tags `design/0001` to `design/0007`, so a new tag cannot give a number to a new record.

`starchart reserve` stays available for other repositories.
Its mechanism and its security controls in 0005 do not change.

## Consequences

A new design record needs no tag and no token.
The design numbers have gaps, because most issues have no design record.

The checker does not read GitHub, so it cannot show that the issue exists.
The rule also applies to other repositories that use `-reservations`.
