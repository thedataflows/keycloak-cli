---
type: Reference
title: ADR Conventions
description: Numbering, front matter, header fields, body sections, and lifecycle rules for architecture decision records.
tags: [adr, conventions, documentation]
timestamp: 2026-12-18T00:00:00Z
---

# ADR Conventions

This document defines the conventions for architecture decision records
(ADRs) in the keycloak-cli project. An ADR records one architectural
decision and the reason for it. ADRs record the *why*. Issues in
[`docs/issues/`](../issues/index.md) track the *what*: features, bugs,
tasks, and chores.

When the README and an ADR disagree, the ADR wins. Correct the README.
When an issue and an ADR disagree, the ADR wins. Correct the issue.

## Numbering and filenames

- ADRs are numbered with **4-digit zero-padded** integers: `0001`,
  `0002`, and so on. Numbers increase by one and are never reused, also
  when an ADR is superseded.
- Filenames follow `NNNN-kebab-title.md`, for example
  `0002-idempotent-apply-explicit-delete.md`.
- The H1 heading matches the filename title:
  `# ADR 0002: Idempotent apply, explicit delete`.

## Front matter

Every ADR starts with a YAML front matter block in the Open Knowledge
Format (OKF). `index.md` has no front matter.

```yaml
---
type: ADR
title: <Title of the decision>
description: <One sentence that states the rule.>
tags: [adr, <topic>]
timestamp: 2026-12-18T00:00:00Z
---
```

- **type** is `ADR`. This file uses `Reference` and the template uses
  `ADR Template`.
- **title** is the title of the decision, without the number.
- **description** is one sentence. The index uses it.
- **tags** is a short list. Use the tags that exist before you add one.
- **timestamp** is the date of the last change of the decision, as an
  ISO 8601 datetime in UTC.

## Header fields

After the H1 heading, every ADR has a bullet list of header fields in
the bold-label format:

```
- **Status**: accepted
- **Date**: 2026-12-18
- **Supersedes**: none
- **Superseded by**: none
- **Related**: [ADR 0001](0001-spec-driven-dynamic-api-access.md)
```

- **Status** is one of `proposed`, `accepted`, or `superseded`.
- **Date** is the date of the decision in the `YYYY-MM-DD` form.
- **Supersedes** links to the ADR that this ADR replaces, or `none`.
- **Superseded by** links to the ADR that replaces this ADR, or `none`.
- **Related** links to other ADRs, issues, or documents, or `none`.

## Body sections

Every ADR has these sections, in this order:

1. **Context**: two to four sentences. Why the rule is necessary.
2. **Decision**: the rule, and what the rule forbids.
3. **Consequences**: two to four bullets. Include the cost of the rule.
4. **Compliance check**: how a test proves that the code obeys the
   rule. The check must be a result that you can see, not an opinion.

An ADR states the rule. It does not state that the code obeys the rule.
The conformance report records the state of the code.

## Lifecycle

- A new ADR starts as `proposed`. Copy [TEMPLATE.md](TEMPLATE.md).
- The owner of the project moves an ADR to `accepted`.
- Do not change the decision of an accepted ADR. To change a decision,
  write a new ADR. Set **Supersedes** in the new ADR. In the old ADR,
  set **Status** to `superseded` and set **Superseded by**.
- Do not delete an ADR. A superseded ADR stays in the repository.
- You can correct spelling, links, and the compliance check of an
  accepted ADR. Update `timestamp` when you do this.
- Add each new ADR to [index.md](index.md) in the same change.

## Language

Write ADRs in ASD-STE100 Simplified Technical English: short sentences,
active voice, and everyday words.

## Relationship to issues

An issue does not change an architectural decision. If the work in an
issue needs a different decision, write a new ADR first. The issue then
links to that ADR in its **Related** field.
